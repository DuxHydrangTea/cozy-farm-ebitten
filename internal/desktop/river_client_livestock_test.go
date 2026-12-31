//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestClientLivestockRoamsDayNightRainAndZeroDrawAllocs(t *testing.T) {
	server := time.Date(2026, 12, 31, 18, 15, 0, 0, time.UTC) // 01:15 AM Vietnam time (night)
	local := time.Unix(500, 0)
	s, customIdx, _ := customRenderPenFixture(t, r.Barn)
	for len(s.Objects[customIdx].Herd) < 8 {
		nextID := len(s.Objects[customIdx].Herd) + 100
		s.Objects[customIdx].Herd = append(s.Objects[customIdx].Herd, r.Animal{ID: nextID, LifeStage: 2})
	}
	feelClockFixture(t, s, server)
	s.PreparePenLayouts()

	for _, tc := range []struct {
		name   string
		minute int
		phase  int
	}{
		{"sunny_noon", 12 * 60, 0},
		{"late_night_1am", 1 * 60, 0},
		{"heavy_rain", 14 * 60, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cp := *s
			cp.Minutes = (s.Minutes/r.Day)*r.Day + tc.minute
			cp.Phase = tc.phase
			cp.Remaining = 120
			cp.PreparePenLayouts()
			before, err := json.Marshal(&cp)
			if err != nil {
				t.Fatal(err)
			}

			g := &riverGame{s: &cp}
			g.updateMMOCosmetic("owner", "farm", server, local, 1, true, true)

			var initial [16]world.Vec
			herdCount := len(cp.Objects[customIdx].Herd)
			for slot := 0; slot < herdCount; slot++ {
				p, ok := g.riverLivestockPose(customIdx, slot)
				if !ok {
					t.Fatalf("slot %d hidden in %s", slot, tc.name)
				}
				if !cp.LivestockStepClear(cp.Objects[customIdx].Kind, p.Position, p.Position) {
					t.Fatalf("slot %d unsafe initial pose %v", slot, p.Position)
				}
				initial[slot] = p.Position
			}

			movedSlots := make([]bool, herdCount)
			sawWalk := false
			for step := 1; step <= 360; step++ { // 6 seconds at 60 FPS
				now := local.Add(time.Duration(step) * time.Second / 60)
				g.updateMMOCosmetic("owner", "farm", server, now, step+1, true, true)
				for slot := 0; slot < herdCount; slot++ {
					p, ok := g.riverLivestockPose(customIdx, slot)
					if !ok {
						t.Fatalf("slot %d disappeared at step %d", slot, step)
					}
					if !cp.LivestockStepClear(cp.Objects[customIdx].Kind, p.Position, p.Position) {
						t.Fatalf("slot %d entered obstacle at step %d: %v", slot, step, p.Position)
					}
					if p.Action == r.LivestockWalk {
						sawWalk = true
					}
					if world.Dist2(p.Position, initial[slot]) > 4.0 {
						movedSlots[slot] = true
					}
				}
			}
			movedTotal := 0
			for _, m := range movedSlots {
				if m {
					movedTotal++
				}
			}
			if !sawWalk || movedTotal == 0 {
				t.Fatalf("%s: animals stayed frozen (sawWalk=%v movedTotal=%d/%d)", tc.name, sawWalk, movedTotal, herdCount)
			}

			// Verify shallow withPresentation borrow in Draw allocates 0 bytes and
			// never triggers ensurePenLayouts.
			var movement mmoMovementUI
			allocs := testing.AllocsPerRun(200, func() {
				movement.withPresentation(g, cp.Player.Add(world.Vec{X: 3}), func() {
					for slot := 0; slot < herdCount; slot++ {
						_, ok := g.riverLivestockPose(customIdx, slot)
						if !ok {
							t.Fatal("missing pose under shallow presentation borrow")
						}
					}
				})
			})
			if allocs != 0 {
				t.Fatalf("expected 0 allocs per Draw presentation pass, got %.2f", allocs)
			}

			after, err := json.Marshal(&cp)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("client livestock mutated serialized state")
			}
		})
	}
}

