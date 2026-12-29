// Package town owns ephemeral, server-authoritative town presence. All calls
// are serialized by the service; no account inventory, database or farm state
// is consulted on the simulation path.
package town

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"sort"
	"sync"
	"unicode/utf8"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
)

const (
	TickHz                 = 20
	SnapshotHz             = 10
	WalkPixelsPerSecond    = 105.0 // River's ordinary walk: 1.75 px at 60 Hz.
	StepPixels             = WalkPixelsPerSecond / TickHz
	ReservationTicks       = 15 * TickHz
	InputTimeoutTicks      = 2 * TickHz
	ConnectionTimeoutTicks = 30 * TickHz
	MaxChannels            = 128
)

// Navigator is trusted server code, never supplied by a request. Implementations
// must be pure, finite, and use swept collision for every step.
type Navigator interface {
	Spawn() world.Vec
	Fits(world.Vec) bool
	Step(world.Vec, protocol.Direction) world.Vec
}

// Identity must originate from an authenticated server-side principal.
type Identity struct {
	AccountID, SessionID, DisplayName string
}

// Lease is a runtime-only connection capability, constructed exclusively by
// Reconnect. Replacing a socket invalidates the previous lease atomically.
type Lease struct {
	account, session string
	generation       uint64
}

type actor struct {
	id                                                 Identity
	publicID                                           string
	room                                               int
	pos                                                world.Vec
	facing                                             protocol.Direction
	motion                                             protocol.Motion
	direction                                          protocol.Direction
	generation, lastSeq, lastInput, lastTouch, expires uint64
	connected                                          bool
	movementSelf, publishedMovementSelf                protocol.MovementSelf // lease-private, captured with public snapshot
}

type room struct {
	members  map[string]*actor
	snapshot protocol.TownSnapshot
}

type Service struct {
	mu               sync.Mutex
	nav              Navigator
	tick, generation uint64
	generationReady  bool
	rooms            []*room
	actors           map[string]*actor
	sessions         map[string]string
}

// NewService retains the standalone room API. Entropy failure creates an
// unavailable, empty service, never a deterministic generation.
func NewService(nav Navigator) *Service {
	s, err := NewServiceChecked(nav)
	if err != nil {
		return &Service{nav: nav, rooms: []*room{newRoom()}, actors: make(map[string]*actor), sessions: make(map[string]string)}
	}
	return s
}

