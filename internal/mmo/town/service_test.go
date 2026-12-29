package town

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

type fakeNav struct{}

func (fakeNav) Spawn() world.Vec { return world.Vec{X: 10, Y: 10} }
func (fakeNav) Fits(p world.Vec) bool {
	return finite(p) && p.X >= 0 && p.X <= 100 && p.Y >= 0 && p.Y <= 100
}
func (n fakeNav) Step(p world.Vec, d protocol.Direction) world.Vec {
	q := p
	switch d {
	case protocol.DirectionUp:
		q.Y -= StepPixels
	case protocol.DirectionDown:
		q.Y += StepPixels
	case protocol.DirectionLeft:
		q.X -= StepPixels
	case protocol.DirectionRight:
		q.X += StepPixels
	}
	if n.Fits(q) {
		return q
	}
	return p
}
func principal(i int) Identity {
	return Identity{fmt.Sprintf("secret-account-%03d", i), fmt.Sprintf("secret-session-%03d", i), fmt.Sprintf("farmer-%03d", i)}
}
func mustJoin(t testing.TB, s *Service, i int, c string) (Lease, protocol.JoinResponse) {
	t.Helper()
	id := principal(i)
	res, err := s.Join(id, c)
	if err != nil {
		t.Fatal(err)
	}
	l, again, err := s.Reconnect(id)
	if err != nil || again != res {
		t.Fatalf("reconnect %+v %v", again, err)
	}
	return l, res
}
func errIs(t *testing.T, err error, code protocol.ErrorCode) {
	t.Helper()
	if err == nil || protocol.ErrorCodeOf(err) != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}
func peer(t testing.TB, s *Service, l Lease, id string) protocol.TownPeer {
	t.Helper()
	snap, err := s.Snapshot(l)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range snap.Peers {
		if p.PublicActorID == id {
			return p
		}
	}
	t.Fatalf("peer not present %s", id)
	return protocol.TownPeer{}
}

func TestRooms50_51_100AndIsolation(t *testing.T) {
	s := NewService(fakeNav{})
	first, res := mustJoin(t, s, 0, "town-001")
	for i := 1; i < 50; i++ {
		mustJoin(t, s, i, "town-001")
	}
	c := s.Channels().Channels
	if len(c) != 2 || c[0].Online != 50 || c[1].Online != 0 || c[1].ID != "town-002" {
		t.Fatal(c)
	}
	_, err := s.Join(principal(50), "town-001")
	errIs(t, err, protocol.CodeChannelFull)
	second, res2 := mustJoin(t, s, 50, "town-002")
	for i := 51; i < 100; i++ {
		mustJoin(t, s, i, "")
	}
	c = s.Channels().Channels
	if len(c) != 3 || c[0].Online != 50 || c[1].Online != 50 || c[2].ID != "town-003" {
		t.Fatal(c)
	}
	a, _ := s.Snapshot(first)
	b, _ := s.Snapshot(second)
	if len(a.Peers) != 50 || len(b.Peers) != 50 || a.ChannelID == b.ChannelID || res.PublicActorID == res2.PublicActorID {
		t.Fatal("room count/identity")
	}
	for _, p := range a.Peers {
		if p.PublicActorID == res2.PublicActorID {
			t.Fatal("cross channel leak")
		}
	}
	raw, _ := json.Marshal(a)
	if strings.Contains(string(raw), "secret-account") || strings.Contains(string(raw), "secret-session") {
		t.Fatal("auth identity leak")
	}
	old := a.Peers[0]
	a.Peers[0].X = 999999
	again, _ := s.Snapshot(first)
	if again.Peers[0] != old || a.Sequence != again.Sequence {
		t.Fatal("snapshot alias or mutation")
	}
}

