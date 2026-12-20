package desktop

import (
	"math"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/plaza"
	"cozyfarm.local/golang/internal/world"
)

func TestM9RealFarmToPlazaStrollRestoresFieldPin(t *testing.T) {
	g := testDesktop()
	original := g.state
	key := func(i input) {
		t.Helper()
		i.slot = -1
		if err := g.step(i); err != nil {
			t.Fatal(err)
		}
	}
	key(input{openMap: true})
	key(input{})
	key(input{ok: true})
	key(input{townUI: plazaKeys{stroll: true}})
	key(input{back: true})
	key(input{})
	key(input{navLine: true})
	key(input{})
	walk := func(maxFrames int, stopWhen func() bool) {
		t.Helper()
		for n := 0; n < maxFrames && !stopWhen(); n++ {
			pts := g.navView.guide.Path.Points
			if len(pts) == 0 {
				key(input{})
				continue
			}
			to := pts[0]
			for _, p := range pts {
				to = p
				if world.Dist2(p, g.state.Player) > 14 {
					break
				}
			}
			v := to.Sub(g.state.Player)
			d := math.Hypot(v.X, v.Y)
			if d > 1 {
				key(input{dx: v.X / d, dy: v.Y / d})
			} else {
				key(input{})
			}
		}
		if !stopWhen() {
			t.Fatal("walk did not reach intended stop", g.state.Player, g.navView.guide.Pin, g.plaza.stroll.Stop)
		}
	}
	walk(800, func() bool { return g.nearTarget().Kind == "gate" })
	key(input{interact: true})
	if g.state.Area != farm.Town || g.plaza.stroll.Stop != plaza.Fountain {
		t.Fatal("manual gate should start Fountain leg")
	}
	walk(650, func() bool { return g.plaza.stroll.Stop == plaza.Neighbor || g.plaza.stroll.Stop == plaza.Off })
	walk(600, func() bool { return g.plaza.stroll.Stop == plaza.Off })
	if g.navView.guide.Pin.Place != nav.Field || g.state.Inv != original.Inv || g.state.Coins != original.Coins || g.state.Day != original.Day || g.menu != playing {
		t.Fatal("tour should restore Field without purchase/talk/warp")
	}
}
