package desktop

import (
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverSleepRequiresAnExplicitHouseTarget(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		standing, facing, aim r.Cell
		mouse, sleep          bool
	}{
		{"keyboard away", r.At(1, 0), r.At(1, 0), r.At(0, 0), false, false},
		{"mouse at open ground", r.At(1, 0), r.At(1, 0), r.At(1, 2), true, false},
		{"mouse outside tool range", r.At(1, 0), r.At(1, 0), r.At(1, 10), true, false},
		{"front approach", r.At(1, 0), r.At(-1, 0), r.At(0, 0), false, true},
		{"left approach", r.At(0, -1), r.At(0, 1), r.At(0, 0), false, true},
		{"right approach", r.At(0, 1), r.At(0, -1), r.At(0, 0), false, true},
		{"mouse on doorstep", r.At(1, 0), r.At(1, 0), r.At(0, 0), true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := farmCheckGame()
			g.s.Advance(7 * 60)
			door := g.s.Objects[0].Door()
			g.s.Player = door.Add(tc.standing.Row, tc.standing.Col).Center()
			g.dir, g.pointer = tc.facing, tc.mouse
			if !g.s.Fits(g.s.Player) {
				t.Fatal("fixture blocked", g.s.Player)
			}
			at := door.Add(tc.aim.Row, tc.aim.Col).Center()
			cam := g.cameraPixels()
			before := g.s.Minutes
			if err := g.stepRiver(riverInput{act: true}, 2*int(at.X)-cam.x, 2*int(at.Y)-cam.y, false); err != nil {
				t.Fatal(err)
			}
			if tc.sleep {
				if g.s.Minutes != r.Day+360 || g.s.Player != door.Center() {
					t.Fatal("intentional sleep failed", g.msg, g.aim)
				}
			} else if g.s.Minutes != before || g.msg != "Hướng vào cửa nhà rồi bấm E để ngủ đến 06:00." {
				t.Fatal("mis-aimed interaction advanced the day", g.msg, g.aim, g.s.Minutes)
			}
		})
	}
}

func TestRiverSleepGuardPreservesPorchCoopAndWater(t *testing.T) {
	t.Run("porch", func(t *testing.T) {
		g := farmCheckGame()
		bin := farmBinCell(g.s.Objects[0])
		g.s.Player = bin.Add(1, 0).Center()
		g.dir = r.At(-1, 0)
		before := g.s.Minutes
		if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil {
			t.Fatal(err)
		}
		if !g.farmPanel.open || g.farmPanel.mode != farmShipping || g.s.Minutes != before {
			t.Fatal("porch triggered wrong action", g.msg, g.aim)
		}
	})
	t.Run("coop", func(t *testing.T) {
		g := farmCheckGame()
		for i, o := range g.s.Objects {
			if o.Kind != r.Coop {
				continue
			}
			g.s.Player = o.Door().Center()
			g.dir = r.At(-1, 0)
			before := g.s.Minutes
			if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil {
				t.Fatal(err)
			}
			if !g.farmPanel.open || g.farmPanel.mode != farmPen || g.farmPanel.object != i || g.s.Minutes != before {
				t.Fatal("coop interaction changed", g.msg)
			}
			return
		}
		t.Fatal("no coop")
	})
	t.Run("water on bridge", func(t *testing.T) {
		g := farmCheckGame()
		g.s.Player = r.At(56, 170).Center()
		g.pointer = true
		g.s.Can = 1
		at := r.At(54, 170).Center()
		cam := g.cameraPixels()
		before := g.s.Minutes
		if err := g.stepRiver(riverInput{act: true}, 2*int(at.X)-cam.x, 2*int(at.Y)-cam.y, false); err != nil {
			t.Fatal(err)
		}
		if g.s.Can != g.s.Capacity() || g.s.Minutes != before || g.farmPanel.open {
			t.Fatal("water did not refill", g.msg, g.aim)
		}
	})
}

