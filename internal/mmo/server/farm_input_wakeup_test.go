package server

import (
	"context"
	"encoding/base64"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
)

// Actual edge + 20Hz farmservice + TCP/WS, no real player account or save.
// This also checks the first predicted move AFTER the 2s input timeout,
// not merely that the public StoppedWitness is true.
func TestFarmPredictionIdleWakeupFirstPressAndReconnect(t *testing.T) {
	q := farmWireStart(t, false)
	api, err := client.New(q.url)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	refresh, access := [32]byte{51}, [32]byte{52}
	token := base64.RawURLEncoding.EncodeToString(access[:])
	q.auth.mu.Lock()
	q.auth.users[token] = q.p
	q.auth.mu.Unlock()
	a := client.Auth{Account: client.Account{ID: q.p.AccountID, Username: q.p.Username}, FarmID: q.p.FarmID, AccessToken: token, RefreshToken: base64.RawURLEncoding.EncodeToString(refresh[:]), AccessExpiresAt: now.Add(time.Minute), RefreshExpiresAt: now.Add(time.Hour)}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	s, err := api.OpenFarmPredictionSocket(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	q.repo.mu.Lock()
	snap := farmWireCloneSnapshot(q.repo.farms[q.p.FarmID])
	q.repo.mu.Unlock()
	state, err := domain.Decode(domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data})
	if err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(3100 * time.Millisecond)
	var anchor client.FarmPredictionObservation
	samples := 0
	for time.Now().Before(until) {
		p, lease, ok := s.StoppedWitness()
		raw, live := s.LatestFarmPrediction()
		if !ok || !live || lease != raw.Lease || p.AckSeq != 0 || raw.Pose.AckSeq != 0 || raw.Self.Gate != protocol.MovementReady || raw.Inputs.Count != 0 {
			t.Fatal("idle witness/ready gate or unexpectedly written Stop", p, raw.Self, ok, live)
		}
		anchor = raw
		samples++
		time.Sleep(5 * time.Millisecond)
	}
	t.Logf("actual V2 farm idle 3.1s: %d/ %d witness+Ready, zero move messages, actor ticks %d", samples, samples, anchor.Self.ActorStep)
	pos := world.Vec{X: anchor.Pose.X, Y: anchor.Pose.Y}
	dir := protocol.DirectionRight
	if !state.FarmSweepClear(pos, pos.Add(world.Vec{X: prediction.StepPixels})) {
		t.Fatal("fixture lacks right sweep")
	}
	scope := prediction.Scope{Epoch: anchor.Lease.Connection, Generation: anchor.Lease.Generation, Geometry: 1, Revision: snap.Revision, Mode: prediction.Farm}
	o := prediction.Observation{Scope: scope, Tick: anchor.Pose.ServerTick, Received: anchor.Received, Position: pos, Facing: anchor.Pose.Facing, Boundary: prediction.Boundary{Verified: true, AcceptedSeq: anchor.Self.AcceptedSeq, EffectiveSeq: anchor.Self.ProcessedSeq, EffectiveTick: anchor.Self.ProcessedTick, EffectiveDirection: anchor.Self.EffectiveDirection, Disposition: prediction.Idle, SentThrough: anchor.SentThrough}}
	var pred prediction.Predictor
	at := time.Now()
	if !pred.Observe(scope, o, at, state.FarmSweepClear) {
		t.Fatal("idle observation refused")
	}
	pred.Advance(scope, at, prediction.Control{Allowed: true, PhysicalNeutral: true, Direction: protocol.DirectionStop}, state.FarmSweepClear)
	edge := time.Now()
	intent := pred.Advance(scope, edge, prediction.Control{Allowed: true, Direction: dir}, state.FarmSweepClear)
	if intent.ID == 0 || !s.SetPhysicalDirectionWithIntent(dir, scope.Epoch, intent.ID) {
		t.Fatal("first post-idle edge refused")
	}
	v, ok := pred.Sample(scope, edge.Add(8*time.Millisecond), state.FarmSweepClear)
	if !ok || !v.Moving || v.Position.X <= pos.X {
		t.Fatal("first post-idle visual prediction disabled", v, pred.Status())
	}
	wait := func(check func(client.FarmPredictionObservation) bool) client.FarmPredictionObservation {
		t.Helper()
		for {
			if raw, ok := s.LatestFarmPrediction(); ok && check(raw) {
				return raw
			}
			select {
			case <-ctx.Done():
				t.Fatal("actual wire timeout", s.Err())
			case <-time.After(time.Millisecond):
			}
		}
	}
	moved := wait(func(raw client.FarmPredictionObservation) bool {
		return raw.Pose.Moving && raw.Pose.AckSeq >= 1 && raw.Inputs.Count >= 1
	})
	first := moved.Inputs.Samples[0]
	if moved.Self.Gate != protocol.MovementReady || first.Direction != dir || first.BindingEpoch != scope.Epoch || first.IntentID != intent.ID {
		t.Fatal("wrong first write/processed boundary", moved)
	}
	t.Logf("first post-idle local visual +%.2fpx @8ms (scripted sample); edge→write reserve %.3fms, processed pose received %.3fms", v.Position.X-pos.X, float64(first.SentAt.Sub(edge))/float64(time.Millisecond), float64(moved.Received.Sub(edge))/float64(time.Millisecond))
	// Moving keepalive must continue, otherwise a held direction times out.
	held := wait(func(raw client.FarmPredictionObservation) bool {
		return raw.Pose.AckSeq >= 5 && raw.Self.EffectiveDirection == dir
	})
	if held.Self.Gate != protocol.MovementReady && held.Self.Gate != protocol.MovementBlocked {
		t.Fatal("hold lost gate", held)
	}
	s.SetDirection(protocol.DirectionStop)
	stopped := wait(func(raw client.FarmPredictionObservation) bool {
		_, _, ok := s.StoppedWitness()
		return ok && !raw.Pose.Moving && raw.Pose.AckSeq > held.Pose.AckSeq
	})
	// After a real Stop, the gate and exact stopped seq stay steady for
	// another full timeout window (not just the opening idle case).
	until = time.Now().Add(3100 * time.Millisecond)
	afterStopSamples := 0
	for time.Now().Before(until) {
		p, l, witness := s.StoppedWitness()
		raw, live := s.LatestFarmPrediction()
		if !witness || !live || l != stopped.Lease || p.AckSeq != stopped.Pose.AckSeq || raw.Self.Gate != protocol.MovementReady || p.Moving {
			t.Fatal("post-Stop idle flicker/timeout", p, raw.Self, witness)
		}
		afterStopSamples++
		time.Sleep(5 * time.Millisecond)
	}
	t.Logf("after real Stop: %d/%d witness+Ready; moving hold had %d ACKed inputs", afterStopSamples, afterStopSamples, held.Pose.AckSeq)
	oldLease := stopped.Lease
	s.Close()
	select {
	case <-s.Done():
	case <-ctx.Done():
		t.Fatal("old workers remain")
	}
	reopened, err := api.OpenFarmPredictionSocket(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	after, ok := reopened.LatestFarmPrediction()
	if !ok || after.Lease == oldLease || after.Pose.AckSeq != 0 || after.Inputs.Count != 0 || after.Pose.Moving {
		t.Fatal("reconnect retained old input", after)
	}
	if s.SetDirection(dir) {
		t.Fatal("stale socket accepted input")
	}
}
