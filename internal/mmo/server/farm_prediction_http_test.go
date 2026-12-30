package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// Real loopback transport with two synthetic accounts: a legacy socket
// retains V1 while the new socket gets only its own private observations.
func TestFarmPredictionActualWireAndLegacyIsolation(t *testing.T) {
	checkFarmPredictionActualWireAndLegacyIsolation(t, protocol.DirectionRight)
}
func TestFarmDiagonalActualWireAndLegacyIsolation(t *testing.T) {
	checkFarmPredictionActualWireAndLegacyIsolation(t, protocol.DirectionDownRight)
}
func checkFarmPredictionActualWireAndLegacyIsolation(t *testing.T, direction protocol.Direction) {
	q := farmWireStart(t, false)
	legacy := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	defer legacy.CloseNow()
	old := farmReadPose(t, legacy, func(p farmservice.FarmPose) bool { return true })
	if legacy.Subprotocol() != "" || old.Prediction != (protocol.MovementSelf{}) {
		t.Fatal("legacy metadata leak")
	}
	h, err := client.New(q.url)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	refresh := [32]byte{1}
	access := [32]byte{2}
	token := base64.RawURLEncoding.EncodeToString(access[:])
	q.auth.mu.Lock()
	q.auth.users[token] = q.other
	q.auth.mu.Unlock()
	a := client.Auth{Account: client.Account{ID: q.other.AccountID, Username: q.other.Username}, FarmID: q.other.FarmID, AccessToken: token, RefreshToken: base64.RawURLEncoding.EncodeToString(refresh[:]), AccessExpiresAt: now.Add(time.Minute), RefreshExpiresAt: now.Add(time.Hour)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := h.OpenFarmPredictionSocket(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	initial, ok := s.LatestFarmPrediction()
	if !ok || initial.Self.AcceptedSeq != 0 || initial.Self.ActorStep != 0 || initial.Pose.Generation != initial.Self.Generation || initial.Lease.AccountID != a.Account.ID {
		t.Fatal("initial private frame", initial, ok)
	}
	wait := func(check func(client.FarmPredictionObservation) bool) client.FarmPredictionObservation {
		t.Helper()
		for {
			if p, ok := s.LatestFarmPrediction(); ok && check(p) {
				return p
			}
			select {
			case <-ctx.Done():
				t.Fatal("prediction timeout", s.Err())
			case <-time.After(time.Millisecond):
			}
		}
	}
	if !s.SetDirectionWithIntent(direction, 11, 1) {
		t.Fatal("intent")
	}
	moved := wait(func(p client.FarmPredictionObservation) bool {
		return p.Pose.Moving && p.Self.AcceptedSeq >= 1 && p.Inputs.Count >= 1
	})
	if moved.Pose.X <= initial.Pose.X || (direction == protocol.DirectionDownRight && (moved.Pose.Y <= initial.Pose.Y || moved.Pose.Facing != protocol.DirectionDown)) || moved.Self.ProcessedSeq != moved.Pose.AckSeq || moved.Self.ProcessedTick != moved.Pose.ServerTick || moved.Self.EffectiveDirection != direction || moved.SentThrough < moved.Pose.AckSeq || moved.Inputs.Samples[0].BindingEpoch != 11 || moved.Inputs.Samples[0].IntentID != 1 || moved.Inputs.Samples[0].Seq != 1 || moved.Inputs.Samples[0].CompletedAt.Before(moved.Inputs.Samples[0].SentAt) {
		t.Fatal("wrong applied boundary", moved)
	}
	if !s.SetDirectionWithIntent(protocol.DirectionStop, 12, 1) {
		t.Fatal("stop")
	}
	stop := wait(func(p client.FarmPredictionObservation) bool {
		if p.Pose.AckSeq < 2 || p.Pose.Moving || p.Self.EffectiveDirection != protocol.DirectionStop {
			return false
		}
		for _, sample := range p.Inputs.Samples[:p.Inputs.Count] {
			if sample.Direction == protocol.DirectionStop && sample.BindingEpoch == 12 && sample.IntentID == 1 && sample.Seq <= p.Pose.AckSeq {
				return true
			}
		}
		return false
	})
	if stop.Self.ActorStep <= moved.Self.ActorStep || stop.Self.ProcessedTick <= moved.Self.ProcessedTick || stop.SentThrough < stop.Pose.AckSeq {
		t.Fatal("step not monotone")
	}
	// IDs may restart after a scope reset; a corresponding successful
	// Stop write must carry the new epoch, not inherit the old edge.
	var bound bool
	for _, sample := range stop.Inputs.Samples[:stop.Inputs.Count] {
		if sample.Direction == protocol.DirectionStop && sample.BindingEpoch == 12 && sample.IntentID == 1 {
			bound = true
		}
	}
	if !bound {
		t.Fatal("new epoch not preserved in actual write", stop.Inputs)
	}
	// Prediction metadata must not make the ordinary stop-admission weaker.
	for {
		if p, l, ok := s.StoppedWitness(); ok {
			if p.Generation != stop.Pose.Generation || l != stop.Lease {
				t.Fatal("wrong lease")
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("stopped authority timeout")
		case <-time.After(time.Millisecond):
		}
	}
	unchanged := farmReadPose(t, legacy, func(p farmservice.FarmPose) bool { return p.ServerTick > old.ServerTick })
	if unchanged.X != old.X || unchanged.Y != old.Y || unchanged.AckSeq != 0 || unchanged.Prediction != (protocol.MovementSelf{}) {
		t.Fatal("foreign motion/ack leaked", unchanged)
	}
	// The V1 raw wire contains only the nine original fields.
	raw, err := encodeFarmMovementFrame(unchanged, false)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil || len(obj) != 9 || obj["self"] != nil {
		t.Fatal("changed legacy wire")
	}
}