func TestReconnectLeaseGraceAndRevocation(t *testing.T) {
	s := NewService(fakeNav{})
	l, res := mustJoin(t, s, 1, "")
	err := s.ApplyInput(l, protocol.MoveRequest{Type: "move", Seq: 1, Direction: protocol.DirectionRight})
	if err != nil {
		t.Fatal(err)
	}
	s.Tick()
	s.Tick()
	moved := peer(t, s, l, res.PublicActorID)
	id := principal(1)
	duplicate := id
	duplicate.SessionID = "other"
	_, err = s.Join(duplicate, "")
	errIs(t, err, protocol.CodeForbidden)
	other := principal(2)
	other.SessionID = id.SessionID
	_, err = s.Join(other, "")
	errIs(t, err, protocol.CodeForbidden)
	s.Disconnect(l)
	if s.Channels().Channels[0].Online != 1 {
		t.Fatal("grace not reserved")
	}
	_, err = s.Snapshot(l)
	errIs(t, err, protocol.CodeUnauthenticated)
	for i := 0; i < ReservationTicks-1; i++ {
		s.Tick()
	}
	again, same, err := s.Reconnect(id)
	if err != nil || same != res {
		t.Fatal(same, err)
	}
	p := peer(t, s, again, res.PublicActorID)
	if p.X != moved.X || p.Y != moved.Y || p.Motion != protocol.MotionIdle {
		t.Fatal("reconnect teleported or drifted", p, moved)
	}
	// An old deferred disconnect and old inputs cannot affect the new socket.
	s.Disconnect(l)
	errIs(t, s.ApplyInput(l, protocol.MoveRequest{Type: "move", Seq: 2, Direction: protocol.DirectionRight}), protocol.CodeUnauthenticated)
	if err := s.ApplyInput(again, protocol.MoveRequest{Type: "move", Seq: 1, Direction: protocol.DirectionStop}); err != nil {
		t.Fatal(err)
	}
	s.RevokeSession(id.AccountID, id.SessionID)
	if s.Channels().Channels[0].Online != 0 {
		t.Fatal("revocation didn't release")
	}
	_, err = s.Snapshot(again)
	errIs(t, err, protocol.CodeUnauthenticated)
	_, newRes := mustJoin(t, s, 1, "")
	if newRes.PublicActorID == res.PublicActorID {
		t.Fatal("expired identity reused")
	}
}

func TestMovementBoundedAuthoritativeAndIdle(t *testing.T) {
	s := NewService(fakeNav{})
	l, res := mustJoin(t, s, 1, "")
	req := protocol.MoveRequest{Type: "move", Seq: 1, Direction: protocol.DirectionRight}
	if err := s.ApplyInput(l, req); err != nil {
		t.Fatal(err)
	}
	errIs(t, s.ApplyInput(l, req), protocol.CodeRequestConflict)
	req.Seq = 2
	req.Direction = "teleport"
	errIs(t, s.ApplyInput(l, req), protocol.CodeInvalidAction)
	req.Direction = protocol.DirectionRight
	for i := 2; i <= 1000; i++ {
		req.Seq = uint64(i)
		if err := s.ApplyInput(l, req); err != nil {
			t.Fatal(err)
		}
	}
	before := peer(t, s, l, res.PublicActorID)
	s.Tick()
	// 10Hz snapshot unchanged at the first 20Hz tick.
	if mid := peer(t, s, l, res.PublicActorID); mid != before {
		t.Fatal("snapshot rate changed")
	}
	s.Tick()
	after := peer(t, s, l, res.PublicActorID)
	if after.X-before.X != 2*StepPixels || after.Y != before.Y || after.Motion != protocol.MotionWalk || after.Facing != protocol.DirectionRight {
		t.Fatal(before, after)
	}
	for i := 0; i < 30; i++ {
		s.Tick()
	}
	blocked := peer(t, s, l, res.PublicActorID)
	if blocked.X > 100 || blocked.Motion != protocol.MotionIdle {
		t.Fatal("crossed obstacle", blocked)
	}
	req.Seq = 1001
	req.Direction = protocol.DirectionLeft
	if err := s.ApplyInput(l, req); err != nil {
		t.Fatal(err)
	}
	s.Tick()
	s.Tick()
	req.Seq++
	req.Direction = protocol.DirectionStop
	if err := s.ApplyInput(l, req); err != nil {
		t.Fatal(err)
	}
	s.Tick()
	s.Tick()
	stopped := peer(t, s, l, res.PublicActorID)
	if stopped.X >= blocked.X || stopped.Motion != protocol.MotionIdle || stopped.Facing != protocol.DirectionLeft {
		t.Fatal(stopped)
	}
	for i := 0; i < 20; i++ {
		s.Tick()
	}
	if p := peer(t, s, l, res.PublicActorID); p != stopped {
		t.Fatal("movement after stop", p)
	}
}

