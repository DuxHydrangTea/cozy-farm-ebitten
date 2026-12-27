// Package indoor owns ephemeral authoritative farmhouse movement. It knows
// no HTTP, repository, inventory, client clock, or arbitrary room ID.
// The future transport owns the shared account-mode gate and durable CAS.
package indoor

import (
	"cmp"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"slices"
	"sync"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
)

const (
	TickHz                 = 20
	SnapshotHz             = 10
	StepPixels             = 105.0 / TickHz
	InputTimeoutTicks      = 2 * TickHz
	ConnectionTimeoutTicks = 30 * TickHz
	GraceTicks             = 15 * TickHz
	// DB work is separately bounded to 12s by transport. A forgotten or
	// ambiguous transaction ticket cannot keep an actor frozen indefinitely.
	BusyTimeoutTicks = 15 * TickHz
	MaxActors        = 256
)

type Identity struct{ AccountID, FarmID, SessionID string }

// The private epoch distinguishes handles even across service lifetimes.
// It is never a client input or public snapshot field.
type serviceEpoch [16]byte
type Lease struct {
	epoch          serviceEpoch
	id             Identity
	generation     uint64
	wireGeneration uint64
}
type Pose struct {
	RoomID                         string
	Generation, AckSeq, ServerTick uint64
	Revision                       int64
	X, Y                           float64
	Facing                         protocol.Direction
	Moving, Busy                   bool
}

// Event is private routing metadata, never a public response as a whole.
type Event struct {
	FarmID string `json:"-"`
	Pose   Pose
}

type ticketKind uint8

const (
	ticketFurniture ticketKind = iota + 1
	ticketExit
	ticketRefresh
)

// Ticket is an opaque exact-lease freeze capability. Capture happens under
// the room lock, then the caller releases it before any repository work.
// A result can update only the same actor, nonce, revision and feet.
type Ticket struct {
	lease    Lease
	nonce    uint64
	kind     ticketKind
	revision int64
	pose     domain.IndoorCommandPose
}
type pending struct {
	ticket  Ticket
	expires uint64
}
type actor struct {
	lease                              Lease
	anchor                             domain.IndoorAnchor
	pos                                world.Vec
	revision                           int64
	dir, facing                        protocol.Direction
	seq, lastInput, lastTouch, expires uint64
	moving, connected                  bool
	busy                               *pending
}

func (a *actor) stop() { a.dir = protocol.DirectionStop; a.moving = false }
func (a *actor) pose(tick uint64) Pose {
	return Pose{RoomID: a.anchor.Geometry().RoomID(), Generation: a.lease.wireGeneration, AckSeq: a.seq, ServerTick: tick, Revision: a.revision, X: a.pos.X, Y: a.pos.Y, Facing: a.facing, Moving: a.moving, Busy: a.busy != nil}
}

type Service struct {
	mu, tickMu              sync.Mutex
	tick, generation, nonce uint64
	epoch                   serviceEpoch
	wireGeneration          uint64
	actors                  map[string]*actor
	farms                   map[string]string
}

// NewService must succeed before the adapter starts accepting traffic.
// No fallback to a deterministic epoch is allowed if entropy is unavailable.
func NewService() (*Service, error) {
	return newService(rand.Reader)
}

func newService(entropy io.Reader) (*Service, error) {
	var epoch serviceEpoch
	if _, err := io.ReadFull(entropy, epoch[:]); err != nil {
		return nil, err
	}
	if epoch == (serviceEpoch{}) {
		return nil, errors.New("indoor service epoch cannot be zero")
	}
	var seed [8]byte
	if _, err := io.ReadFull(entropy, seed[:]); err != nil {
		return nil, err
	}
	// Separate random seed, not a public derivation of the private epoch.
	// Advance without wrap; old HTTP generation echoes cannot alias a fresh
	// server's first socket except with cryptographically negligible chance.
	wire := binary.BigEndian.Uint64(seed[:]) & math.MaxInt64
	if wire == math.MaxInt64 {
		return nil, errors.New("indoor wire generation exhausted")
	}
	return &Service{epoch: epoch, wireGeneration: wire, actors: make(map[string]*actor), farms: make(map[string]string)}, nil
}
func validID(id Identity) bool {
	return id.AccountID != "" && id.FarmID != "" && id.SessionID != "" && len(id.AccountID) <= 128 && len(id.FarmID) <= 128 && len(id.SessionID) <= 128
}
func directionOK(d protocol.Direction) bool {
	switch d {
	case protocol.DirectionUp, protocol.DirectionDown, protocol.DirectionLeft, protocol.DirectionRight, protocol.DirectionStop:
		return true
	}
	return false
}
func (s *Service) exhausted() bool {
	return s.epoch == (serviceEpoch{}) || s.tick >= math.MaxUint64-ConnectionTimeoutTicks-GraceTicks-BusyTimeoutTicks
}
func (s *Service) nextGeneration() (uint64, bool) {
	if s.exhausted() || s.generation == math.MaxUint64 || s.wireGeneration == math.MaxInt64 {
		return 0, false
	}
	s.generation++
	s.wireGeneration++
	return s.generation, true
}
func (s *Service) actorFor(l Lease) (*actor, error) {
	a := s.actors[l.id.AccountID]
	if s.exhausted() || a == nil || l.generation == 0 || a.lease != l || !a.connected || s.tick-a.lastTouch >= ConnectionTimeoutTicks || !a.anchor.Ready() {
		return nil, protocol.ErrorFor(protocol.CodeUnauthenticated)
	}
	return a, nil
}
func (s *Service) remove(a *actor) {
	delete(s.actors, a.lease.id.AccountID)
	delete(s.farms, a.lease.id.FarmID)
}
func (s *Service) disconnect(a *actor) {
	a.connected = false
	a.stop()
	a.expires = s.tick + GraceTicks
}

