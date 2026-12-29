package town

import (
	"encoding/json"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

func townPredictionRead(t testing.TB, s *Service, l Lease) (protocol.TownSnapshot, protocol.MovementSelf) {
	t.Helper()
	snap, m, err := s.SnapshotPrediction(l)
	if err != nil {
		t.Fatal(err)
	}
	return snap, m
}
func TestTownPredictionCapturedWithPrivatePose(t *testing.T) {
	s := NewService(fakeNav{})
	la, ja := mustJoin(t, s, 1, "town-001")
	init, im := townPredictionRead(t, s, la)
	if im.Generation != la.Generation() || im.ActorStep != 0 || im.AcceptedSeq != 0 || im.ProcessedSeq != 0 || im.ProcessedTick != 0 || im.EffectiveDirection != protocol.DirectionStop || im.Gate != "ready" {
		t.Fatal(init, im)
	}
	for i := uint64(1); i <= 10; i++ {
		if err := s.ApplyInput(la, protocol.MoveRequest{Type: "move", Seq: i, Direction: protocol.DirectionRight}); err != nil {
			t.Fatal(err)
		}
	}
	stale, sm := townPredictionRead(t, s, la)
	if stale.Sequence != init.Sequence || sm != im {
		t.Fatal("unpublished input leaked into cached snapshot")
	}
	lb, jb := mustJoin(t, s, 2, "town-001")
	same, mm := townPredictionRead(t, s, la)
	if same.ServerTick != init.ServerTick || same.Sequence <= init.Sequence || mm.AcceptedSeq != 10 || mm.ProcessedSeq != 0 || mm.ActorStep != 0 || !mm.Follows(im) {
		t.Fatal("same-tick accepted not processed", same, mm)
	}
	other, om := townPredictionRead(t, s, lb)
	if other.Sequence != same.Sequence || om.Generation != lb.Generation() || om.AcceptedSeq != 0 || om.ProcessedSeq != 0 || om.Generation == mm.Generation {
		t.Fatal("cross-actor metadata leak")
	}
	raw, _ := json.Marshal(other)
	if strings.Contains(string(raw), "generation") || strings.Contains(string(raw), "accepted_seq") || strings.Contains(string(raw), "processed_seq") || strings.Contains(string(raw), "secret-account") || strings.Contains(string(raw), "secret-session") {
		t.Fatal("legacy peer shape leaked")
	}
	s.Tick()
	oddCached, oc := townPredictionRead(t, s, la)
	if oddCached.Sequence != same.Sequence || oc != mm {
		t.Fatal("odd tick metadata leaked")
	}
	lb2, jb2, err := s.Reconnect(principal(2))
	if err != nil || jb2 != jb || lb2 == lb {
		t.Fatal(err)
	}
	odd, pm := townPredictionRead(t, s, la)
	if odd.ServerTick != 1 || pm.ActorStep != 1 || pm.ProcessedTick != 1 || pm.ProcessedSeq != 10 || pm.AcceptedSeq != 10 || pm.EffectiveDirection != protocol.DirectionRight || pm.Gate != "ready" || !pm.Follows(mm) {
		t.Fatal(odd, pm)
	}
	self := peer(t, s, la, ja.PublicActorID)
	if self.X != 10+StepPixels || self.Motion != protocol.MotionWalk {
		t.Fatal(self)
	}
	if err = s.ApplyInput(la, protocol.MoveRequest{Type: "move", Seq: 11, Direction: protocol.DirectionStop}); err != nil {
		t.Fatal(err)
	}
	// Another join produces the same tick, accepted new stop but previous
	// walk pose and processed direction. Never infer stop already applied.
	mustJoin(t, s, 3, "town-001")
	again, am := townPredictionRead(t, s, la)
	if again.ServerTick != odd.ServerTick || am.ActorStep != pm.ActorStep || am.AcceptedSeq != 11 || am.ProcessedSeq != 10 || am.EffectiveDirection != protocol.DirectionRight || !am.Follows(pm) || peer(t, s, la, ja.PublicActorID) != self {
		t.Fatal(again, am)
	}
	s.Tick()
	stop, st := townPredictionRead(t, s, la)
	if stop.ServerTick != 2 || st.ActorStep != 2 || st.ProcessedTick != 2 || st.ProcessedSeq != 11 || st.EffectiveDirection != protocol.DirectionStop || st.EffectiveSinceTick != 2 || !st.Follows(am) {
		t.Fatal(stop, st)
	}
	if p := peer(t, s, la, ja.PublicActorID); p.X != self.X || p.Y != self.Y || p.Motion != protocol.MotionIdle {
		t.Fatal("stop moved")
	}
	// A keepalive sequence is not extra movement. Effective since marks
	// the tick that processed the new input, even for equal direction.
	if err = s.ApplyInput(la, protocol.MoveRequest{Type: "move", Seq: 12, Direction: protocol.DirectionStop}); err != nil {
		t.Fatal(err)
	}
	s.Tick()
	s.Tick()
	_, ka := townPredictionRead(t, s, la)
	if ka.ActorStep != 4 || ka.ProcessedSeq != 12 || ka.EffectiveSinceTick != 3 || !ka.Follows(st) {
		t.Fatal(ka)
	}
	// Snapshot result slice must be detached.
	stop.Peers[0].X = 99999
	again, _ = townPredictionRead(t, s, la)
	for _, p := range again.Peers {
		if p.X == 99999 {
			t.Fatal("snapshot alias")
		}
	}
}

func TestTownPredictionBlockedDeadmanReconnect(t *testing.T) {
	s := NewService(fakeNav{})
	l, j := mustJoin(t, s, 1, "town-001")
	if err := s.ApplyInput(l, protocol.MoveRequest{Type: "move", Seq: 1, Direction: protocol.DirectionLeft}); err != nil {
		t.Fatal(err)
	}
	s.Tick()
	s.Tick()
	_, m := townPredictionRead(t, s, l)
	if m.ActorStep != 2 || m.ProcessedTick != 2 || m.ProcessedSeq != 1 || m.Gate != "blocked" || peer(t, s, l, j.PublicActorID).Motion != protocol.MotionIdle {
		t.Fatal(m)
	}
	for i := 2; i < InputTimeoutTicks; i++ {
		s.Tick()
	}
	_, timeout := townPredictionRead(t, s, l)
	if timeout.ActorStep != InputTimeoutTicks || timeout.ProcessedTick != InputTimeoutTicks || timeout.Gate != "timeout" || timeout.EffectiveDirection != protocol.DirectionStop || timeout.ProcessedSeq != 1 || !timeout.Follows(m) {
		t.Fatal(timeout)
	}
	p := peer(t, s, l, j.PublicActorID)
	next, j2, err := s.Reconnect(principal(1))
	if err != nil || j2 != j || next.Generation() == l.Generation() {
		t.Fatal(err)
	}
	_, anchor := townPredictionRead(t, s, next)
	if anchor.Generation != next.Generation() || anchor.ActorStep != 0 || anchor.AcceptedSeq != 0 || anchor.ProcessedSeq != 0 || anchor.ProcessedTick != 0 || anchor.EffectiveSinceTick != 0 || peer(t, s, next, j.PublicActorID) != p {
		t.Fatal(anchor)
	}
	if _, _, err = s.SnapshotPrediction(l); err == nil {
		t.Fatal("old lease prediction exposed")
	}
	// New sequence restarted at one independently of stale previous lease.
	if err = s.ApplyInput(next, protocol.MoveRequest{Type: "move", Seq: 1, Direction: protocol.DirectionRight}); err != nil {
		t.Fatal(err)
	}
	errIs(t, s.ApplyInput(l, protocol.MoveRequest{Type: "move", Seq: 2, Direction: protocol.DirectionLeft}), protocol.CodeUnauthenticated)
	s.Tick()
	s.Tick()
	_, m = townPredictionRead(t, s, next)
	if m.ActorStep != 2 || m.ProcessedTick != InputTimeoutTicks+2 || m.AcceptedSeq != 1 || m.ProcessedSeq != 1 || m.Generation != next.Generation() || !m.Follows(anchor) {
		t.Fatal(m)
	}
	s.Disconnect(next)
	if _, _, err = s.SnapshotPrediction(next); err == nil {
		t.Fatal("terminal lease still visible")
	}
}
