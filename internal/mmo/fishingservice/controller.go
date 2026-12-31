// Package fishingservice coordinates private fishing writes. It is server-only,
// deliberately not registered in the generic command or HTTP/WS dispatch.
package fishingservice

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"math"
	"sync"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

const MaxActive = 128
const MaxAttempt = 2 * time.Minute
const MaxAttemptTicks = 120 * 60
const DeltaReceiptLimit = 4096
const landPrefix = "__server_fishing_land:"

// Identity is obtained exclusively from authenticated server session context.
// Authority is a detached live server actor/room lease witness, never a wire DTO.
type Identity struct{ Owner, Farm, Session string }
type Authority struct {
	Town       bool
	Generation uint64
	Revision   int64
	Position   world.Vec
	Facing     protocol.Direction
	Moving     bool
}

// Gate serializes with ALL account writes (including sync/checkpoint), motion,
// mode changes, logout and takeover. Lock order: account gate, controller's
// short registry operations, repository row (reservation may briefly use the
// registry mutex inside Apply; it never encloses any other lock or I/O).
// Admission inside Apply must use
// a pre-captured RAM witness, not acquire SQL, room/actor locks or the gate.
// Gate must invoke run synchronously exactly once for an authenticated owner;
// Admit may reject a new command but must not preempt owner-scoped replays.
// For worker ticks it must also check expiry/revocation. Gate must arrange
// that movement cannot advance during run; for a worker whose session expired,
// enter the account gate and return denial from Admit, not before run.
// Never hold a room-wide lock across SQL.
// Publish updates the existing movement actor's committed revision/collision
// view (or town bridge revision) before releasing gate; Invalidate suspends
// ambiguous actors. Both must be local, synchronous and non-failing.
type Admission struct {
	Admit      func() (Authority, error)
	Publish    func(storage.Snapshot)
	Invalidate func()
	BeforeLand func() error // optional final live socket auth, only on landing
	OnLand     func(Step)   // local terminal publication under the same account gate
}
type Gate func(context.Context, Identity, func(Admission) error) error
type Clock interface{ Now() time.Time }
type Controller struct {
	repo   storage.FarmRepository
	clock  Clock
	gate   Gate
	mu     sync.Mutex // protects registry only; never held across gate, domain or SQL
	active map[string]*attempt
	next   uint64 // controller-owned generation independent of player lease
}
type attempt struct {
	id            Identity
	authority     Authority
	generation    uint64
	runtime       *domain.FishingRuntime
	startRequest  string
	startRevision int64
	startDigest   [32]byte // exact committed start bytes, not a token
	startSchema   int
	startCursor   time.Time
	born, last    time.Time
	ticks         int
}

// Handle is server routing metadata, not an authorization credential. The
// canonical durable start UUID distinguishes casts even after process restart
// resets the local generation counter. Every input/tick/cancel must match both.
type Handle struct {
	Identity       Identity
	Generation     uint64
	StartRequestID string
}
type StartResult struct {
	Receipt storage.Receipt
	Handle  Handle // zero value on replay without the original live lease
}
type Step struct {
	View    *r.FishingView
	Landed  *r.FishingCatch
	Receipt *storage.Receipt
}

type response struct {
	Revision   int64                  `json:"revision"`
	ServerTime time.Time              `json:"server_time"`
	Outcome    *domain.FishingOutcome `json:"outcome,omitempty"`
	Started    bool                   `json:"started,omitempty"`
	Landed     bool                   `json:"landed,omitempty"`
}

