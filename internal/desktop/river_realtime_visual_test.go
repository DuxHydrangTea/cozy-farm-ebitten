package desktop

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestRealtimeFarmVisualClockAdapters(t *testing.T) {
	g := farmCheckGame()
	g.s.Minutes, g.s.Phase, g.s.Remaining = 720, 0, 300
	g.frame = 137
	g.s.PreparePenLayouts()
	before, _ := json.Marshal(g.s)
	for i, o := range g.s.Objects {
		if !o.Kind.Pen() {
			continue
		}
		for j := range o.Herd {
			for _, second := range []float64{0, .25, 7.25, 59.99, 60} {
				want, ok := g.s.LivestockPoseAtRealtime(i, j, second)
				got, visible := g.riverLivestockPoseWithClock(i, j, true, second)
				if got != want || visible != ok {
					t.Fatal("visitor supplied wrong livestock snapshot", second, got, want)
				}
			}
			old, ok := g.s.LivestockPoseAt(i, j, float64(g.frame%120)/120)
			legacy, ok2 := g.riverLivestockPoseWithClock(i, j, false, 59)
			if old != legacy || ok != ok2 {
				t.Fatal("legacy fixture slowed")
			}
		}
	}
	g.s.Minutes = 420
	g.route = g.s.VisitorRoute()
	p, ok := g.riverVisitorAnimationWithClock(true, .01)
	if !ok || p != g.s.VisitorAnimationRealtime(g.route, .01) {
		t.Fatal("Mira interaction/draw adapter", p)
	}
	g.ui = &Game{reduced: true}
	reduced, ok := g.riverVisitorAnimationWithClock(true, .01)
	if !ok || p.Position != reduced.Position || p.Facing != reduced.Facing || p.Walking != reduced.Walking {
		t.Fatal("Reduced Motion moved Mira", p, reduced)
	}
	if reduced.Walking && reduced.Column != 2 || !reduced.Walking && reduced.Column != 0 {
		t.Fatal("Reduced Motion pose", reduced)
	}
	g.s.Minutes = 720
	after, _ := json.Marshal(g.s)
	if !bytes.Equal(before, after) {
		t.Fatal("visual adapters changed durable state")
	}
}
