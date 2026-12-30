//go:build !js

package desktop

import (
	"bytes"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"testing"
)

func TestMMOLivestockVisualReuseScopeAndGeometry(t *testing.T) {
	s, index, gap := customRenderPenFixture(t, r.Barn)
	herd := append([]r.Animal(nil), s.Objects[index].Herd...)
	s.Objects[index].Herd = s.Objects[index].Herd[:1]
	g := &riverGame{s: s}
	g.prepareMMOPenVisualLayout()
	layout := g.mmoLivestockVisualLayout()
	if layout == nil {
		t.Fatal("cold layout not prepared")
	}
	oldRef, _ := s.PenRefAt(index)
	raw, _ := json.Marshal(s)
	next := new(r.State)
	if err := json.Unmarshal(raw, next); err != nil {
		t.Fatal(err)
	}
	if err := next.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	// Same geometry but a different herd ID/clock/economy.
	next.Objects[index].Herd = append([]r.Animal(nil), herd...) // new slots in the same geometry
	next.Objects[index].Herd[0].ID = next.NextAnimal + 1
	next.NextAnimal++
	next.Minutes += 30
	next.Coins += 40
	before, _ := json.Marshal(next)
	g.rebindPenSceneSnapshot(next, true)
	g.s = next
	g.prepareMMOPenVisualLayout()
	if g.mmoLivestockVisualLayout() != layout {
		t.Fatal("rebuilt exact same geometry")
	}
	if _, ok := next.ResolvePenRef(oldRef); ok {
		t.Fatal("old pen transaction reference accepted")
	}
	// Exercise a fresh borrowed State repeatedly before canonical domain
	// layout is warmed: the captured pure visual geometry must not rebuild BFS.
	move := mmoMovementUI{}
	allocs := testing.AllocsPerRun(10, func() {
		move.withPresentation(g, next.Player, func() {
			if g.mmoLivestockVisualLayout() != layout {
				panic("borrow lost visual projection")
			}
			for j := range g.s.Objects[index].Herd {
				_, _ = layout.Pose(g.s, index, j, 0.35, 60, true)
			}
		})
	})
	if allocs > 5 {
		t.Fatalf("identical layout borrow %f allocations", allocs)
	}
	for _, minute := range []int{360, 720, 1139, 1200} {
		next.Minutes = minute
		for j := range next.Objects[index].Herd {
			for _, clock := range []struct {
				frac, seconds float64
				cosmetic      bool
			}{{.35, 2, false}, {.35, 60, false}, {1.3, 60, true}} {
				a, ok := layout.Pose(next, index, j, clock.frac, clock.seconds, clock.cosmetic)
				var b r.LivestockPose
				var visible bool
				if clock.cosmetic {
					b, visible = next.LivestockPoseAtCosmeticRealtime(index, j, 60*clock.frac)
				} else if clock.seconds == 60 {
					b, visible = next.LivestockPoseAtRealtime(index, j, 60*clock.frac)
				} else {
					b, visible = next.LivestockPoseAt(index, j, clock.frac)
				}
				if a != b || ok != visible {
					t.Fatalf("minute %d slot %d clock %+v -> %v/%v vs %v/%v", minute, j, clock, a, ok, b, visible)
				}
			}
		}
	}
	next.Minutes = s.Minutes + 30
	after, _ := json.Marshal(next)
	if !bytes.Equal(before, after) {
		t.Fatal("visual queries changed durable state")
	}
	// Hidden/foreign snapshot must never retain the projection.
	g.rebindPenSceneSnapshot(next, false)
	if g.mmoLivestockVisualLayout() != nil {
		t.Fatal("foreign projection retained")
	}
	g.prepareMMOPenVisualLayout()
	replacement := g.mmoLivestockVisualLayout()
	if replacement == nil || replacement == layout {
		t.Fatal("foreign did not create own projection")
	}
	// Real topology change invalidates, rebuild once and compare cold coverage.
	if !next.Remove(next.Index(gap)) {
		t.Fatal("remove fence")
	}
	if g.mmoLivestockVisualLayout() != nil {
		t.Fatal("stale geometry after mutation")
	}
	g.prepareMMOPenVisualLayout()
	changed := g.mmoLivestockVisualLayout()
	if changed == nil || changed == replacement {
		t.Fatal("changed geometry reused")
	}
	for j := range next.Objects[index].Herd {
		a, ok := changed.Pose(next, index, j, .35, 60, true)
		b, visible := next.LivestockPoseAtCosmeticRealtime(index, j, 21)
		if a != b || ok != visible {
			t.Fatal("opened fence parity")
		}
	}
	g.treeRenderExport = true
	if g.mmoLivestockVisualLayout() != nil {
		t.Fatal("export is not independent")
	}
}