func stepRiverHUDInteraction(t *testing.T, g *riverGame, in riverInput, press, down, release bool) {
	t.Helper()
	const x, y = 860, 634
	over, _ := g.routeMouse(&in, x, y, press, down, release)
	g.routeRiverAim(in, x, y, over, press, down, false)
	if err := g.stepRiver(in, x, y, false); err != nil {
		t.Fatal(err)
	}
}

func prepareRiverHUDNoon(t *testing.T) (*riverGame, r.Cell) {
	t.Helper()
	g := farmCheckGame()
	g.s.Advance(6 * 60)
	door := g.s.Objects[0].Door()
	g.s.Player, g.dir = door.Add(1, 0).Center(), r.At(1, 0)
	g.s.Economy.Bag[r.EggItem] = 1
	if !g.s.Ship(r.EggItem, 1) {
		t.Fatal("fixture could not queue an egg")
	}
	return g, door
}

func TestRiverHUDHeldInteractionCannotBecomeSleepAfterAimChanges(t *testing.T) {
	for _, branch := range []string{"turn on release", "turn during hold", "turn on press", "away and back", "replaced farm", "help interrupted"} {
		t.Run(branch, func(t *testing.T) {
			g, door := prepareRiverHUDNoon(t)
			if branch == "away and back" || branch == "replaced farm" || branch == "help interrupted" {
				g.dir = r.At(-1, 0)
			}
			start := riverInput{}
			if branch == "turn on press" {
				start.dy = -1
			}
			stepRiverHUDInteraction(t, g, start, true, true, false)
			end := riverInput{}
			switch branch {
			case "turn on release":
				end.dy = -1
			case "turn during hold":
				stepRiverHUDInteraction(t, g, riverInput{dy: -1}, false, true, false)
			case "away and back":
				stepRiverHUDInteraction(t, g, riverInput{dy: 1}, false, true, false)
				stepRiverHUDInteraction(t, g, riverInput{dy: -1}, false, true, false)
			case "replaced farm":
				clone := *g.s
				g.s = &clone
			case "help interrupted":
				g.riverHelpFrame(true, false)
				g.riverHelpFrame(true, false)
			}
			before, coins := g.s.Minutes, g.s.Coins
			stepRiverHUDInteraction(t, g, end, false, false, true)
			if g.aim != door || g.s.Minutes != before || g.s.Coins != coins || g.s.ShipQty(r.EggItem) != 1 ||
				g.s.Economy.LatestReceipt != nil || g.s.Economy.LastPayment != 0 {
				t.Fatal("stale mouse interaction advanced the day or paid shipping", g.aim, g.msg, g.s.Minutes)
			}
			if branch != "help interrupted" && g.msg != riverSleepRetry {
				t.Fatal("missing click-again hint", g.msg)
			}
			stepRiverHUDInteraction(t, g, riverInput{}, true, true, false)
			stepRiverHUDInteraction(t, g, riverInput{}, false, false, true)
			if g.s.Minutes != r.Day+360 || g.s.Coins != coins+r.EggItem.Price() || g.s.ShipQty(r.EggItem) != 0 ||
				g.s.Economy.LatestReceipt == nil || g.s.Economy.LastPayment != r.EggItem.Price() {
				t.Fatal("fresh intended click did not sleep and settle exact payout")
			}
		})
	}
}

