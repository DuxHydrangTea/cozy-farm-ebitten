package river

import (
	"bytes"
	"encoding/json"
	"testing"

	"cozyfarm.local/golang/internal/world"
)

func TestFEEL01CosmeticLivestockCrossesMinutesWithoutWorldMutation(t *testing.T) {
	s, custom, _ := customPastureFixture(t)
	pens := []int{s.Index(At(65, 80)), s.Index(At(65, 105)), custom}
	for j, i := range pens {
		n := 4
		if j == 2 {
			n = 12
		}
		fillLivestock(s, i, n)
	}
	s.Minutes, s.Phase, s.Remaining = 720, 0, 300
	s.PreparePenLayouts()
	before, _ := json.Marshal(s)
	for _, i := range pens {
		var prev [12]LivestockPose
		var moved [3]int
		for n := 0; n < 180*30; n++ {
			second := float64(n) / 30
			var positions [12]world.Vec
			for j := range s.Objects[i].Herd {
				p, ok := s.LivestockPoseAtCosmeticRealtime(i, j, second)
				if !ok || !s.livestockSweep(s.Objects[i].Kind, p.Position, p.Position) {
					t.Fatal("unsafe cosmetic pose", i, j, second, p)
				}
				if second < 60 {
					q, ok := s.LivestockPoseAtRealtime(i, j, second)
					if !ok || p != q {
						t.Fatal("first minute deviated from offline", i, j, second, p, q)
					}
				}
				if n > 0 {
					d := world.Dist2(prev[j].Position, p.Position)
					if d > 1.1*1.1 {
						t.Fatal("position jumped", i, j, second, d)
					}
					if d > 0 {
						moved[n/(60*30)]++
					}
				}
				for _, q := range positions[:j] {
					if world.Dist2(p.Position, q) < 1 {
						t.Fatal("overlapping herd", i, j, second, p)
					}
				}
				positions[j], prev[j] = p.Position, p
			}
		}
		for n, count := range moved {
			if count == 0 {
				t.Fatal("froze after minute", i, n)
			}
		}
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("presentation modified durable state")
	}
	for _, mode := range []struct{ minute, phase int }{{3 * 60, 0}, {12 * 60, 3}, {19 * 60, 0}} {
		s.Minutes, s.Phase = mode.minute, mode.phase
		for _, i := range pens {
			for j := range s.Objects[i].Herd {
				p, ok := s.LivestockPoseAtCosmeticRealtime(i, j, 0)
				q, visible := s.LivestockPoseAtCosmeticRealtime(i, j, 180)
				if !ok || !visible || p.Position != q.Position || p.Action != LivestockIdle || q.Action != LivestockIdle {
					t.Fatal("night/heavy rain must rest", mode, i, j, p, q)
				}
			}
		}
	}
}

func TestFEEL01CosmeticTownTimeDoesNotChangeReachClock(t *testing.T) {
	// Exact same first minute, then only the deliberately named cosmetic
	// adapter crosses the minute. Interactive TownPoseTime stays clamped.
	for _, second := range []float64{0, 1.25, 59.99} {
		if RealtimeTownCosmeticPoseTime(second) != RealtimeTownPoseTime(second) {
			t.Fatal("first minute mismatch", second)
		}
	}
	if RealtimeTownPoseTime(91).subtick != 3599 || RealtimeTownCosmeticPoseTime(91).subtick != 5460 {
		t.Fatal("cosmetic/reach time crossed boundary incorrectly")
	}
}