// NewServiceChecked is the authoritative boot constructor.
func NewServiceChecked(nav Navigator) (*Service, error) {
	return newServiceWithGeneration(nav, rand.Reader)
}
func newServiceWithGeneration(nav Navigator, entropy io.Reader) (*Service, error) {
	var seed [8]byte
	if entropy == nil {
		return nil, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	if _, err := io.ReadFull(entropy, seed[:]); err != nil {
		return nil, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	start := binary.BigEndian.Uint64(seed[:]) >> 1
	if start == 0 {
		return nil, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	return &Service{nav: nav, generation: start, generationReady: true, rooms: []*room{newRoom()}, actors: make(map[string]*actor), sessions: make(map[string]string)}, nil
}
func (s *Service) Ready() bool { return s != nil && s.generationReady }

func newRoom() *room             { return &room{members: make(map[string]*actor)} }
func channelID(index int) string { return fmt.Sprintf("town-%03d", index+1) }
func validID(id Identity) bool {
	return id.AccountID != "" && len(id.AccountID) <= 128 && id.SessionID != "" && len(id.SessionID) <= 128 &&
		id.DisplayName != "" && len(id.DisplayName) <= protocol.MaxUsernameBytes && utf8.ValidString(id.DisplayName)
}
func finite(v world.Vec) bool {
	return !math.IsNaN(v.X) && !math.IsNaN(v.Y) && !math.IsInf(v.X, 0) && !math.IsInf(v.Y, 0)
}

// Reserve headroom for deadlines; never wrap the monotonic tick counter.
func (s *Service) exhaustedClock() bool {
	return !s.generationReady || s.tick >= math.MaxUint64-ConnectionTimeoutTicks
}

func (s *Service) authActor(id Identity) (*actor, error) {
	if !validID(id) {
		return nil, protocol.ErrorFor(protocol.CodeUnauthenticated)
	}
	a := s.actors[id.AccountID]
	if a == nil {
		return nil, protocol.ErrorFor(protocol.CodeNotFound)
	}
	if a.id.SessionID != id.SessionID {
		return nil, protocol.ErrorFor(protocol.CodeForbidden)
	}
	return a, nil
}
func (s *Service) leaseActor(l Lease) (*actor, error) {
	if s.exhaustedClock() {
		return nil, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	a := s.actors[l.account]
	if a == nil || !a.connected || a.id.SessionID != l.session || a.generation != l.generation || l.generation == 0 {
		return nil, protocol.ErrorFor(protocol.CodeUnauthenticated)
	}
	return a, nil
}
func (a *actor) response() protocol.JoinResponse {
	return protocol.JoinResponse{ChannelID: channelID(a.room), PublicActorID: a.publicID}
}

// Channels counts occupied reservations (including the short disconnected grace)
// so clients never see a free slot that the allocator cannot actually grant.
// At most one not-yet-materialized free channel is advertised.
func (s *Service) Channels() protocol.ChannelsResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := protocol.ChannelsResponse{Channels: make([]protocol.Channel, 0, len(s.rooms)+1)}
	anyFree := false
	for i, r := range s.rooms {
		n := len(r.members)
		out.Channels = append(out.Channels, protocol.Channel{ID: channelID(i), Online: n, Capacity: protocol.MaxTownPeers})
		anyFree = anyFree || n < protocol.MaxTownPeers
	}
	if !anyFree && len(s.rooms) < MaxChannels {
		out.Channels = append(out.Channels, protocol.Channel{ID: channelID(len(s.rooms)), Capacity: protocol.MaxTownPeers})
	}
	return out
}
func (s *Service) chooseRoom(request string, current int) (int, error) {
	if request == "" {
		if current >= 0 {
			return current, nil
		}
		for i, r := range s.rooms {
			if len(r.members) < protocol.MaxTownPeers {
				return i, nil
			}
		}
		if len(s.rooms) < MaxChannels {
			return len(s.rooms), nil
		}
		return -1, protocol.ErrorFor(protocol.CodeChannelFull)
	}
	for i, r := range s.rooms {
		if request != channelID(i) {
			continue
		}
		if i == current || len(r.members) < protocol.MaxTownPeers {
			return i, nil
		}
		return -1, protocol.ErrorFor(protocol.CodeChannelFull)
	}
	if len(s.rooms) < MaxChannels && request == channelID(len(s.rooms)) {
		for _, r := range s.rooms {
			if len(r.members) < protocol.MaxTownPeers {
				return -1, protocol.ErrorFor(protocol.CodeNotFound)
			}
		}
		return len(s.rooms), nil
	}
	return -1, protocol.ErrorFor(protocol.CodeNotFound)
}

// Membership reports only whether an account occupies a room and whether
// that membership belongs to the authenticated session. The transport uses
// it under its shared account admission gate; no identity is sent on wire.
func (s *Service) Membership(account, session string) (present, sameSession bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.actors[account]
	return a != nil, a != nil && a.id.SessionID == session
}

// CanJoin checks allocation before a farm socket commits its portal exit.
// Join must still recheck under its room lock; another account may take the
// last slot between preflight and the durable farm checkpoint.
func (s *Service) CanJoin(id Identity, request string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !validID(id) {
		return protocol.ErrorFor(protocol.CodeUnauthenticated)
	}
	if s.nav == nil || s.exhaustedClock() {
		return protocol.ErrorFor(protocol.CodeUnavailable)
	}
	a := s.actors[id.AccountID]
	if owner := s.sessions[id.SessionID]; owner != "" && owner != id.AccountID {
		return protocol.ErrorFor(protocol.CodeForbidden)
	}
	current := -1
	if a != nil {
		if a.id.SessionID != id.SessionID {
			return protocol.ErrorFor(protocol.CodeForbidden)
		}
		current = a.room
	}
	_, err := s.chooseRoom(request, current)
	return err
}

// Join installs a bounded 15-second reservation. Repeating a join for the
// same principal and room preserves the public identity and existing socket.
// A different session for an already present account must wait for explicit
// revocation/leave/expiry; no duplicate account actor or credential stealing.
func (s *Service) Join(id Identity, request string) (protocol.JoinResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !validID(id) {
		return protocol.JoinResponse{}, protocol.ErrorFor(protocol.CodeUnauthenticated)
	}
	if s.nav == nil || s.exhaustedClock() {
		return protocol.JoinResponse{}, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	a := s.actors[id.AccountID]
	if owner := s.sessions[id.SessionID]; owner != "" && owner != id.AccountID {
		return protocol.JoinResponse{}, protocol.ErrorFor(protocol.CodeForbidden)
	}
	current := -1
	if a != nil {
		if a.id.SessionID != id.SessionID {
			return protocol.JoinResponse{}, protocol.ErrorFor(protocol.CodeForbidden)
		}
		current = a.room
	}
	index, err := s.chooseRoom(request, current)
	if err != nil {
		return protocol.JoinResponse{}, err
	}
	if a != nil && index == current {
		// Idempotent retries while waiting for the first socket do not prolong
		// a reservation forever; a fresh Join after expiry creates a new actor.
		return a.response(), nil
	}
	spawn := s.nav.Spawn()
	if !finite(spawn) || !s.nav.Fits(spawn) {
		return protocol.JoinResponse{}, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	if a == nil {
		publicID, err := auth.GenerateUUID()
		if err != nil {
			return protocol.JoinResponse{}, protocol.ErrorFor(protocol.CodeUnavailable)
		}
		a = &actor{id: id, publicID: publicID}
	} else {
		delete(s.rooms[current].members, id.AccountID)
		s.publish(current)
	}
	if index == len(s.rooms) {
		s.rooms = append(s.rooms, newRoom())
	}
	a.room = index
	a.pos = spawn
	a.facing = protocol.DirectionDown
	a.motion = protocol.MotionIdle
	a.direction = protocol.DirectionStop
	a.connected = false
	a.generation = 0
	a.lastSeq = 0
	a.movementSelf, a.publishedMovementSelf = protocol.MovementSelf{}, protocol.MovementSelf{}
	a.expires = s.tick + ReservationTicks
	s.actors[id.AccountID] = a
	s.sessions[id.SessionID] = id.AccountID
	s.rooms[index].members[id.AccountID] = a
	s.publish(index)
	return a.response(), nil
}

// Reconnect establishes or replaces the current socket without moving the
// actor. Sequence numbers are per lease, starting at one, and an old socket
// cannot disconnect or enqueue input after a replacement.
func (s *Service) Reconnect(id Identity) (Lease, protocol.JoinResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.authActor(id)
	if err != nil {
		return Lease{}, protocol.JoinResponse{}, err
	}
	if s.generation == math.MaxUint64 || s.exhaustedClock() {
		return Lease{}, protocol.JoinResponse{}, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	s.generation++
	a.generation = s.generation
	a.connected = true
	a.expires = 0
	a.lastSeq = 0
	a.lastInput = s.tick
	a.lastTouch = s.tick
	a.direction = protocol.DirectionStop
	a.motion = protocol.MotionIdle
	a.movementSelf = protocol.MovementSelf{Generation: a.generation, EffectiveDirection: protocol.DirectionStop, Gate: "ready"}
	a.publishedMovementSelf = protocol.MovementSelf{}
	s.publish(a.room)
	return Lease{a.id.AccountID, a.id.SessionID, a.generation}, a.response(), nil
}
func (s *Service) stop(a *actor) {
	a.direction = protocol.DirectionStop
	a.motion = protocol.MotionIdle
}
func (s *Service) disconnect(a *actor) {
	s.stop(a)
	a.connected = false
	a.expires = s.tick + ReservationTicks
	s.publish(a.room)
}

// Disconnect is safe to defer from a socket handler; a previous socket's
// deferred close cannot remove a newly reconnected actor.
func (s *Service) Disconnect(l Lease) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a, err := s.leaseActor(l); err == nil {
		s.disconnect(a)
	}
}
func (s *Service) remove(a *actor) {
	delete(s.rooms[a.room].members, a.id.AccountID)
	delete(s.actors, a.id.AccountID)
	delete(s.sessions, a.id.SessionID)
	s.publish(a.room)
}

// Leave clears a reservation/membership immediately after authenticated leave.
func (s *Service) Leave(id Identity) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.authActor(id)
	if err != nil {
		return err
	}
	s.remove(a)
	return nil
}

// CommandPose captures only the current connected lease's authoritative
// position/facing under the room lock. It never exposes private identity or
// derives authority from a public snapshot. Caller releases this lock before IO.
func (s *Service) CommandPose(l Lease) (world.Vec, protocol.Direction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.leaseActor(l)
	if err != nil {
		return world.Vec{}, protocol.DirectionStop, err
	}
	if s.tick-a.lastTouch >= ConnectionTimeoutTicks || !finite(a.pos) || s.nav == nil || !s.nav.Fits(a.pos) {
		return world.Vec{}, protocol.DirectionStop, protocol.ErrorFor(protocol.CodeUnauthenticated)
	}
	return a.pos, a.facing, nil
}

// portalActor requires the current connected generation and exact shipped
// portal reach. Caller holds the room lock.
func (s *Service) portalActor(l Lease) (*actor, error) {
	a, err := s.leaseActor(l)
	if err != nil {
		return nil, err
	}
	nav, ok := s.nav.(interface{ NearExit(world.Vec) bool })
	if !ok || !nav.NearExit(a.pos) {
		return nil, protocol.ErrorFor(protocol.CodeInvalidAction)
	}
	return a, nil
}

// CanLeaveAtPortal is a read-only preflight. LeaveAtPortal rechecks after
// durable farm validation; a concurrent move cannot smuggle a stale pose.
func (s *Service) CanLeaveAtPortal(l Lease) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.portalActor(l)
	return err
}
func (s *Service) LeaveAtPortal(l Lease) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.portalActor(l)
	if err != nil {
		return err
	}
	s.remove(a)
	return nil
}

// RevokeSession is intended for a trusted authentication/logout edge, not
// an unauthenticated wire action. It releases the slot immediately.
func (s *Service) RevokeSession(account, session string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.actors[account]; a != nil && a.id.SessionID == session {
		s.remove(a)
	}
}
func (s *Service) Touch(l Lease) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.leaseActor(l)
	if err == nil {
		a.lastTouch = s.tick
	}
	return err
}

// ApplyInput retains only the latest valid direction, not a queue. No number
// of requests can earn more than one fixed movement step per server tick.
func (s *Service) ApplyInput(l Lease, req protocol.MoveRequest) error {
	return s.ApplyInputBeforeMotion(l, req, nil)
}

// ApplyInputBeforeMotion invokes only a local cancellation callback before
// accepting a fresh non-stop direction; no IO or room lock may be taken by it.
func (s *Service) ApplyInputBeforeMotion(l Lease, req protocol.MoveRequest, before func()) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.leaseActor(l)
	if err != nil {
		return err
	}
	if req.Type != protocol.MoveMessageType || req.Seq == 0 || req.Seq > math.MaxInt64 {
		return protocol.ErrorFor(protocol.CodeInvalidRequest)
	}
	switch req.Direction {
	case protocol.DirectionUp, protocol.DirectionDown, protocol.DirectionLeft, protocol.DirectionRight, protocol.DirectionStop:
	default:
		return protocol.ErrorFor(protocol.CodeInvalidAction)
	}
	if req.Seq <= a.lastSeq {
		return protocol.ErrorFor(protocol.CodeRequestConflict)
	}
	if req.Direction != protocol.DirectionStop && before != nil {
		before()
	}
	a.lastSeq = req.Seq
	a.lastInput = s.tick
	a.lastTouch = s.tick
	a.direction = req.Direction
	return nil
}