func TestRiverHUDStableSleepBothDoorSidesAndIndependentKey(t *testing.T) {
	for _, side := range []r.Cell{r.At(0, -1), r.At(0, 1), r.At(1, 0)} {
		g, door := prepareRiverHUDNoon(t)
		g.s.Player, g.dir = door.Add(side.Row, side.Col).Center(), r.At(-side.Row, -side.Col)
		if !g.s.Fits(g.s.Player) {
			t.Fatal("fixture blocked", side)
		}
		stepRiverHUDInteraction(t, g, riverInput{}, true, true, false)
		stepRiverHUDInteraction(t, g, riverInput{}, false, false, true)
		if g.s.Minutes != r.Day+360 || g.s.Player != door.Center() {
			t.Fatal("stable HUD interaction refused a valid door approach", side)
		}
	}
	t.Run("same-frame explicit E or X", func(t *testing.T) {
		g, _ := prepareRiverHUDNoon(t)
		stepRiverHUDInteraction(t, g, riverInput{}, true, true, false)
		stepRiverHUDInteraction(t, g, riverInput{dy: -1, act: true}, false, false, true)
		if g.s.Minutes != r.Day+360 || g.s.Coins != 100+r.EggItem.Price() {
			t.Fatal("independent E/X was swallowed by stale mouse", g.msg)
		}
	})
	t.Run("key completes then previous mouse cannot sleep twice", func(t *testing.T) {
		g, door := prepareRiverHUDNoon(t)
		g.s.Player, g.dir = door.Center(), r.At(-1, 0)
		stepRiverHUDInteraction(t, g, riverInput{}, true, true, false)
		stepRiverHUDInteraction(t, g, riverInput{act: true}, false, true, false)
		if g.s.Minutes != r.Day+360 {
			t.Fatal("explicit interaction should immediately sleep")
		}
		stepRiverHUDInteraction(t, g, riverInput{}, false, false, true)
		if g.s.Minutes != r.Day+360 || g.s.Coins != 100+r.EggItem.Price() {
			t.Fatal("held mouse slept again after the earlier separate key action")
		}
	})
}

func TestRiverHUDMouseSleepGuardLeavesOtherInteractions(t *testing.T) {
	for _, name := range []string{"porch bin", "well", "coop", "visitor"} {
		t.Run(name, func(t *testing.T) {
			g, _ := prepareRiverHUDNoon(t)
			g.s.Can = 1
			var q r.Cell
			if name == "porch bin" {
				q = farmBinCell(g.s.Objects[0])
			}
			if name == "well" {
				q = g.s.Objects[2].Door()
			}
			if name == "coop" {
				for _, o := range g.s.Objects {
					if o.Kind == r.Coop {
						q = o.Door()
						break
					}
				}
			}
			if name == "visitor" {
				q = r.At(56, 92)
				g.route = []r.Cell{q}
			}
			g.s.Player, g.dir = q.Add(1, 0).Center(), r.At(1, 0)
			if !g.s.Fits(g.s.Player) {
				t.Fatal("fixture approach blocked", q)
			}
			before := g.s.Minutes
			stepRiverHUDInteraction(t, g, riverInput{}, true, true, false) // Held from facing away.
			stepRiverHUDInteraction(t, g, riverInput{dy: -1}, false, false, true)
			if g.s.Minutes != before || g.s.ShipQty(r.EggItem) != 1 {
				t.Fatal("unrelated action skipped the day")
			}
			switch name {
			case "porch bin":
				if !g.farmPanel.open || g.farmPanel.mode != farmShipping {
					t.Fatal("bin was blocked by Sleep guard")
				}
			case "well":
				if g.s.Can != g.s.Capacity() || g.farmPanel.open {
					t.Fatal("refill was blocked by Sleep guard")
				}
			case "coop":
				if !g.farmPanel.open || g.farmPanel.mode != farmPen {
					t.Fatal("coop was blocked by Sleep guard")
				}
			case "visitor":
				if !strings.HasPrefix(g.msg, "Khách: ") || g.s.Can != 1 {
					t.Fatal("visitor was blocked by Sleep guard", g.msg)
				}
			}
		})
	}
}

func TestRiverHUDMouseSleepStaysBoundToOneHouseTile(t *testing.T) {
	g, door := prepareRiverHUDNoon(t)
	g.s.Player, g.dir = door.Center(), r.At(-1, 0)
	stepRiverHUDInteraction(t, g, riverInput{}, true, true, false)
	if g.mouseSleep.source == nil || g.mouseSleep.aim != door.Add(-1, 0) {
		t.Fatal("initial literal house cell was not witnessed")
	}
	g.s.Player = door.Add(0, -1).Center()
	stepRiverHUDInteraction(t, g, riverInput{}, false, false, true)
	if g.aim != door.Add(-1, -1) || !g.s.Objects[0].Covers(g.aim) || g.s.Minutes != 720 ||
		g.s.ShipQty(r.EggItem) != 1 || g.msg != riverSleepRetry {
		t.Fatal("same building but different targeted tile reused the old press", g.aim, g.msg)
	}
}