func New(repo storage.FarmRepository, clock Clock, gate Gate) (*Controller, error) {
	if repo == nil || clock == nil || gate == nil {
		return nil, storage.ErrInvalid
	}
	return &Controller{repo: repo, clock: clock, gate: gate, active: make(map[string]*attempt)}, nil
}
func validUUID(s string, v4 bool) bool {
	if len(s) != 36 || s == "00000000-0000-0000-0000-000000000000" {
		return false
	}
	for i, c := range []byte(s) {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return !v4 || s[14] == '4' && (s[19] == '8' || s[19] == '9' || s[19] == 'a' || s[19] == 'b')
}
func validIdentity(i Identity) bool {
	return validUUID(i.Owner, false) && validUUID(i.Farm, false) && validUUID(i.Session, false)
}
func validCommand(i Identity, request string, rev int64) bool {
	return validIdentity(i) && validUUID(request, true) && rev >= 0 && rev < math.MaxInt64
}
func from(s storage.Snapshot) domain.Farm {
	return domain.Farm{SchemaVersion: s.SchemaVersion, LastSimulatedAt: s.LastSimulatedAt, Data: s.Data}
}
func with(s storage.Snapshot, f domain.Farm) storage.Snapshot {
	s.SchemaVersion = f.SchemaVersion
	s.LastSimulatedAt = f.LastSimulatedAt
	s.Data = bytes.Clone(f.Data)
	return s
}
func matching(s storage.Snapshot, i Identity, rev int64) bool {
	return s.OwnerID == i.Owner && s.FarmID == i.Farm && s.Revision == rev
}
func validAdmission(a Admission) bool {
	return a.Admit != nil && a.Publish != nil && a.Invalidate != nil
}
func facing(a Authority) (r.FishingFacing, bool) {
	if !a.Facing.IsMoving() {
		return 0, false
	}
	switch a.Facing.CardinalFacing() {
	case protocol.DirectionUp:
		return r.FishNorth, true
	case protocol.DirectionRight:
		return r.FishEast, true
	case protocol.DirectionDown:
		return r.FishSouth, true
	case protocol.DirectionLeft:
		return r.FishWest, true
	}
	return 0, false
}
func authorized(a Authority, rev int64) bool {
	_, ok := facing(a)
	return ok && a.Generation != 0 && a.Revision == rev && !a.Moving && !math.IsNaN(a.Position.X) && !math.IsNaN(a.Position.Y) && !math.IsInf(a.Position.X, 0) && !math.IsInf(a.Position.Y, 0)
}
func (c *Controller) get(f string) *attempt { c.mu.Lock(); defer c.mu.Unlock(); return c.active[f] }
func (c *Controller) remove(a *attempt) {
	c.mu.Lock()
	if c.active[a.id.Farm] == a {
		delete(c.active, a.id.Farm)
	}
	c.mu.Unlock()
}
func (c *Controller) discard(a *attempt) {
	if a != nil {
		c.remove(a)
		if a.runtime != nil {
			a.runtime.Cancel()
		}
	}
}
func (c *Controller) reserve(i Identity, auth Authority, request string, rev int64, now time.Time) (*attempt, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active[i.Farm] != nil {
		return nil, storage.ErrConflict
	}
	if len(c.active) >= MaxActive || c.next == math.MaxInt64 {
		return nil, storage.ErrUnavailable
	}
	c.next++
	a := &attempt{id: i, authority: auth, generation: c.next, startRequest: request, startRevision: rev + 1, born: now, last: now}
	c.active[i.Farm] = a
	return a, nil
}

// Active returns bounded routing handles. Worker must invoke Tick once for each
// active handle per trusted 60Hz step; never tick from incoming packets.
func (c *Controller) Active() []Handle {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := make([]Handle, 0, len(c.active))
	for _, a := range c.active {
		v = append(v, a.handle())
	}
	return v
}

func (a *attempt) handle() Handle {
	return Handle{Identity: a.id, Generation: a.generation, StartRequestID: a.startRequest}
}
func validHandle(h Handle) bool {
	return validIdentity(h.Identity) && h.Generation != 0 && validUUID(h.StartRequestID, true)
}
func (a *attempt) matches(h Handle) bool { return a != nil && a.handle() == h }

// CancelHeld requires the exact start handle under the SAME account gate.
// A late disconnect from the same durable session cannot cancel a newer cast.
func (c *Controller) CancelHeld(h Handle) bool {
	if !validHandle(h) {
		return false
	}
	a := c.get(h.Identity.Farm)
	if !a.matches(h) {
		return false
	}
	c.discard(a)
	return true
}

// CancelFarmHeld is the gate owner's explicit account-wide supersession hook.
// It handles takeover by a new session, without trusting its old generation.
func (c *Controller) CancelFarmHeld(owner, farm string) bool {
	a := c.get(farm)
	if a == nil || a.id.Owner != owner {
		return false
	}
	c.discard(a)
	return true
}
func (c *Controller) Cancel(ctx context.Context, h Handle) error {
	if ctx == nil || !validHandle(h) {
		return storage.ErrInvalid
	}
	return c.gate(ctx, h.Identity, func(_ Admission) error {
		if !c.CancelHeld(h) {
			return domain.ErrFishingLease
		}
		return nil
	})
}

func (c *Controller) Action(ctx context.Context, i Identity, request string, rev int64, intent domain.FishingIntent) (storage.Receipt, error) {
	if ctx == nil || !validCommand(i, request, rev) {
		return storage.Receipt{}, storage.ErrInvalid
	}
	hash, err := domain.FishingFingerprint(rev, intent)
	if err != nil {
		return storage.Receipt{}, err
	}
	var receipt storage.Receipt
	err = c.gate(ctx, i, func(g Admission) error {
		if !validAdmission(g) {
			return storage.ErrUnavailable
		}
		var staged storage.Snapshot
		var reply []byte
		receipt, err = c.repo.Apply(ctx, i.Owner, i.Farm, request, rev, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
			if !matching(before, i, rev) {
				return storage.Snapshot{}, nil, storage.ErrForbidden
			}
			if c.get(i.Farm) != nil {
				return storage.Snapshot{}, nil, storage.ErrConflict
			}
			a, e := g.Admit()
			if e != nil {
				return storage.Snapshot{}, nil, e
			}
			if !authorized(a, rev) {
				return storage.Snapshot{}, nil, storage.ErrForbidden
			}
			now := c.clock.Now().UTC()
			if now.IsZero() {
				return storage.Snapshot{}, nil, storage.ErrUnavailable
			}
			f := from(before)
			var out domain.FishingOutcome
			var next domain.Farm
			if intent.Action == domain.FishingIntroduce {
				if !a.Town {
					return storage.Snapshot{}, nil, domain.ErrInvalidAction
				}
				next, out, e = domain.StageFishingTownIntroduce(ctx, f, now, domain.TownCommandPose{Position: a.Position, Facing: a.Facing}, intent)
			} else {
				if !a.Town {
					f, e = domain.CheckpointPose(ctx, f, a.Position)
				}
				if e == nil {
					face, _ := facing(a)
					next, out, e = domain.StageFishingAction(ctx, f, now, face, intent)
				}
			}
			if e != nil {
				return storage.Snapshot{}, nil, e
			}
			staged = with(before, next)
			reply, e = json.Marshal(response{Revision: rev + 1, ServerTime: now, Outcome: &out})
			return staged, reply, e
		})
		if err != nil {
			if len(staged.Data) > 0 {
				g.Invalidate()
			}
			return err
		}
		return publish(g, receipt, request, rev, staged, reply)
	})
	if err != nil {
		return storage.Receipt{}, err
	}
	return receipt, nil
}

