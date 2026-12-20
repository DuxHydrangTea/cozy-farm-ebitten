package desktop

import (
	"cozyfarm.local/golang/internal/errands"
	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/world"
	"math"
	"testing"
)

func TestM8WalkingThroughCounterDoesNotAutoCompleteErrand(t *testing.T) {
	g := testDesktop()
	before := g.state
	key := func(i input) {
		t.Helper()
		i.slot = -1
		if err := g.step(i); err != nil {
			t.Fatal(err)
		}
	}
	enter := func() {
		t.Helper()
		key(input{openMap: true})
		key(input{})
		key(input{errand: errandKeys{open: true}})
		key(input{})
		if !g.navView.errand.active {
			t.Fatal("not in notebook")
		}
	}
	exit := func() { t.Helper(); key(input{back: true}); key(input{}); key(input{back: true}); key(input{}) }
	walk := func(kind string) {
		t.Helper()
		r := g.navView.guide.Path
		if !r.Found {
			t.Fatal("no walking line")
		}
		frames := 0
		for _, p := range r.Points {
			for world.Dist2(g.state.Player, p) > 16 {
				d := p.Sub(g.state.Player)
				l := math.Hypot(d.X, d.Y)
				key(input{dx: d.X / l, dy: d.Y / l})
				frames++
				if frames > 1600 {
					t.Fatal("stuck on leg")
				}
			}
		}
		if g.nearTarget().Kind != kind {
			t.Fatal("cannot use", kind, g.state.Player, g.nearTarget())
		}
	}
	enter()
	key(input{ok: true})
	key(input{down: true})
	key(input{down: true})
	key(input{down: true})
	key(input{ok: true})
	key(input{errand: errandKeys{pin: true}})
	if g.navView.guide.Pin.Place != nav.Seeds {
		t.Fatal("should pin first outstanding stop, not current row")
	}
	exit()
	key(input{navLine: true})
	key(input{})
	walk("gate")
	key(input{interact: true})
	walk("stall")
	if g.nearTarget().Index != 0 || g.navView.errand.plan.Done[errands.Seeds] {
		t.Fatal("arriving must not complete errand")
	}
	key(input{interact: true})
	key(input{})
	key(input{back: true})
	key(input{})
	enter()
	d := &g.navView.errand.plan
	if d.Done[errands.Seeds] || d.Next() != errands.Seeds || d.Count != 2 {
		t.Fatal("browsing an actual merchant must not clear itinerary or auto-mark")
	}
	key(input{errand: errandKeys{next: true}})
	if d.Focus != errands.Seeds {
		t.Fatal("cycle outstanding stops")
	}
	key(input{errand: errandKeys{done: true}})
	key(input{errand: errandKeys{pin: true}})
	if g.navView.guide.Pin.Place != nav.Market || d.Next() != errands.Market || g.state.Area != farm.Town || g.state.Inv != before.Inv || g.state.Coins != before.Coins {
		t.Fatal("next pin, done or inventory changed incorrectly")
	}
	exit()
	walk("stall")
	if g.nearTarget().Index != 3 || d.Done[errands.Market] {
		t.Fatal("wrong final counter or implicit completion")
	}
}
