//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
)

// Train the actual adapter with a held edge and real collision geometry.
// This purposely stops between outbound snapshots, not at an ACK boundary.
func farmStopTestHeld(t *testing.T) (*mmoFarmPrediction, mmoFarmPredictionContext, client.FarmPredictionObservation, prediction.Visual, time.Time) {
	t.Helper()
	a, c, pos, at, anchor, binding := farmPredictionStart(t)
	for i, ms := range []int{32, 48, 64, 80} {
		farmPredictionTestAdvance(a, c, anchor, i+3, at.Add(time.Duration(ms)*time.Millisecond), protocol.DirectionRight, true, false)
	}
	raw := farmPredictionTestFrame(c, pos.Add(world.Vec{X: prediction.StepPixels}), 102, 1, 1, protocol.DirectionRight, protocol.MovementReady, at.Add(95*time.Millisecond))
	raw.Self.EffectiveSinceTick = 102
	raw.Inputs.Count = 1
	raw.Inputs.Samples[0] = client.MovementInputSample{Seq: 1, BindingEpoch: binding.epoch, IntentID: binding.intent, Direction: protocol.DirectionRight, SentAt: at.Add(19 * time.Millisecond), CompletedAt: at.Add(21 * time.Millisecond)}
	farmPredictionTestAdvance(a, c, raw, 7, at.Add(96*time.Millisecond), protocol.DirectionRight, true, false)
	last, ok := a.sample(c, 7, at.Add(112*time.Millisecond), true)
	if !ok || last.Position.X <= raw.Pose.X {
		t.Fatalf("missing held prediction: %+v / %+v", last, raw.Pose)
	}
	return a, c, raw, last, at
}

func TestMMOFarmPhysicalStopHandoff(t *testing.T) {
	a, c, raw, last, at := farmStopTestHeld(t)
	before, _ := json.Marshal(c.state)
	binding := farmPredictionTestAdvance(a, c, raw, 8, at.Add(128*time.Millisecond), protocol.DirectionStop, true, true)
	if binding != (mmoFarmBinding{}) || a.core.Status().Active {
		t.Fatal("physical Stop kept a simulation leg or bound a movement intent")
	}
	v, ok := a.sample(c, 8, at.Add(128*time.Millisecond), true)
	if !ok || v.Position != last.Position || v.Moving {
		t.Fatalf("release jumped back to V1 instead of holding actual last feet: last=%+v got=%+v ok=%t", last, v, ok)
	}
	// A current authoritative stopped receipt was processed, but its
	// confirmed feet are still slightly behind the displayed prediction.
	stop := farmPredictionTestFrame(c, world.Vec{X: raw.Pose.X, Y: raw.Pose.Y}, 104, 2, 2, protocol.DirectionStop, protocol.MovementReady, at.Add(195*time.Millisecond))
	stop.Self.EffectiveSinceTick = 104
	prior := v
	for i, ms := range []int{144, 160, 176, 192, 208, 224, 240, 256, 272, 288, 304, 320, 336, 352, 368} {
		w := raw
		if ms >= 195 {
			w = stop
		}
		now := at.Add(time.Duration(ms) * time.Millisecond)
		farmPredictionTestAdvance(a, c, w, i+9, now, protocol.DirectionStop, true, true)
		v, ok = a.sample(c, i+9, now, true)
		if !ok || v.Moving || math.Abs(v.Position.X-prior.Position.X) > 1.681 || v.Position.Y != prior.Position.Y ||
			world.Dist2(v.Position, world.Vec{X: w.Pose.X, Y: w.Pose.Y}) > prediction.MaxAheadPixels*prediction.MaxAheadPixels ||
			!c.state.FarmSweepClear(world.Vec{X: w.Pose.X, Y: w.Pose.Y}, v.Position) {
			t.Fatalf("unsafe or discontinuous stop settle ms=%d: previous=%+v now=%+v ok=%t", ms, prior, v, ok)
		}
		prior = v
	}
	if v.Position != (world.Vec{X: stop.Pose.X, Y: stop.Pose.Y}) {
		t.Fatalf("settle did not converge to exact stopped authority: %+v", v)
	}
	// Neither repeated draws nor newer Stop receipts renew the local
	// handoff deadline; authority remains displayed by the old path.
	now := at.Add(384 * time.Millisecond)
	farmPredictionTestAdvance(a, c, stop, 24, now, protocol.DirectionStop, true, true)
	if _, ok := a.sample(c, 24, now, true); ok {
		t.Fatal("Stop handoff extended beyond fixed freshness budget")
	}
	after, _ := json.Marshal(c.state)
	if !bytes.Equal(before, after) || a.core.Status().Active {
		t.Fatal("render-only handoff changed state or active prediction")
	}
}

func TestMMOFarmPhysicalStopHandoffHardBarriers(t *testing.T) {
	for _, tc := range []string{"modal", "synthetic-stop", "revision", "blocked", "busy", "stale", "draw-focus", "new-socket"} {
		t.Run(tc, func(t *testing.T) {
			a, c, raw, _, at := farmStopTestHeld(t)
			farmPredictionTestAdvance(a, c, raw, 8, at.Add(128*time.Millisecond), protocol.DirectionStop, true, true)
			if _, ok := a.sample(c, 8, at.Add(128*time.Millisecond), true); !ok {
				t.Fatal("no handoff to invalidate")
			}
			now := at.Add(144 * time.Millisecond)
			allowed, neutral, draw := true, true, true
			switch tc {
			case "modal":
				allowed = false
			case "synthetic-stop":
				neutral = false
			case "revision":
				c.revision++
				raw.Pose.Revision++
			case "blocked", "busy":
				gate, effective := protocol.MovementBlocked, protocol.DirectionRight
				if tc == "busy" {
					gate, effective = protocol.MovementBusy, protocol.DirectionStop
				}
				raw = farmPredictionTestFrame(c, world.Vec{X: raw.Pose.X, Y: raw.Pose.Y}, 104, 2, 2, effective, gate, now)
			case "stale":
				now = at.Add(450 * time.Millisecond)
			case "draw-focus":
				draw = false
			case "new-socket":
				c.socket = &client.FarmSocket{}
				c.lease.Generation++
			}
			farmPredictionTestAdvance(a, c, raw, 9, now, protocol.DirectionStop, allowed, neutral)
			if _, ok := a.sample(c, 9, now, draw); ok {
				t.Fatal("hard barrier continued Stop presentation")
			}
		})
	}
}
