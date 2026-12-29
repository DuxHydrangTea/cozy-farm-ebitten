package town

import (
	"encoding/json"
	"math"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

// Frozen V1 behavior witnesses, independent of the proposed new wire DTO.
// Room publishes and accepted direction are not proof of a processed step.
func TestMove01LegacyTownAcceptedVsProcessedAnchor(t *testing.T) {
	s := NewService(fakeNav{})
	la, ja := mustJoin(t, s, 1, "town-001")
	initial, _ := s.Snapshot(la)
	p0 := peer(t, s, la, ja.PublicActorID)
	for seq := uint64(1); seq <= 10; seq++ {
		d := protocol.DirectionRight
		if seq == 10 {
			d = protocol.DirectionDown
		}
		if err := s.ApplyInput(la, protocol.MoveRequest{Type: protocol.MoveMessageType, Seq: seq, Direction: d}); err != nil {
			t.Fatal(err)
		}
	}
	if a := s.actors[la.account]; a.lastSeq != 10 || a.direction != protocol.DirectionDown || a.pos.X != p0.X || a.pos.Y != p0.Y {
		t.Fatal("input advanced position")
	}
	old, _ := s.Snapshot(la)
	if old.Sequence != initial.Sequence || old.ServerTick != initial.ServerTick {
		t.Fatal("input silently published")
	}
	// One unrelated join/reconnect publishes fresh sequence at same tick.
	lb, jb := mustJoin(t, s, 2, "town-001")
	extra, _ := s.Snapshot(la)
	if extra.Sequence <= old.Sequence || extra.ServerTick != old.ServerTick || peer(t, s, la, ja.PublicActorID) != p0 {
		t.Fatal("same-tick publication not witnessed")
	}
	if a := s.actors[la.account]; a.lastSeq != 10 {
		t.Fatal("accepted input lost")
	}
	s.Tick()
	if a := s.actors[la.account]; a.pos.Y != p0.Y+StepPixels {
		t.Fatal("did not apply only latest direction exactly once")
	}
	cached, _ := s.Snapshot(la)
	if cached.Sequence != extra.Sequence || peer(t, s, la, ja.PublicActorID) != p0 {
		t.Fatal("odd tick leaked into cached snapshot")
	}
	// Another actor's reconnect publishes the odd-tick pose under same lock.
	lb2, jb2, err := s.Reconnect(principal(2))
	if err != nil || jb2 != jb || lb2 == lb {
		t.Fatal("reconnect fixture")
	}
	odd, _ := s.Snapshot(la)
	if odd.ServerTick != 1 || odd.Sequence <= cached.Sequence || peer(t, s, la, ja.PublicActorID).Y != p0.Y+StepPixels {
		t.Fatal("odd publish mismatched")
	}
	s.Tick()
	if got := peer(t, s, la, ja.PublicActorID); got.Y != p0.Y+2*StepPixels || got.X != p0.X {
		t.Fatal("burst earned more than one step/tick")
	}
	// Stale and invalid future upper bound input cannot refresh timers or move.
	errIs(t, s.ApplyInput(la, protocol.MoveRequest{Type: protocol.MoveMessageType, Seq: 10, Direction: protocol.DirectionLeft}), protocol.CodeRequestConflict)
	errIs(t, s.ApplyInput(la, protocol.MoveRequest{Type: protocol.MoveMessageType, Seq: math.MaxUint64, Direction: protocol.DirectionLeft}), protocol.CodeInvalidRequest)
	if a := s.actors[la.account]; a.lastSeq != 10 || a.lastInput != 0 || a.direction != protocol.DirectionDown {
		t.Fatal("rejected input mutated actor")
	}
	b, _ := json.Marshal(odd)
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil || len(m) != 5 || m["self"] != nil || m["prediction"] != nil {
		t.Fatal("legacy shape drift")
	}
}

func TestMove01LegacyTownReconnectDeadmanAnchor(t *testing.T) {
	s := NewService(fakeNav{})
	old, j := mustJoin(t, s, 1, "town-001")
	if err := s.ApplyInput(old, protocol.MoveRequest{Type: "move", Seq: 77, Direction: protocol.DirectionLeft}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < InputTimeoutTicks; i++ {
		s.Tick()
	}
	p := peer(t, s, old, j.PublicActorID)
	a := s.actors[old.account]
	if a.direction != protocol.DirectionStop || a.motion != protocol.MotionIdle || a.lastSeq != 77 {
		t.Fatal("deadman stop missing")
	}
	now, j2, err := s.Reconnect(principal(1))
	if err != nil || j2 != j || now.Generation() == old.Generation() {
		t.Fatal("generation not renewed")
	}
	a = s.actors[now.account]
	if a.lastSeq != 0 || a.direction != protocol.DirectionStop || a.motion != protocol.MotionIdle || peer(t, s, now, j.PublicActorID) != p {
		t.Fatal("reconnect did not reset input/retain pose")
	}
	errIs(t, s.ApplyInput(old, protocol.MoveRequest{Type: "move", Seq: 78, Direction: protocol.DirectionRight}), protocol.CodeUnauthenticated)
	if _, err = s.Snapshot(old); err == nil {
		t.Fatal("old lease snapshot accessible")
	}
	if err = s.ApplyInput(now, protocol.MoveRequest{Type: "move", Seq: 1, Direction: protocol.DirectionRight}); err != nil {
		t.Fatal(err)
	}
	s.Tick()
	s.Tick()
	if p2 := peer(t, s, now, j.PublicActorID); p2.X != p.X+2*StepPixels {
		t.Fatal("new lease step proof")
	}
}