func validStep(from, to world.Vec, d protocol.Direction) bool {
	if !finite(to) {
		return false
	}
	dx, dy := to.X-from.X, to.Y-from.Y
	const eps = 1e-7
	switch d {
	case protocol.DirectionUp:
		return math.Abs(dx) < eps && dy <= eps && dy >= -StepPixels-eps
	case protocol.DirectionDown:
		return math.Abs(dx) < eps && dy >= -eps && dy <= StepPixels+eps
	case protocol.DirectionLeft:
		return math.Abs(dy) < eps && dx <= eps && dx >= -StepPixels-eps
	case protocol.DirectionRight:
		return math.Abs(dy) < eps && dx >= -eps && dx <= StepPixels+eps
	}
	return false
}

// Tick advances exactly 50ms of authoritative simulation. A single server
// scheduler calls this at 20Hz; elapsed wall-clock/client time is not accepted
// here, deliberately avoiding burst catch-up after a service stall.
func (s *Service) Tick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exhaustedClock() {
		// A service restart is required. Drop all presence rather than wrap an
		// expiry or let an impossible clock retain a stale authenticated lease.
		for _, a := range s.actors {
			s.remove(a)
		}
		return
	}
	s.tick++
	for i, r := range s.rooms {
		// Actors do not collide with each other, so their independent stepping is
		// order-insensitive. Public snapshots sort by UUID, never map iteration.
		for _, a := range r.members {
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
			if s.tick-a.lastInput >= InputTimeoutTicks {
				s.stop(a)
				s.recordMovementTick(a, true, false)
				continue
			}
			if a.direction == protocol.DirectionStop {
				s.stop(a)
				s.recordMovementTick(a, false, false)
				continue
			}
			a.facing = a.direction
			next := s.nav.Step(a.pos, a.direction)
			a.motion = protocol.MotionIdle
			if next != a.pos && validStep(a.pos, next, a.direction) && s.nav.Fits(next) {
				a.pos = next
				a.motion = protocol.MotionWalk
			}
			s.recordMovementTick(a, false, a.motion != protocol.MotionWalk)
		}
		if s.tick%(TickHz/SnapshotHz) == 0 {
			s.publish(i)
		}
	}
}