// Open is for a verified COMMITTED entry only. The adapter must hold the
// account-mode gate and already revoke the exact farm lease; no arbitrary
// room/position is accepted here. The actor starts at the native indoor door.
func (s *Service) Open(id Identity, anchor domain.IndoorAnchor, revision int64) (Lease, Pose, error) {
	if !validID(id) {
		return Lease{}, Pose{}, protocol.ErrorFor(protocol.CodeUnauthenticated)
	}
	if revision < 0 || !anchor.Ready() {
		return Lease{}, Pose{}, protocol.ErrorFor(protocol.CodeInvalidAction)
	}
	spawn := anchor.Geometry().Spawn()
	if !anchor.Geometry().RoutesFrom(spawn) {
		return Lease{}, Pose{}, protocol.ErrorFor(protocol.CodeInvalidAction)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.actors[id.AccountID] != nil || s.farms[id.FarmID] != "" {
		return Lease{}, Pose{}, protocol.ErrorFor(protocol.CodeForbidden)
	}
	if len(s.actors) >= MaxActors {
		return Lease{}, Pose{}, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	generation, ok := s.nextGeneration()
	if !ok {
		return Lease{}, Pose{}, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	l := Lease{epoch: s.epoch, id: id, generation: generation, wireGeneration: s.wireGeneration}
	a := &actor{lease: l, anchor: anchor, pos: spawn, revision: revision, dir: protocol.DirectionStop, facing: protocol.DirectionDown, lastInput: s.tick, lastTouch: s.tick, connected: true}
	s.actors[id.AccountID] = a
	s.farms[id.FarmID] = id.AccountID
	return l, a.pose(s.tick), nil
}

// Reconnect preserves authoritative indoor feet and geometry only for the
// exact authenticated session. New generation resets sequence/held input;
// old sockets, commands and cleanup cannot touch it.
func (s *Service) Reconnect(id Identity) (Lease, Pose, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.actors[id.AccountID]
	if a == nil {
		return Lease{}, Pose{}, protocol.ErrorFor(protocol.CodeUnauthenticated)
	}
	if a.lease.id != id {
		return Lease{}, Pose{}, protocol.ErrorFor(protocol.CodeForbidden)
	}
	if a.busy != nil {
		return Lease{}, Pose{}, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	if !a.anchor.Ready() || (!a.connected && s.tick >= a.expires) {
		s.remove(a)
		return Lease{}, Pose{}, protocol.ErrorFor(protocol.CodeUnauthenticated)
	}
	generation, ok := s.nextGeneration()
	if !ok {
		return Lease{}, Pose{}, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	a.lease = Lease{epoch: s.epoch, id: id, generation: generation, wireGeneration: s.wireGeneration}
	a.connected = true
	a.expires = 0
	a.seq = 0
	a.lastInput = s.tick
	a.lastTouch = s.tick
	a.stop()
	return a.lease, a.pose(s.tick), nil
}
func (s *Service) Membership(id Identity) (present, same bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.actors[id.AccountID]
	return a != nil, a != nil && a.lease.id == id
}
func (s *Service) Disconnect(l Lease) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.actors[l.id.AccountID]; a != nil && a.lease == l && a.connected {
		s.disconnect(a)
	}
}
func (s *Service) RevokeSession(account, session string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.actors[account]; a != nil && a.lease.id.SessionID == session {
		s.remove(a)
	}
}
func (s *Service) Snapshot(l Lease) (Pose, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.actorFor(l)
	if err != nil {
		return Pose{}, err
	}
	return a.pose(s.tick), nil
}
func (s *Service) Touch(l Lease) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.actorFor(l)
	if err != nil {
		return err
	}
	a.lastTouch = s.tick
	return nil
}
func (s *Service) MoveInput(l Lease, seq uint64, dir protocol.Direction) error {
	if seq == 0 || seq > math.MaxInt64 || !directionOK(dir) {
		return protocol.ErrorFor(protocol.CodeInvalidRequest)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.actorFor(l)
	if err != nil {
		return err
	}
	if a.busy != nil {
		return protocol.ErrorFor(protocol.CodeUnavailable)
	}
	if seq <= a.seq {
		return protocol.ErrorFor(protocol.CodeRequestConflict)
	}
	a.seq = seq
	a.lastInput = s.tick
	a.lastTouch = s.tick
	a.dir = dir
	if dir == protocol.DirectionStop {
		a.stop()
	}
	return nil
}

// Tick has no DB or BFS. The only displacement is one actual cardinal swept
// sole step; packet floods cannot accelerate it and missed ticks never catch up.
func (s *Service) Tick() []Event {
	if !s.tickMu.TryLock() {
		return nil
	}
	defer s.tickMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exhausted() {
		clear(s.actors)
		clear(s.farms)
		return nil
	}
	s.tick++
	snapshotTick := s.tick%(TickHz/SnapshotHz) == 0
	var events []Event
	if snapshotTick && len(s.actors) > 0 {
		events = make([]Event, 0, len(s.actors))
	}
	for _, a := range s.actors {
		if !a.anchor.Ready() || a.busy != nil && s.tick >= a.busy.expires {
			s.remove(a)
			continue
		}
		if !a.connected {
			if s.tick >= a.expires {
				s.remove(a)
			}
			continue
		}
		if s.tick-a.lastTouch >= ConnectionTimeoutTicks {
			s.disconnect(a)
			continue
		}
		if a.busy != nil || s.tick-a.lastInput >= InputTimeoutTicks {
			a.stop()
		}
		target := a.pos
		switch a.dir {
		case protocol.DirectionUp:
			target.Y -= StepPixels
		case protocol.DirectionDown:
			target.Y += StepPixels
		case protocol.DirectionLeft:
			target.X -= StepPixels
		case protocol.DirectionRight:
			target.X += StepPixels
		}
		a.moving = false
		if target != a.pos {
			a.facing = a.dir
			if a.anchor.Geometry().SweepClear(a.pos, target) {
				a.pos = target
				a.moving = true
			}
		}
		if snapshotTick {
			events = append(events, Event{a.lease.id.FarmID, a.pose(s.tick)})
		}
	}
	slices.SortFunc(events, func(a, b Event) int { return cmp.Compare(a.FarmID, b.FarmID) })
	return events
}

func (s *Service) begin(l Lease, kind ticketKind, expected int64) (Ticket, domain.IndoorCommandPose, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.actorFor(l)
	if err != nil {
		return Ticket{}, domain.IndoorCommandPose{}, err
	}
	if a.busy != nil || s.nonce == math.MaxUint64 {
		return Ticket{}, domain.IndoorCommandPose{}, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	if kind != ticketRefresh && expected != a.revision {
		return Ticket{}, domain.IndoorCommandPose{}, protocol.ErrorFor(protocol.CodeStaleRevision)
	}
	if kind == ticketExit && !a.anchor.Geometry().NearExit(a.pos) {
		return Ticket{}, domain.IndoorCommandPose{}, protocol.ErrorFor(protocol.CodeInvalidAction)
	}
	a.stop()
	pose := domain.IndoorCommandPose{Exterior: a.anchor.Exterior(), Position: a.pos, Facing: a.facing}
	s.nonce++
	t := Ticket{l, s.nonce, kind, a.revision, pose}
	a.busy = &pending{t, s.tick + BusyTimeoutTicks}
	return t, pose, nil
}
func (s *Service) BeginFurniture(l Lease, expectedRevision int64) (Ticket, domain.IndoorCommandPose, error) {
	return s.begin(l, ticketFurniture, expectedRevision)
}
func (s *Service) BeginExit(l Lease, expectedRevision int64) (Ticket, domain.IndoorCommandPose, error) {
	return s.begin(l, ticketExit, expectedRevision)
}
func (s *Service) BeginRefresh(l Lease) (Ticket, domain.IndoorCommandPose, error) {
	return s.begin(l, ticketRefresh, 0)
}
func (s *Service) ticketActor(t Ticket) (*actor, error) {
	a := s.actors[t.lease.id.AccountID]
	if a == nil || t.nonce == 0 || a.lease != t.lease || a.busy == nil || a.busy.ticket != t || s.tick >= a.busy.expires || a.revision != t.revision || a.pos != t.pose.Position {
		return nil, protocol.ErrorFor(protocol.CodeUnauthenticated)
	}
	return a, nil
}

// FinishFurniture swaps geometry only after durable CAS success. Potentially
// expensive route validation happens OUTSIDE the room lock on the frozen
// ticket position; a second exact-ticket check prevents stale publication.
// A commit with unverifiable geometry revokes this actor, recovering safely
// at the committed private exterior on the next farm opening.
func (s *Service) FinishFurniture(t Ticket, revision int64, anchor domain.IndoorAnchor) error {
	return s.finishGeometry(t, ticketFurniture, revision, anchor)
}

// FinishRefresh handles catch-up/read of a newer verified durable revision.
// No mutation receipt is minted here. Same revision must have same layout.
func (s *Service) FinishRefresh(t Ticket, revision int64, anchor domain.IndoorAnchor) error {
	return s.finishGeometry(t, ticketRefresh, revision, anchor)
}
func (s *Service) finishGeometry(t Ticket, kind ticketKind, revision int64, anchor domain.IndoorAnchor) error {
	if t.kind != kind {
		return protocol.ErrorFor(protocol.CodeInvalidAction)
	}
	valid := anchor.Ready() && anchor.Exterior() == t.pose.Exterior && anchor.Geometry().RoutesFrom(t.pose.Position)
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.ticketActor(t)
	if err != nil {
		return err
	}
	if kind == ticketFurniture {
		valid = valid && t.revision < math.MaxInt64 && revision == t.revision+1
	} else {
		valid = valid && revision >= t.revision && (revision != t.revision || a.anchor.SameCheckpoint(anchor))
	}
	if !valid || !a.anchor.SameDoor(anchor) {
		s.remove(a)
		return protocol.ErrorFor(protocol.CodeStaleRevision)
	}
	a.anchor = anchor
	a.revision = revision
	a.busy = nil
	a.stop()
	return nil
}

// CheckExitCheckpoint compares exact committed geometry with the frozen
// actor before native exit verification. A known divergent owned checkpoint
// cannot retain obsolete collision, even if the socket disconnected while
// the read was in flight. No public position or revision is trusted here.
func (s *Service) CheckExitCheckpoint(t Ticket, revision int64, anchor domain.IndoorAnchor) error {
	if t.kind != ticketExit {
		return protocol.ErrorFor(protocol.CodeInvalidAction)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.exitCheckpointLocked(t, revision, anchor)
	return err
}

func (s *Service) exitCheckpointLocked(t Ticket, revision int64, anchor domain.IndoorAnchor) (*actor, error) {
	a, err := s.ticketActor(t)
	if err != nil {
		return nil, err
	}
	if revision != a.revision || !a.anchor.SameCheckpoint(anchor) {
		s.remove(a)
		return nil, protocol.ErrorFor(protocol.CodeStaleRevision)
	}
	return a, nil
}

// FinishExit is called only after an owned durable read and
// domain.VerifyIndoorExit. Recheck exact geometry, lease and true native
// exit. Known divergent checkpoints retire stale collision; transient
// failure (disconnected lease, expired reach) does not claim an exit.
func (s *Service) FinishExit(t Ticket, revision int64, anchor domain.IndoorAnchor) (world.Vec, error) {
	if t.kind != ticketExit {
		return world.Vec{}, protocol.ErrorFor(protocol.CodeInvalidAction)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.exitCheckpointLocked(t, revision, anchor)
	if err != nil {
		return world.Vec{}, err
	}
	if !a.connected || s.tick-a.lastTouch >= ConnectionTimeoutTicks || !a.anchor.Geometry().NearExit(a.pos) {
		return world.Vec{}, protocol.ErrorFor(protocol.CodeStaleRevision)
	}
	v := a.anchor.Exterior()
	s.remove(a)
	return v, nil
}

// Abort is ONLY for a proven non-commit/failed read. Do not use when the
// repository outcome is ambiguous; invalidation prevents stale collision.
func (s *Service) Abort(t Ticket) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.ticketActor(t)
	if err != nil {
		return err
	}
	a.busy = nil
	a.stop()
	return nil
}
func (s *Service) Invalidate(t Ticket) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.ticketActor(t)
	if err != nil {
		return err
	}
	s.remove(a)
	return nil
}