// validateReceipt checks the storage contract (a successful nonreplayed
// Apply is the exact committed candidate and immutable response). No read
// after CAS is required and no stale cached snapshot is published on replay.
func validateReceipt(g Admission, receipt storage.Receipt, request string, rev int64, s storage.Snapshot, reply []byte) error {
	if receipt.RequestID != request || receipt.BaseRevision != rev || receipt.Revision != rev+1 || !protocol.ValidResponseObject(receipt.Response, DeltaReceiptLimit) {
		g.Invalidate()
		return storage.ErrUnavailable
	}
	// Replay bytes are not regenerated, but fail closed if a storage record
	// is malformed or attempts to add private fields to the fixed envelope.
	var envelope response
	dec := json.NewDecoder(bytes.NewReader(receipt.Response))
	dec.DisallowUnknownFields()
	if e := dec.Decode(&envelope); e != nil || envelope.Revision != receipt.Revision || envelope.ServerTime.IsZero() {
		g.Invalidate()
		return storage.ErrUnavailable
	}
	kinds := 0
	if envelope.Outcome != nil {
		kinds++
	}
	if envelope.Started {
		kinds++
	}
	if envelope.Landed {
		kinds++
	}
	if kinds != 1 {
		g.Invalidate()
		return storage.ErrUnavailable
	}
	if receipt.Replayed {
		if len(s.Data) != 0 {
			g.Invalidate()
			return storage.ErrUnavailable
		}
		return nil
	}
	if len(s.Data) == 0 || !bytes.Equal(receipt.Response, reply) {
		g.Invalidate()
		return storage.ErrUnavailable
	}
	return nil
}
func publish(g Admission, receipt storage.Receipt, request string, rev int64, s storage.Snapshot, reply []byte) error {
	if e := validateReceipt(g, receipt, request, rev, s, reply); e != nil {
		return e
	}
	if !receipt.Replayed {
		publishCandidate(g, receipt, s)
	}
	return nil
}
func publishCandidate(g Admission, receipt storage.Receipt, s storage.Snapshot) {
	s.Revision = receipt.Revision
	s.Data = bytes.Clone(s.Data)
	g.Publish(s)
}
func (c *Controller) Start(ctx context.Context, i Identity, request string, rev int64, mode r.FishingMode) (StartResult, error) {
	if ctx == nil || !validCommand(i, request, rev) {
		return StartResult{}, storage.ErrInvalid
	}
	hash, err := domain.FishingStartFingerprint(rev, mode)
	if err != nil {
		return StartResult{}, err
	}
	var result StartResult
	err = c.gate(ctx, i, func(g Admission) error {
		if !validAdmission(g) {
			return storage.ErrUnavailable
		}
		var staged storage.Snapshot
		var reply []byte
		var a *attempt
		receipt, e := c.repo.Apply(ctx, i.Owner, i.Farm, request, rev, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
			if !matching(before, i, rev) {
				return storage.Snapshot{}, nil, storage.ErrForbidden
			}
			auth, e := g.Admit()
			if e != nil {
				return storage.Snapshot{}, nil, e
			}
			if !authorized(auth, rev) {
				return storage.Snapshot{}, nil, storage.ErrForbidden
			}
			now := c.clock.Now().UTC()
			if now.IsZero() {
				return storage.Snapshot{}, nil, storage.ErrUnavailable
			}
			a, e = c.reserve(i, auth, request, rev, now)
			if e != nil {
				return storage.Snapshot{}, nil, e
			}
			f := from(before)
			var next domain.Farm
			if auth.Town {
				next, a.runtime, e = domain.StageFishingTownStart(ctx, f, now, domain.TownCommandPose{Position: auth.Position, Facing: auth.Facing}, mode, a.generation, rev)
			} else {
				f, e = domain.CheckpointPose(ctx, f, auth.Position)
				if e == nil {
					face, _ := facing(auth)
					next, a.runtime, e = domain.StageFishingStart(ctx, f, now, face, mode, a.generation, rev)
				}
			}
			if e != nil {
				return storage.Snapshot{}, nil, e
			}
			staged = with(before, next)
			reply, e = json.Marshal(response{Revision: rev + 1, ServerTime: now, Started: true})
			return staged, reply, e
		})
		if e != nil {
			c.discard(a)
			if len(staged.Data) > 0 {
				g.Invalidate()
			}
			return e
		}
		if e = validateReceipt(g, receipt, request, rev, staged, reply); e != nil {
			c.discard(a)
			return e
		}
		result.Receipt = receipt
		if receipt.Replayed { // Only return existing live handle to its original session; never recreate on replay.
			live := c.get(i.Farm)
			if live != nil && live.id == i && live.startRequest == request && live.startRevision == receipt.Revision {
				// Recovery of a durable receipt is independent of mode. A live
				// handle, unlike receipt bytes, still requires the exact lease.
				if auth, e := g.Admit(); e == nil && auth == live.authority {
					result.Handle = live.handle()
				}
			}
			return nil
		}
		if a == nil || a.runtime == nil || a.runtime.Activate(receipt.Revision, from(staged)) != nil {
			c.discard(a)
			g.Invalidate()
			return storage.ErrUnavailable
		}
		a.authority.Revision = receipt.Revision
		a.startDigest = sha256.Sum256(staged.Data)
		a.startSchema = staged.SchemaVersion
		a.startCursor = staged.LastSimulatedAt
		publishCandidate(g, receipt, staged)
		result.Handle = a.handle()
		return nil
	})
	if err != nil {
		return StartResult{}, err
	}
	return result, nil
}
func (c *Controller) current(h Handle, g Admission) (*attempt, error) {
	a := c.get(h.Identity.Farm)
	if !a.matches(h) {
		return nil, domain.ErrFishingLease
	}
	auth, e := g.Admit()
	if e != nil || auth != a.authority {
		c.discard(a)
		return nil, domain.ErrFishingLease
	}
	return a, nil
}
func (c *Controller) Input(ctx context.Context, h Handle, seq uint64, down bool) (bool, error) {
	if ctx == nil || !validHandle(h) {
		return false, storage.ErrInvalid
	}
	var ok bool
	err := c.gate(ctx, h.Identity, func(g Admission) error {
		if !validAdmission(g) {
			return storage.ErrUnavailable
		}
		a, e := c.current(h, g)
		if e != nil {
			return e
		}
		ok = a.runtime.Input(h.Generation, seq, down)
		return nil
	})
	return ok, err
}
func (c *Controller) Tick(ctx context.Context, h Handle) (Step, error) {
	if ctx == nil || !validHandle(h) {
		return Step{}, storage.ErrInvalid
	}
	var step Step
	err := c.gate(ctx, h.Identity, func(g Admission) error {
		if !validAdmission(g) {
			return storage.ErrUnavailable
		}
		a, e := c.current(h, g)
		if e != nil {
			return e
		}
		now := c.clock.Now().UTC()
		if now.IsZero() || now.Before(a.last) || now.Sub(a.born) >= MaxAttempt || a.ticks >= MaxAttemptTicks {
			c.discard(a)
			return domain.ErrFishingLease
		}
		a.last = now
		a.ticks++
		next, e := a.runtime.Tick(ctx, now)
		if e != nil {
			c.discard(a)
			return e
		}
		if next == nil {
			v, ok := a.runtime.View()
			if !ok {
				c.discard(a)
				return nil
			}
			step.View = &v
			return nil
		}
		if g.BeforeLand != nil {
			if e = g.BeforeLand(); e != nil {
				c.discard(a)
				return e
			}
		}
		// The internal request namespace is disjoint from canonical client UUIDv4.
		// Hash binds exact candidate and original start ID; no RNG in receipt.
		request := landPrefix + a.startRequest
		hash := sha256.Sum256(append([]byte(request+":"), next.Data...))
		var staged storage.Snapshot
		var reply []byte
		receipt, e := c.repo.Apply(ctx, a.id.Owner, a.id.Farm, request, a.startRevision, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
			if !matching(before, a.id, a.startRevision) {
				return storage.Snapshot{}, nil, storage.ErrForbidden
			}
			// CAS is primary; detect corruption or nonconforming same-revision
			// writes rather than overwrite any unexpected bytes.
			if before.SchemaVersion != a.startSchema || !before.LastSimulatedAt.Equal(a.startCursor) || sha256.Sum256(before.Data) != a.startDigest {
				return storage.Snapshot{}, nil, storage.ErrStaleRevision
			}
			staged = with(before, *next)
			var e error
			reply, e = json.Marshal(response{Revision: a.startRevision + 1, ServerTime: now, Landed: true})
			return staged, reply, e
		})
		if e != nil {
			c.discard(a)
			g.Invalidate()
			return e
		}
		if receipt.Replayed {
			c.discard(a)
			g.Invalidate()
			return domain.ErrFishingLease
		}
		if e = validateReceipt(g, receipt, request, a.startRevision, staged, reply); e != nil {
			c.discard(a)
			return e
		}
		land, e := a.runtime.ConfirmLand(receipt.Revision, from(staged))
		c.discard(a)
		if e != nil {
			g.Invalidate()
			return e
		}
		publishCandidate(g, receipt, staged)
		step.Landed = &land
		step.Receipt = &receipt
		if g.OnLand != nil {
			g.OnLand(step)
		}
		return nil
	})
	if err != nil {
		return Step{}, err
	}
	return step, nil
}

// ExpireDeniedHeld is the gate owner's cleanup hook when authentication has
// expired/revoked and the worker cannot enter a normal authenticated Gate.
// Do not invoke without the account gate; never expire a replacement session.
func (c *Controller) ExpireDeniedHeld(h Handle) bool { return c.CancelHeld(h) }

// StatusHeld is a read-only RAM view under the caller's existing account gate.
func (c *Controller) StatusHeld(h Handle, g Admission) (r.FishingView, error) {
	a, e := c.current(h, g)
	if e != nil {
		return r.FishingView{}, e
	}
	v, ok := a.runtime.View()
	if !ok {
		return r.FishingView{}, domain.ErrFishingLease
	}
	return v, nil
}

// ActiveHeld returns the exact active handle under caller's account gate.
func (c *Controller) ActiveHeld(owner, farm string) Handle {
	a := c.get(farm)
	if a != nil && a.id.Owner == owner {
		return a.handle()
	}
	return Handle{}
}