func TestPoseOnlyCheckpointFastForwardsWithoutReloadOrNeutralDrop(t *testing.T) {
	g, api, _ := makeMMOCommandQA(t)
	g.farmPredictionEnabled = true
	g.movement.enabled = true
	g.hasRevision = true
	g.loaded.Farm.Revision = 7
	g.lastRevision = 7
	owner := g.commandOwner()
	g.observedFloor = map[mmoCommandOwner]int64{owner: 7}
	g.preview.s.PreparePenLayouts()

	c, start, at := farmPredictionTestContext(t)
	c.owner = owner
	c.lease.AccountID = owner.account
	c.lease.FarmID = owner.farm
	c.session = g.sessionEpoch
	c.state = g.preview.s
	c.revision = 7
	g.movement.socket = c.socket

	// Establish active diagonal movement prediction on revision 7.
	anchor := farmPredictionTestFrame(c, start, 100, 0, 0, protocol.DirectionStop, protocol.MovementReady, at)
	farmPredictionTestAdvance(&g.movement.prediction, c, anchor, 1, at, protocol.DirectionStop, true, true)
	farmPredictionTestAdvance(&g.movement.prediction, c, anchor, 2, at.Add(16*time.Millisecond), protocol.DirectionUpRight, true, false)
	if !g.movement.prediction.core.Status().Active || g.movement.prediction.core.Status().NeedsNeutral {
		t.Fatalf("expected active prediction before checkpoint: %+v", g.movement.prediction.core.Status())
	}

	// Simulate a 28s pose-only checkpoint arriving on revision 8.
	dx, dy := protocol.DirectionUpRight.StepDelta(5.25)
	nextPos, moved := r.StepMMOAxisSeparated(start, dx, dy, g.preview.s.FarmSweepClear)
	if !moved {
		nextPos = start
	}
	ckptObs := client.FarmPredictionObservation{
		Pose: client.FarmPose{
			Type: "farm_pose", Generation: c.lease.Generation, Revision: 8,
			ServerTick: 102, AckSeq: 1, X: nextPos.X, Y: nextPos.Y,
			Facing: protocol.DirectionUpRight, Moving: true,
		},
		Self: protocol.MovementSelf{
			Generation: c.lease.Generation, AcceptedSeq: 1, ProcessedSeq: 1,
			ProcessedTick: 102, ActorStep: 102,
			EffectiveDirection:   protocol.DirectionUpRight,
			EffectiveSinceTick:   101,
			Gate:                 protocol.MovementReady,
			PoseOnlyFromRevision: 7,
		},
		Lease:       c.lease,
		Received:    at.Add(50 * time.Millisecond),
		SentThrough: 1,
	}
	// Inject lease onto test socket check via prediction context & test fast-forward seam.
	g.movement.pose = ckptObs.Pose
	g.movement.hasPose = true
	g.movement.predictionConsumed = ckptObs

	// Direct socket without live connection cannot pass CadenceLease(); verify
	// security gate fails closed without live lease, then verify predictor rebind seam.
	if g.tryFastForwardPoseCheckpoint(ckptObs.Pose) {
		t.Fatal("fast-forward must fail closed when socket lacks live lease")
	}
	if len(api.requests) != 0 {
		t.Fatal("unexpected API call")
	}

	nextState := *g.preview.s
	nextState.Player = nextPos
	g.movement.prediction.rebindPoseCheckpoint(g.preview.s, &nextState, 7, 8)
	st := g.movement.prediction.core.Status()
	if st.Scope.Revision != 8 || st.NeedsNeutral || !st.Active {
		t.Fatalf("rebindPoseCheckpoint dropped active prediction or required neutral: %+v", st)
	}
}

func BenchmarkMMOFarmLivestockDrawPass(b *testing.B) {
	server := time.Date(2026, 12, 31, 5, 0, 0, 0, time.UTC)
	local := time.Unix(500, 0)
	s, customIdx, _ := customRenderPenFixture(b, r.Barn)
	for len(s.Objects[customIdx].Herd) < 8 {
		nextID := len(s.Objects[customIdx].Herd) + 100
		s.Objects[customIdx].Herd = append(s.Objects[customIdx].Herd, r.Animal{ID: nextID, LifeStage: 2})
	}
	cur, mig, err := realtime.NewCursor(s.Minutes, server, realtime.Vietnam)
	if err != nil {
		b.Fatal(err)
	}
	s.Minutes, s.Realtime = mig.NewMinute, &cur

	b.Run("before_unprepared_scratch_pen_layout", func(b *testing.B) {
		cold, idx, _ := customRenderPenFixture(b, r.Barn)
		for len(cold.Objects[idx].Herd) < 8 {
			nextID := len(cold.Objects[idx].Herd) + 100
			cold.Objects[idx].Herd = append(cold.Objects[idx].Herd, r.Animal{ID: nextID, LifeStage: 2})
		}
		cold.Minutes, cold.Realtime = mig.NewMinute, &cur
		// Simulate decodeMMOFarm before our fix: ValidateLoaded left penLayout
		// cold (statuses == nil) without calling PreparePenLayouts.
		cold.InvalidatePenLayout()
		g := &riverGame{s: cold}
		var movement mmoMovementUI
		b.ReportAllocs()
		b.ResetTimer()
		for n := 0; n < b.N; n++ {
			movement.withPresentation(g, cold.Player, func() {
				for slot := range g.renderState().Objects[idx].Herd {
					_, _ = g.renderState().LivestockPoseAtCosmeticRealtime(idx, slot, 12.5)
				}
			})
		}
	})

	b.Run("after_warmed_client_livestock", func(b *testing.B) {
		s.PreparePenLayouts()
		g := &riverGame{s: s}
		g.updateMMOCosmetic("owner", "farm", server, local, 1, true, true)
		var movement mmoMovementUI
		b.ReportAllocs()
		b.ResetTimer()
		for n := 0; n < b.N; n++ {
			movement.withPresentation(g, s.Player, func() {
				for slot := range g.renderState().Objects[customIdx].Herd {
					_, _ = g.riverLivestockPose(customIdx, slot)
				}
			})
		}
	})
}