// recordMovementTick is called exactly once for every connected actor that
// actually reached the authoritative step (including idle, blocked, timeout).
// Room lock is already held. Accepted input sequence is not a movement count.
func (s *Service) recordMovementTick(a *actor, timedOut, blocked bool) {
	m := &a.movementSelf
	oldGate, oldDirection := m.Gate, m.EffectiveDirection
	m.EffectiveDirection = a.direction
	m.Gate = "ready"
	if timedOut {
		m.Gate = "timeout"
	} else if blocked {
		m.Gate = "blocked"
	}
	// Since marks the effective latest processed input/gate boundary, even
	// for a same-direction keepalive. It is not a count of movement steps.
	if m.ActorStep == 0 || m.ProcessedSeq != a.lastSeq || oldGate != m.Gate || oldDirection != m.EffectiveDirection {
		m.EffectiveSinceTick = s.tick
	}
	m.ActorStep++
	m.ProcessedTick = s.tick
	m.ProcessedSeq = a.lastSeq
}

func (s *Service) publish(index int) {
	r := s.rooms[index]
	seq := r.snapshot.Sequence
	if seq < math.MaxUint64 {
		seq++
	}
	next := protocol.TownSnapshot{Type: protocol.SnapshotMessageType, ChannelID: channelID(index), Sequence: seq, ServerTick: s.tick, Peers: make([]protocol.TownPeer, 0, len(r.members))}
	for _, a := range r.members {
		if !a.connected {
			continue
		}
		// Publish private metadata at the same room lock/tick as this pose.
		// A subsequent input or odd tick cannot change the cached pairing.
		a.publishedMovementSelf = a.movementSelf
		a.publishedMovementSelf.AcceptedSeq = a.lastSeq
		next.Peers = append(next.Peers, protocol.TownPeer{PublicActorID: a.publicID, DisplayName: a.id.DisplayName, X: a.pos.X, Y: a.pos.Y, Facing: a.facing, Motion: a.motion, AppearanceKey: protocol.DefaultAppearanceKey})
	}
	sort.Slice(next.Peers, func(i, j int) bool { return next.Peers[i].PublicActorID < next.Peers[j].PublicActorID })
	r.snapshot = next
}

