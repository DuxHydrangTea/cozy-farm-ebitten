package server

import (
	"context"
	"encoding/base64"
	"os"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/prediction"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Opt-in wall-clock witness: real server 20Hz/10Hz over loopback TCP/WS,
// real snapshot GET/decode, in-memory QA storage. Not a native FPS/DB claim.
func TestFarmRevisionRebindActualWireTiming(t *testing.T) {
	if os.Getenv("COZY_MMO_REBIND_TIMING") != "1" {
		t.Skip("opt-in 28s checkpoint/UTC transport timing")
	}
	for _, mode := range []string{"utc", "checkpoint"} {
		t.Run(mode, func(t *testing.T) {
			q := farmWireStart(t, false)
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
			defer cancel()
			api, err := client.New(q.url)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			access, refresh := [32]byte{91}, [32]byte{92}
			token := base64.RawURLEncoding.EncodeToString(access[:])
			q.auth.mu.Lock()
			q.auth.users[token] = q.p
			q.auth.mu.Unlock()
			a := client.Auth{Account: client.Account{ID: q.p.AccountID, Username: q.p.Username}, FarmID: q.p.FarmID, AccessToken: token, RefreshToken: base64.RawURLEncoding.EncodeToString(refresh[:]), AccessExpiresAt: now.Add(time.Minute), RefreshExpiresAt: now.Add(time.Hour)}
			socket, err := api.OpenFarmPredictionSocket(ctx, a)
			if err != nil {
				t.Fatal(err)
			}
			defer socket.Close()
			q.repo.mu.Lock()
			snap := farmWireCloneSnapshot(q.repo.farms[q.p.FarmID])
			q.repo.mu.Unlock()
			state, err := domain.Decode(domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data})
			if err != nil {
				t.Fatal(err)
			}
			raw := func() client.FarmPredictionObservation {
				t.Helper()
				for {
					if p, ok := socket.LatestFarmPrediction(); ok {
						return p
					}
					select {
					case <-ctx.Done():
						t.Fatal("missing live pair", socket.Err())
					case <-time.After(time.Millisecond):
					}
				}
			}
			wait := func(check func(client.FarmPredictionObservation) bool) client.FarmPredictionObservation {
				t.Helper()
				for {
					p := raw()
					if check(p) {
						return p
					}
					select {
					case <-ctx.Done():
						t.Fatal("wait timeout", p.Self)
					case <-time.After(8 * time.Millisecond):
					}
				}
			}
			initial := wait(func(p client.FarmPredictionObservation) bool {
				return p.Self.ActorStep > 0 && p.Self.Gate == protocol.MovementReady
			})
			pos := func(p client.FarmPredictionObservation) world.Vec { return world.Vec{X: p.Pose.X, Y: p.Pose.Y} }
			choose := func(p world.Vec, st *r.State, min float64) protocol.Direction {
				t.Helper()
				dirs := []struct {
					dir protocol.Direction
					v   world.Vec
				}{{protocol.DirectionRight, world.Vec{X: 1}}, {protocol.DirectionLeft, world.Vec{X: -1}}, {protocol.DirectionDown, world.Vec{Y: 1}}, {protocol.DirectionUp, world.Vec{Y: -1}}}
				for n := 200.0; n >= min; n -= 5 {
					for _, d := range dirs {
						if st.FarmSweepClear(p, p.Add(d.v.Scale(n))) {
							return d.dir
						}
					}
				}
				t.Fatal("no QA corridor", p, min)
				return protocol.DirectionStop
			}
			if mode == "checkpoint" {
				nudge := choose(pos(initial), state, 20)
				socket.SetDirection(nudge)
				dirty := wait(func(p client.FarmPredictionObservation) bool { return p.Pose.Moving && p.Pose.AckSeq >= 1 })
				socket.SetDirection(protocol.DirectionStop)
				_ = wait(func(p client.FarmPredictionObservation) bool {
					_, _, ok := socket.StoppedWitness()
					return ok && !p.Pose.Moving
				})
				// Start a fresh held direction ~400ms before the actual
				// 28s dirty checkpoint, without crossing back over origin.
				target := dirty.Pose.ServerTick + farmservice.MovementCheckpointTicks - 8
				initial = wait(func(p client.FarmPredictionObservation) bool { return p.Pose.ServerTick >= target })
			}
			dir := choose(pos(initial), state, 65)
			scope := prediction.Scope{Epoch: initial.Lease.Connection, Generation: initial.Lease.Generation, Geometry: 1, Revision: initial.Pose.Revision, Mode: prediction.Farm}
			observation := func(sc prediction.Scope, p client.FarmPredictionObservation) prediction.Observation {
				b := prediction.Boundary{Verified: true, AcceptedSeq: p.Self.AcceptedSeq, EffectiveSeq: p.Self.ProcessedSeq, EffectiveTick: p.Self.ProcessedTick, SentThrough: p.SentThrough, EffectiveDirection: p.Self.EffectiveDirection}
				switch p.Self.Gate {
				case protocol.MovementReady:
					if p.Self.EffectiveDirection == protocol.DirectionStop {
						b.Disposition = prediction.Idle
					} else {
						b.Disposition = prediction.Moved
					}
				case protocol.MovementBlocked:
					b.Disposition = prediction.Blocked
				case protocol.MovementTimeout:
					b.Disposition = prediction.TimedOut
				case protocol.MovementBusy:
					b.Disposition = prediction.Busy
				default:
					b.Disposition = prediction.Suspended
				}
				return prediction.Observation{Scope: sc, Tick: p.Pose.ServerTick, Received: p.Received, Position: pos(p), Facing: p.Pose.Facing, Moving: p.Pose.Moving, Boundary: b}
			}
			var pred prediction.Predictor
			at := time.Now()
			if !pred.Observe(scope, observation(scope, initial), at, state.FarmSweepClear) {
				t.Fatal("seed")
			}
			pred.Advance(scope, at, prediction.Control{Allowed: true, PhysicalNeutral: true, Direction: protocol.DirectionStop}, state.FarmSweepClear)
			intent := pred.Advance(scope, time.Now(), prediction.Control{Allowed: true, Direction: dir}, state.FarmSweepClear)
			if intent.ID == 0 || !socket.SetDirectionWithIntent(dir, scope.Epoch, intent.ID) {
				t.Fatal("held intent")
			}
			var firstMismatch time.Time
			var trigger chan error
			var loaded chan client.Farm
			var loadErr chan error
			get := func() (client.Farm, error) {
				var f client.Farm
				var e error
				for range 4 {
					f, e = api.Farm(ctx, token)
					if e == nil {
						return f, nil
					}
					time.Sleep(15 * time.Millisecond)
				}
				return f, e
			}
			for ctx.Err() == nil {
				p := raw()
				at = time.Now()
				if p.Lease != initial.Lease {
					t.Fatal("lease changed")
				}
				for _, w := range p.Inputs.Samples[:p.Inputs.Count] {
					if w.BindingEpoch == scope.Epoch && w.IntentID == intent.ID && w.Seq <= p.SentThrough && !w.CompletedAt.IsZero() && !w.CompletedAt.After(p.Received) {
						pred.RecordSent(prediction.Sent{Scope: scope, IntentID: w.IntentID, Direction: w.Direction, Sequence: w.Seq})
					}
				}
				if p.Pose.Revision == scope.Revision && firstMismatch.IsZero() {
					if p.Pose.ServerTick > pred.Status().ServerTick {
						if !pred.Observe(scope, observation(scope, p), at, state.FarmSweepClear) {
							t.Fatal("old observation")
						}
					}
					i := pred.Advance(scope, at, prediction.Control{Allowed: true, Direction: dir}, state.FarmSweepClear)
					socket.SetDirectionWithIntent(dir, scope.Epoch, i.ID)
					if mode == "utc" && trigger == nil && p.Pose.Moving && pred.Status().Active && p.Pose.AckSeq > 0 {
						trigger = make(chan error, 1)
						q.clock.Advance(time.Minute)
						go func() { _, e := get(); trigger <- e }()
					}
				} else if p.Pose.Revision > scope.Revision {
					if firstMismatch.IsZero() {
						firstMismatch = at
						loaded = make(chan client.Farm, 1)
						loadErr = make(chan error, 1)
						go func() {
							f, e := get()
							if e != nil {
								loadErr <- e
							} else {
								loaded <- f
							}
						}()
					}
					socket.SetDirection(dir)
					select {
					case e := <-loadErr:
						t.Fatal("validated refresh", e)
					case f := <-loaded:
						st, e := domain.Decode(domain.Farm{SchemaVersion: f.SchemaVersion, LastSimulatedAt: f.LastSimulatedAt, Data: f.Snapshot})
						if e != nil {
							t.Fatal(e)
						}
						p = raw()
						at = time.Now()
						next := scope
						next.Revision = f.Revision
						next.Geometry++
						if p.Pose.Revision != next.Revision || !pred.RebindRevision(next, observation(next, p), at, st.FarmSweepClear) {
							t.Fatal("new geometry did not rebind", p.Pose, p.Self, pred.Status(), at.Sub(firstMismatch))
						}
						if i := pred.Advance(next, at, prediction.Control{Allowed: true, Direction: dir}, st.FarmSweepClear); i.ID != intent.ID {
							t.Fatal("intent reset", i)
						}
						if v, ok := pred.Sample(next, at.Add(8*time.Millisecond), st.FarmSweepClear); !ok || !v.Moving {
							t.Fatal("resume inactive", v)
						}
						t.Logf("%s revision %d→%d, tick=%d, first mismatch→GET/decode+rebind %.3f ms, same held intent %d, no neutral", mode, scope.Revision, next.Revision, p.Pose.ServerTick, float64(at.Sub(firstMismatch))/float64(time.Millisecond), intent.ID)
						return
					default:
					}
				}
				if trigger != nil {
					select {
					case e := <-trigger:
						if e != nil {
							t.Fatal("UTC trigger", e)
						}
					default:
					}
				}
				time.Sleep(16 * time.Millisecond)
			}
			t.Fatal("no new revision observed", mode, socket.Err())
		})
	}
}
