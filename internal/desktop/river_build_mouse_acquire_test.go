package desktop

import (
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func riverBuildBuyMouseFrame(g *riverGame, in riverInput, button int, press, down, release bool) error {
	var x, y int
	for _, c := range g.controlsHUD() {
		if c.id == button {
			x, y = c.b.x+c.b.w/2, c.b.y+c.b.h/2
		}
	}
	g.routeMouse(&in, x, y, press, down, release)
	return g.stepRiver(in, x, y, false)
}

func TestRiverHeldBuildAcquireCannotChangeCatalogItem(t *testing.T) {
	for _, c := range []struct {
		name   string
		button int
	}{{"buy", rhBuy}, {"craft", rhCraft}} {
		button := c.button
		for _, name := range []string{"prior_frame", "release_frame", "away_and_back"} {
			t.Run(c.name+"_"+name, func(t *testing.T) {
				g := farmCheckGame()
				g.build, g.kind = true, r.Fence
				p := g.s
				stock, wood, coins := p.Stock, p.Wood, p.Coins
				step := func(in riverInput, press, down, release bool) {
					t.Helper()
					if err := riverBuildBuyMouseFrame(g, in, button, press, down, release); err != nil {
						t.Fatal(err)
					}
				}
				step(riverInput{}, true, true, false)
				if g.pressedHUD != button {
					t.Fatal("expected actual dock press")
				}
				target := r.Gate
				if name == "release_frame" {
					step(riverInput{cycle: 1}, false, false, true)
				} else {
					step(riverInput{cycle: 1}, false, true, false)
					if name == "away_and_back" {
						step(riverInput{cycle: -1}, false, true, false)
						target = r.Fence
					}
					step(riverInput{}, false, false, true)
				}
				if g.kind != target || p.Stock != stock || p.Wood != wood || p.Coins != coins {
					t.Fatalf("stale dock click spent on a changed item: kind %v, coins %d→%d, wood %d→%d", g.kind, coins, p.Coins, wood, p.Wood)
				}
				step(riverInput{}, true, true, false)
				step(riverInput{}, false, false, true)
				if p.Stock[target] != stock[target]+1 {
					t.Fatal("fresh explicit mouse acquisition did not run exactly once")
				}
				rule := r.Catalog[target]
				if (button == rhBuy && (p.Coins != coins-rule.Cost || p.Wood != wood)) ||
					(button == rhCraft && (p.Wood != wood-(rule.Cost+1)/2 || p.Coins != coins)) {
					t.Fatal("fresh click changed prices", p.Coins, p.Wood, rule)
				}
			})
		}
	}
}

func TestRiverHeldBuildAcquireDoesNotDoubleIndependentKeyBuy(t *testing.T) {
	g := farmCheckGame()
	g.build, g.kind = true, r.Fence
	step := func(in riverInput, press, down, release bool) {
		t.Helper()
		if err := riverBuildBuyMouseFrame(g, in, rhBuy, press, down, release); err != nil {
			t.Fatal(err)
		}
	}
	want := g.s.Stock[r.Fence] + 1
	step(riverInput{}, true, true, false)
	step(riverInput{buy: true}, false, true, false)
	step(riverInput{}, false, false, true)
	if g.s.Stock[r.Fence] != want || g.s.Coins != 100-r.Catalog[r.Fence].Cost {
		t.Fatal("explicit independent buy armed a second purchase")
	}
	// Unrelated mouse hover while pressed should not defeat normal clicks.
	step(riverInput{}, true, true, false)
	step(riverInput{}, false, true, false)
	step(riverInput{}, false, false, true)
	if g.s.Stock[r.Fence] != want+1 || g.s.Coins != 100-2*r.Catalog[r.Fence].Cost {
		t.Fatal("normal mouse press/release stopped working")
	}
}