// Snapshot only returns the authenticated lease's own room, with a detached
// peer slice. Reads never move actors or advance the snapshot sequence.
func (s *Service) Snapshot(l Lease) (protocol.TownSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.leaseActor(l)
	if err != nil {
		return protocol.TownSnapshot{}, err
	}
	out := s.rooms[a.room].snapshot
	out.Peers = append(make([]protocol.TownPeer, 0, len(out.Peers)), out.Peers...)
	return out, nil
}

// SnapshotPrediction returns only the requesting lease's private self data,
// captured with the cached public snapshot. Never expose another actor's
// input sequences or lease generation in a peer record.
func (s *Service) SnapshotPrediction(l Lease) (protocol.TownSnapshot, protocol.MovementSelf, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.leaseActor(l)
	if err != nil {
		return protocol.TownSnapshot{}, protocol.MovementSelf{}, err
	}
	snap := s.rooms[a.room].snapshot
	m := a.publishedMovementSelf
	if m.Generation != l.generation {
		return protocol.TownSnapshot{}, protocol.MovementSelf{}, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	found := false
	for _, p := range snap.Peers {
		if p.PublicActorID == a.publicID {
			found = true
			if !m.Valid(snap.ServerTick, p.Motion == protocol.MotionWalk) {
				return protocol.TownSnapshot{}, protocol.MovementSelf{}, protocol.ErrorFor(protocol.CodeUnavailable)
			}
			break
		}
	}
	if !found {
		return protocol.TownSnapshot{}, protocol.MovementSelf{}, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	snap.Peers = append(make([]protocol.TownPeer, 0, len(snap.Peers)), snap.Peers...)
	return snap, m, nil
}