func TestConcurrentCapacityAndSnapshotRace(t *testing.T) {
	s := NewService(fakeNav{})
	var wg sync.WaitGroup
	errs := make(chan error, 100)
	leases := make([]Lease, 100)
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := principal(i)
			_, err := s.Join(id, "")
			if err != nil {
				errs <- err
				return
			}
			l, _, err := s.Reconnect(id)
			if err != nil {
				errs <- err
				return
			}
			leases[i] = l
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	// The production scheduler advances at 20Hz; the stress loop below
	// advances 500 ticks in milliseconds. Finish joining before that loop
	// so an arbitrarily scheduled goroutine cannot lose its 300-tick
	// reservation before Reconnect. Expiry is covered by dedicated tests.
	errs = make(chan error, 100)
	for _, l := range leases {
		wg.Add(1)
		go func(l Lease) {
			defer wg.Done()
			for j := 1; j <= 5; j++ {
				err := s.ApplyInput(l, protocol.MoveRequest{Type: "move", Seq: uint64(j), Direction: protocol.DirectionRight})
				if err != nil {
					errs <- err
					return
				}
				s.Tick()
				_, err = s.Snapshot(l)
				if err != nil {
					errs <- err
					return
				}
			}
		}(l)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	c := s.Channels().Channels
	if len(c) != 3 || c[0].Online != 50 || c[1].Online != 50 {
		t.Fatal(c)
	}
}

func TestReservationExpirationAndChannelSwitch(t *testing.T) {
	s := NewService(fakeNav{})
	l, res := mustJoin(t, s, 0, "")
	for i := 1; i < 50; i++ {
		mustJoin(t, s, i, "")
	}
	// Channel switch must invalidate the prior lease, preserve public actor ID,
	// and not leave a visible ghost in the previous room.
	_, err := s.Join(principal(0), "town-002")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Snapshot(l)
	errIs(t, err, protocol.CodeUnauthenticated)
	next, same, err := s.Reconnect(principal(0))
	if err != nil || res.PublicActorID != same.PublicActorID || same.ChannelID != "town-002" {
		t.Fatal(same, err)
	}
	s.Disconnect(next)
	for i := 0; i < ReservationTicks; i++ {
		s.Tick()
	}
	_, _, err = s.Reconnect(principal(0))
	errIs(t, err, protocol.CodeNotFound)
	if s.Channels().Channels[1].Online != 0 {
		t.Fatal("expired grace not cleaned")
	}
	// Pending HTTP join also expires without attaching a socket.
	_, err = s.Join(principal(99), "town-002")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < ReservationTicks; i++ {
		s.Tick()
	}
	_, _, err = s.Reconnect(principal(99))
	errIs(t, err, protocol.CodeNotFound)
}

func TestRiverNavigatorActualTownSweep(t *testing.T) {
	n := RiverNavigator{}
	p := n.Spawn()
	if !n.Fits(p) {
		t.Fatal("shipped spawn blocked", p)
	}
	// Walk every cardinal direction along real town geometry, prove no
	// tunnelling across the boundary/obstacles and 5.25px fixed speed.
	for _, d := range []protocol.Direction{protocol.DirectionUp, protocol.DirectionDown, protocol.DirectionLeft, protocol.DirectionRight} {
		pos := p
		for k := 0; k < 1200; k++ {
			next := n.Step(pos, d)
			if !n.Fits(next) || !validStep(pos, next, d) {
				t.Fatal("invalid step", d, pos, next)
			}
			state := r.State{TownVisit: &r.TownVisit{}, Player: pos}
			state.Move(next.X-pos.X, next.Y-pos.Y)
			if state.Player != next {
				t.Fatal("actual sweep mismatch")
			}
			if next == pos {
				break
			}
			pos = next
			if k == 1199 {
				t.Fatal("failed to encounter actual geometry boundary", d)
			}
		}
	}
}

func TestInputDeadmanAndConnectionTimeout(t *testing.T) {
	s := NewService(fakeNav{})
	l, res := mustJoin(t, s, 0, "")
	if err := s.ApplyInput(l, protocol.MoveRequest{Type: "move", Seq: 1, Direction: protocol.DirectionDown}); err != nil {
		t.Fatal(err)
	}
	// Keep heartbeat, but not direction: movement must stop regardless of the
	// presence heartbeat or a stale duplicate packet.
	for i := 0; i < InputTimeoutTicks+2; i++ {
		if err := s.Touch(l); err != nil {
			t.Fatal(err)
		}
		s.Tick()
	}
	p := peer(t, s, l, res.PublicActorID)
	if p.Motion != protocol.MotionIdle {
		t.Fatal("held direction survived deadline")
	}
	for i := 0; i < 10; i++ {
		s.Tick()
	}
	if v := peer(t, s, l, res.PublicActorID); v != p {
		t.Fatal("drift past deadline")
	}
	for i := 0; i < ConnectionTimeoutTicks; i++ {
		s.Tick()
	}
	_, err := s.Snapshot(l)
	errIs(t, err, protocol.CodeUnauthenticated)
	for i := 0; i < ReservationTicks; i++ {
		s.Tick()
	}
	_, _, err = s.Reconnect(principal(0))
	errIs(t, err, protocol.CodeNotFound)
}

type oversizedNav struct{ fakeNav }

func (oversizedNav) Step(p world.Vec, _ protocol.Direction) world.Vec { p.X += 20; return p }
func TestNavigatorOverspeedIsRejected(t *testing.T) {
	s := NewService(oversizedNav{})
	l, res := mustJoin(t, s, 1, "")
	before := peer(t, s, l, res.PublicActorID)
	if err := s.ApplyInput(l, protocol.MoveRequest{Type: "move", Seq: 1, Direction: protocol.DirectionRight}); err != nil {
		t.Fatal(err)
	}
	s.Tick()
	s.Tick()
	if after := peer(t, s, l, res.PublicActorID); after.X != before.X || after.Y != before.Y || after.Motion != protocol.MotionIdle {
		t.Fatal("oversized step accepted", after)
	}
}

func BenchmarkTown50RealStep(b *testing.B) {
	s := NewService(RiverNavigator{})
	leases := make([]Lease, 50)
	for i := range leases {
		leases[i], _ = mustJoin(b, s, i, "")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d := protocol.DirectionRight
		if (i/4)%2 == 1 {
			d = protocol.DirectionLeft
		}
		for _, l := range leases {
			if err := s.ApplyInput(l, protocol.MoveRequest{Type: "move", Seq: uint64(i + 1), Direction: d}); err != nil {
				b.Fatal(err)
			}
		}
		s.Tick()
	}
}

func TestTickCounterOverflowFailsClosed(t *testing.T) {
	s := NewService(fakeNav{})
	l, _ := mustJoin(t, s, 0, "")
	s.tick = math.MaxUint64 - ConnectionTimeoutTicks
	s.Tick()
	if s.tick != math.MaxUint64-ConnectionTimeoutTicks || s.Channels().Channels[0].Online != 0 {
		t.Fatal("clock wrapped or retained presence")
	}
	_, err := s.Snapshot(l)
	errIs(t, err, protocol.CodeUnavailable)
	_, err = s.Join(principal(1), "")
	errIs(t, err, protocol.CodeUnavailable)
}

func TestTownPortalLeaveRequiresCurrentConnectedLeaseAndActualReach(t *testing.T) {
	s := NewService(RiverNavigator{})
	id := Identity{AccountID: "portal-account", SessionID: "portal-session", DisplayName: "portal-farmer"}
	if _, err := s.Join(id, "town-001"); err != nil {
		t.Fatal(err)
	}
	l, _, err := s.Reconnect(id)
	if err != nil {
		t.Fatal(err)
	}
	if p, f, e := s.CommandPose(l); e != nil || p != (RiverNavigator{}).Spawn() || f != protocol.DirectionDown {
		t.Fatal("current town pose capture", e)
	}
	if err = s.CanLeaveAtPortal(l); protocol.ErrorCodeOf(err) != protocol.CodeInvalidAction {
		t.Fatal("arrival incorrectly treated as exit")
	}
	if err = s.ApplyInput(l, protocol.MoveRequest{Type: protocol.MoveMessageType, Seq: 1, Direction: protocol.DirectionDown}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		s.Tick()
		if s.CanLeaveAtPortal(l) == nil {
			break
		}
	}
	if err = s.CanLeaveAtPortal(l); err != nil {
		t.Fatal("actual exit unreachable", err)
	}
	if err = s.ApplyInput(l, protocol.MoveRequest{Type: protocol.MoveMessageType, Seq: 2, Direction: protocol.DirectionStop}); err != nil {
		t.Fatal(err)
	}
	successor, _, err := s.Reconnect(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, e := s.CommandPose(l); protocol.ErrorCodeOf(e) != protocol.CodeUnauthenticated {
		t.Fatal("stale generation command pose")
	}
	if err = s.LeaveAtPortal(l); protocol.ErrorCodeOf(err) != protocol.CodeUnauthenticated {
		t.Fatal("stale generation left town")
	}
	s.Disconnect(successor)
	if _, _, e := s.CommandPose(successor); protocol.ErrorCodeOf(e) != protocol.CodeUnauthenticated {
		t.Fatal("disconnected command pose")
	}
	if err = s.LeaveAtPortal(successor); protocol.ErrorCodeOf(err) != protocol.CodeUnauthenticated {
		t.Fatal("disconnected lease left town")
	}
	current, _, err := s.Reconnect(id)
	if err != nil {
		t.Fatal(err)
	}
	for range ConnectionTimeoutTicks + ReservationTicks + 1 {
		s.Tick()
	}
	if _, _, e := s.CommandPose(current); protocol.ErrorCodeOf(e) != protocol.CodeUnauthenticated {
		t.Fatal("expired command pose")
	}
	if err = s.LeaveAtPortal(current); protocol.ErrorCodeOf(err) != protocol.CodeUnauthenticated {
		t.Fatal("expired lease left town")
	}
	if present, _ := s.Membership(id.AccountID, id.SessionID); present {
		t.Fatal("expired membership retained")
	}
}

func TestTownRestartGenerationAndEntropyFailClosed(t *testing.T) {
	for _, entropy := range [][]byte{nil, {1, 2}, make([]byte, 8)} {
		if s, e := newServiceWithGeneration(fakeNav{}, strings.NewReader(string(entropy))); s != nil || e == nil {
			t.Fatal("invalid entropy created room service")
		}
	}
	a, e := newServiceWithGeneration(fakeNav{}, strings.NewReader("abcdefgh"))
	if e != nil {
		t.Fatal(e)
	}
	b, e := newServiceWithGeneration(fakeNav{}, strings.NewReader("ijklmnop"))
	if e != nil {
		t.Fatal(e)
	}
	old, _ := mustJoin(t, a, 1, "town-001")
	live, _ := mustJoin(t, b, 1, "town-001")
	if old.Generation() == live.Generation() {
		t.Fatal("restart wire alias")
	}
	if _, _, e = b.FishingPose(old); protocol.ErrorCodeOf(e) != protocol.CodeUnauthenticated {
		t.Fatal("old room lease admitted", e)
	}
}
