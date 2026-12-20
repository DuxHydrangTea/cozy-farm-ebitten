package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/planner"
	"testing"
)

func TestPickupSmokeArmsOnlyOnFinalViewport(t *testing.T) {
	g := &Game{w: 960, h: 600, state: farm.New(), opt: Options{Smoke: true, SmokeScene: "pickup"}}
	for _, sz := range [][2]int{{840, 600}, {1280, 720}, {1680, 1200}} {
		g.Layout(sz[0], sz[1])
		if g.planning.review.Quote().Status == planner.PickupReady {
			t.Fatal("real resize guard lost")
		}
		if e := g.prepareSmokeFrame(); e != nil {
			t.Fatal(e)
		}
		// Like native Draw: a staged smoke scene is reviewed at its first real paint.
		beforePaint := g.state
		g.planPaint()
		if g.state != beforePaint {
			t.Fatal("painting an offer must not move stock or mutate farm")
		}
		if g.planning.review.Quote().Status != planner.PickupReady || g.planning.review.Quote().Total != 5 {
			t.Fatal("missing visible review after layout", g.planning.review.Quote())
		}
		old := g.state
		if e := g.prepareSmokeFrame(); e != nil || g.state != old {
			t.Fatal("stable layout restaged/committed fixture")
		}
	}
}
