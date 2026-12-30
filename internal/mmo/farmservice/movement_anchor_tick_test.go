package farmservice

import (
	"fmt"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

// Deterministic interleaving: the ticker has published N but not yet
// scanned the registry. An open/replacement now anchors at N under its
// farm lock. That new generation must not process N: otherwise its very
// first frame may claim more actor steps than elapsed server ticks.
func TestFarmMovementOpeningAnchorExcludesPublishedTick(t *testing.T) {
	for _, replace := range []bool{false, true} {
		for _, even := range []bool{false, true} {
			t.Run(fmt.Sprintf("replace=%v/even=%v", replace, even), func(t *testing.T) {
				s, repo, _ := testService(t)
				other, _ := openTest(t, s, stranger, strangerFarm, "other")
				if err := s.MoveInput(other, 1, protocol.DirectionRight); err != nil {
					t.Fatal(err)
				}
				var stale MovementLease
				if replace {
					stale, _ = openTest(t, s, owner, farmID, "old")
				}
				if even {
					s.TickMovement()
				}
				priorOther := getPose(t, s, other)
				s.movement.tickMu.Lock()
				tick, ok := nextCounter(&s.movement.tick)
				if !ok {
					t.Fatal("counter")
				}
				lease, anchor := openTest(t, s, owner, farmID, "new")
				if anchor.ServerTick != tick || anchor.Prediction.ActorStep != 0 || anchor.AckSeq != 0 {
					t.Fatal("opening anchor", anchor)
				}
				if replace && (lease == stale || s.MoveInput(stale, 1, protocol.DirectionLeft) == nil) {
					t.Fatal("replacement did not revoke old lease")
				}
				if err := s.MoveInput(lease, 1, protocol.DirectionRight); err != nil {
					t.Fatal(err)
				}
				events := s.tickMovementActors(tick)
				s.movement.tickMu.Unlock()
				// No duplicate-tick event, hidden displacement or counted
				// actor step for the newly opened lease; old actors proceed.
				for _, ev := range events {
					if ev.FarmID == farmID {
						t.Fatal("opening tick published", ev)
					}
				}
				post := getPose(t, s, lease)
				if post.Prediction.ActorStep != 0 || post.X != anchor.X || post.Y != anchor.Y || post.Moving {
					t.Fatal("opening tick wrongly simulated", anchor, post)
				}
				movedOther := getPose(t, s, other)
				if movedOther.Prediction.ActorStep != priorOther.Prediction.ActorStep+1 || movedOther.X != priorOther.X+MovementStepPixels {
					t.Fatal("other farm lost scheduler tick", priorOther, movedOther)
				}
				var emitted FarmPose
				for range 2 {
					for _, ev := range s.TickMovement() {
						if ev.FarmID == farmID {
							emitted = ev.Pose
							break
						}
					}
					if emitted.Generation != 0 {
						break
					}
				}
				if emitted.Generation != anchor.Generation || emitted.ServerTick <= anchor.ServerTick ||
					!emitted.Prediction.Valid(emitted.ServerTick, emitted.Moving) || !emitted.Prediction.Follows(anchor.Prediction) ||
					emitted.Prediction.ActorStep != emitted.ServerTick-anchor.ServerTick || emitted.Prediction.ProcessedSeq != 1 ||
					emitted.X != anchor.X+float64(emitted.Prediction.ActorStep)*MovementStepPixels {
					t.Fatal("first frame violates fixed-tick client evidence", anchor, emitted)
				}
				if repo.commits != 0 {
					t.Fatal("movement scan touched durable storage")
				}
				t.Logf("anchor=%d -> first tick=%d, step=%d, displacement=%.2f, other farm advanced", anchor.ServerTick, emitted.ServerTick, emitted.Prediction.ActorStep, emitted.X-anchor.X)
			})
		}
	}
}
