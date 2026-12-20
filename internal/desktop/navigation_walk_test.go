package desktop

import (
	"math"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/world"
)

// Logical movement snapshots drive the ordinary desktop state machine. No
// player positions, map areas, inventory, menu, or pins are assigned by the test.
func TestM7WalkFarmTownCounterAndReturn(t *testing.T) {
	g := testDesktop()
	start := g.state
	key := func(i input) {
		t.Helper()
		i.slot = -1
		if err := g.step(i); err != nil {
			t.Fatal(err)
		}
	}
	pin := func(place nav.Place) {
		t.Helper()
		key(input{openMap: true})
		key(input{})
		for j := 0; g.navView.focus != place && j < 18; j++ {
			key(input{bagRight: true})
		}
		key(input{ok: true})
		if g.navView.guide.Pin.Place != place {
			t.Fatal("could not place pin", place)
		}
		key(input{back: true})
		key(input{})
	}
	walk := func(target string) {
		t.Helper()
		r := g.navView.guide.Path
		if !r.Found {
			t.Fatal("missing line for", g.navView.guide.Pin.Place)
		}
		// Follow the displayed, collision-checked waypoints using normal movement.
		frames := 0
		for _, p := range r.Points {
			for world.Dist2(g.state.Player, p) > 16 {
				d := p.Sub(g.state.Player)
				n := math.Hypot(d.X, d.Y)
				key(input{dx: d.X / n, dy: d.Y / n})
				frames++
				if frames > 1600 {
					t.Fatal("could not follow route", target, p, g.state.Player)
				}
			}
		}
		if g.nearTarget().Kind != target {
			t.Fatal("reached different interaction", target, g.nearTarget(), g.state.Player)
		}
	}
	pin(nav.Seeds)
	key(input{navLine: true})
	key(input{})
	walk("gate")
	if g.state.Area != farm.Farm {
		t.Fatal("walking triggered gate automatically")
	}
	key(input{interact: true})
	if g.state.Area != farm.Town {
		t.Fatal("manual gate use did not enter town")
	}
	walk("stall")
	if g.nearTarget().Index != 0 {
		t.Fatal("wrong counter")
	}
	key(input{interact: true})
	if g.menu != merchant {
		t.Fatal("manual stall action did not open shop")
	}
	key(input{})
	key(input{back: true})
	key(input{})
	if g.menu != playing {
		t.Fatal("did not exit shop")
	}
	pin(nav.Bed)
	walk("gate")
	key(input{interact: true})
	if g.state.Area != farm.Farm {
		t.Fatal("did not return via gate")
	}
	walk("bed")
	if g.state.Inv != start.Inv || g.state.Coins != start.Coins || g.state.Day != start.Day || g.state.Plots != start.Plots || g.state.Clock <= start.Clock {
		t.Fatal("unexpected purchase, harvest, sleep or time freeze")
	}
}
