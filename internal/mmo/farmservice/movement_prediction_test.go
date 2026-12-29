package farmservice

import (
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestFarmPredictionProcessedBoundary(t *testing.T) {
	s, repo, _ := testService(t)
	l, p := openTest(t, s, owner, farmID, "predict")
	if !p.Prediction.Valid(p.ServerTick, p.Moving) || p.Prediction.ActorStep != 0 {
		t.Fatal(p.Prediction)
	}
	for seq := uint64(1); seq <= 999; seq++ {
		if err := s.MoveInput(l, seq, protocol.DirectionRight); err != nil {
			t.Fatal(err)
		}
	}
	accepted := getPose(t, s, l)
	if accepted.AckSeq != 999 || accepted.Prediction.ProcessedSeq != 0 || accepted.X != p.X {
		t.Fatal("message treated as step", accepted)
	}
	s.TickMovement()
	one := getPose(t, s, l)
	if one.Prediction.ActorStep != 1 || one.Prediction.ProcessedSeq != 999 || one.Prediction.ProcessedTick != one.ServerTick || one.X != p.X+MovementStepPixels || !one.Prediction.Valid(one.ServerTick, one.Moving) {
		t.Fatal(one)
	}
	// Skip a real global tick by holding this farm's entry lock. TickMovement
	// never blocks other farms or later replays the skipped displacement.
	e, err := s.movement.acquire(farmID, false, false)
	if err != nil {
		t.Fatal(err)
	}
	s.TickMovement()
	s.movement.release(farmID, e)
	s.TickMovement()
	next := getPose(t, s, l)
	if next.ServerTick-one.ServerTick != 2 || next.Prediction.ActorStep-one.Prediction.ActorStep != 1 || next.X != one.X+MovementStepPixels || !next.Prediction.Follows(one.Prediction) {
		t.Fatal("skipped tick counted as motion", next)
	}
	// A keepalive can advance ack without any additional steps.
	if err := s.MoveInput(l, 1000, protocol.DirectionRight); err != nil {
		t.Fatal(err)
	}
	keep := getPose(t, s, l)
	if keep.AckSeq != 1000 || keep.Prediction.ActorStep != next.Prediction.ActorStep || keep.Prediction.ProcessedSeq != 999 {
		t.Fatal(keep)
	}
	s.TickMovement()
	moved := getPose(t, s, l)
	if moved.Prediction.ProcessedSeq != 1000 || moved.Prediction.ActorStep != next.Prediction.ActorStep+1 || moved.Prediction.EffectiveSinceTick != moved.ServerTick {
		t.Fatal(moved)
	}
	if err = s.MoveInput(l, 1001, protocol.DirectionStop); err != nil {
		t.Fatal(err)
	}
	s.TickMovement()
	stop := getPose(t, s, l)
	if stop.Moving || stop.Prediction.EffectiveDirection != protocol.DirectionStop || stop.Prediction.Gate != protocol.MovementReady || !stop.Prediction.Valid(stop.ServerTick, stop.Moving) {
		t.Fatal(stop)
	}
	raw, _ := json.Marshal(stop)
	var obj map[string]json.RawMessage
	_ = json.Unmarshal(raw, &obj)
	if len(obj) != 9 || obj["Prediction"] != nil || obj["self"] != nil {
		t.Fatal("V1 shape", string(raw))
	}
	if repo.commits != 0 {
		t.Fatal("prediction metadata touched DB")
	}
}

func TestFarmPredictionBusyTimeoutAndReconnect(t *testing.T) {
	s, repo, clock := testCadence(t, nil)
	l, p := openTest(t, s, owner, farmID, "a")
	req := toolReq(1, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armTest(t, s, l, req)
	releaseTest(t, s, l, req)
	// At or after impactAt a pending action remains busy until the due
	// transaction is processed. The server accepts input seq but stops.
	clock.Advance(time.Second)
	if err := s.MoveInput(l, 1, protocol.DirectionRight); err != nil {
		t.Fatal(err)
	}
	s.TickMovement()
	busy := getPose(t, s, l)
	if busy.AckSeq != 1 || busy.Prediction.ProcessedSeq != 1 || busy.Prediction.Gate != protocol.MovementBusy || busy.Prediction.EffectiveDirection != protocol.DirectionStop || busy.Moving || busy.X != p.X {
		t.Fatal("busy ACK misrepresented", busy)
	}
	// No due actions are executed in this test; reopen retires pending.
	newLease, newPose := openTest(t, s, owner, farmID, "b")
	if newLease == l || newPose.Prediction.ActorStep != 0 || newPose.Prediction.Generation == busy.Prediction.Generation {
		t.Fatal("stale prediction epoch")
	}
	if err := s.MoveInput(l, 2, protocol.DirectionRight); err == nil {
		t.Fatal("stale accepted")
	}
	if err := s.MoveInput(newLease, 1, protocol.DirectionRight); err != nil {
		t.Fatal(err)
	}
	for range MovementInputTimeout {
		_ = s.TouchMovement(newLease)
		s.TickMovement()
	}
	timed := getPose(t, s, newLease)
	if timed.Prediction.Gate != protocol.MovementTimeout || timed.Prediction.EffectiveDirection != protocol.DirectionStop || timed.Moving {
		t.Fatal("timeout", timed)
	}
	if repo.commits != 0 {
		t.Fatal("metadata/game tick wrote DB")
	}
}
