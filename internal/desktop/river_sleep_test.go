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

// Match the real Update order instead of calling stepRiver on a frozen clock.
func stepRiverDawnFrame(t *testing.T, g *riverGame, in riverInput, press, down, release bool) {
	t.Helper()
	const x, y = 860, 634
	over, _ := g.routeMouse(&in, x, y, press, down, release)
	g.advanceRiverInputFrame(&in)
	g.routeRiverAim(in, x, y, over, press, down, false)
	if err := g.stepRiver(in, x, y, false); err != nil {
		t.Fatal(err)
	}
}

func prepareRiverDawnTest(t *testing.T, earlyLegacy bool) (*riverGame, r.Cell, int) {
	t.Helper()
	g := farmCheckGame()
	s := g.s
	if earlyLegacy {
		s.Minutes, s.Economy = 0, nil
		s.MigrateFarm()
		if err := s.Validate(); err != nil || s.NextDawnDay() != 0 {
			t.Fatal("fixture must be a valid early legacy farm", err)
		}
		s.Advance(359)
	} else {
		s.Advance(r.Day - 1)
	}
	if s.Minutes%r.Day != 359 {
		t.Fatal("display must show 05:59")
	}
	door := s.Objects[0].Door()
	s.Player, g.dir = door.Add(1, 0).Center(), r.At(-1, 0)
	s.Economy.Bag[r.EggItem] = 1
	if !s.Ship(r.EggItem, 1) {
		t.Fatal("must queue one egg")
	}
	for i, o := range s.Objects {
		if o.Kind == r.Coop {
			if s.FeedPen(i) != 6 {
				t.Fatal("need six real rations for two hens")
			}
			return g, door, i
		}
	}
	t.Fatal("missing coop")
	return nil, r.Cell{}, -1
}

func TestRiverSleepNaturalDawnOnlySettlesOnceAtDisplayed0559(t *testing.T) {
	for _, early := range []bool{false, true} {
		era := "normal day"
		if early {
			era = "valid first legacy morning"
		}
		for _, source := range []string{"fresh E/X before clock", "HUD release on dawn frame", "held HUD through dawn frame", "fresh E/X overrides held HUD on dawn"} {
			t.Run(era+"/"+source, func(t *testing.T) {
				g, door, coop := prepareRiverDawnTest(t, early)
				s := g.s
				start, day, coins, player := s.Minutes, s.NextDawnDay(), s.Coins, s.Player
				if early && day != 0 || !early && day != 1 || start%r.Day != 359 {
					t.Fatal("not the displayed intended morning")
				}
				if source == "fresh E/X before clock" {
					g.frame = 119
					stepRiverDawnFrame(t, g, riverInput{act: true}, false, false, false)
				} else {
					g.frame = 118
					stepRiverDawnFrame(t, g, riverInput{}, true, true, false)
					if s.Minutes != start || g.mouseSleep.source != s || g.mouseSleep.aim != door || g.mouseSleep.dawn != day {
						t.Fatal("stable mouse target failed to witness the 05:59 display", g.mouseSleep)
					}
					if source == "held HUD through dawn frame" {
						stepRiverDawnFrame(t, g, riverInput{}, false, true, false)
						if s.Minutes != start+1 || g.mouseSleep.dawn != day || g.mouseSleep.source != s {
							t.Fatal("the clock crossing must not erase the original plan before release")
						}
					}
					stepRiverDawnFrame(t, g, riverInput{act: source == "fresh E/X overrides held HUD on dawn"}, false, false, true)
				}
				receipt := s.Economy.LatestReceipt
				if s.Minutes != start+1 || s.Economy.LastPaidDay != day || s.ShipQty(r.EggItem) != 0 || s.Player != player ||
					s.Coins != coins+r.EggItem.Price() || s.Economy.LastPayment != r.EggItem.Price() || receipt == nil ||
					s.PenCollection(coop).Stored() != 2 || s.Objects[coop].Feed != 4 || !strings.Contains(g.msg, "Đã nhận 5 xu") {
					t.Fatal("old planned wake caused another day, changed position, or erased real first-dawn feedback", s.Minutes, g.msg)
				}
				for _, hen := range s.Objects[coop].Herd {
					if hen.Goods != 1 {
						t.Fatal("each hen should produce and consume exactly once")
					}
				}
				// The user now sees 06:00 and explicitly chooses a new morning.
				stepRiverDawnFrame(t, g, riverInput{act: true}, false, false, false)
				if s.Minutes != start+1+r.Day || s.Player != door.Center() || s.Economy.LastPaidDay != day+1 ||
					s.Coins != coins+r.EggItem.Price() || s.Economy.LastPayment != 0 || s.Economy.LatestReceipt != receipt ||
					s.PenCollection(coop).Stored() != 4 || s.Objects[coop].Feed != 2 {
					t.Fatal("a fresh action at visible 06:00 should advance once without a second payout", s.Minutes, g.msg)
				}
			})
		}
	}
}

func TestRiverSleepMidnightDoesNotChangeThePromisedDawn(t *testing.T) {
	for _, mouse := range []bool{false, true} {
		g := farmCheckGame()
		s := g.s
		s.Advance(r.Day - 1 - s.Minutes) // 23:59, before this frame ticks to midnight.
		door := s.Objects[0].Door()
		s.Player, g.dir = door.Add(1, 0).Center(), r.At(-1, 0)
		if s.Minutes != r.Day-1 || s.NextDawnDay() != 1 {
			t.Fatal("not the same pre-midnight planned morning")
		}
		g.frame = 119
		if mouse {
			g.frame = 118
			stepRiverDawnFrame(t, g, riverInput{}, true, true, false)
			stepRiverDawnFrame(t, g, riverInput{}, false, false, true)
		} else {
			stepRiverDawnFrame(t, g, riverInput{act: true}, false, false, false)
		}
		if s.Minutes != r.Day+360 || s.Player != door.Center() || s.Economy.LastPaidDay != 1 {
			t.Fatal("midnight cancellation or wrong wake day", mouse, s.Minutes, g.msg)
		}
	}
}

func TestRiverSleepLegacyMinuteZeroStillWaitsUntilFirstMorning(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	s.Minutes, s.Economy = 0, nil
	s.MigrateFarm()
	if err := s.Validate(); err != nil || s.NextDawnDay() != 0 {
		t.Fatal("legal first-day save fixture", err)
	}
	door := s.Objects[0].Door()
	s.Player, g.dir = door.Add(1, 0).Center(), r.At(-1, 0)
	stepRiverDawnFrame(t, g, riverInput{act: true}, false, false, false)
	if s.Minutes != 360 || s.Economy.LastPaidDay != 0 || s.Player != door.Center() {
		t.Fatal("legacy midnight must still wake at the first day’s 06:00", s.Minutes, g.msg)
	}
}

func TestRiverSleepNaturalDawnDoesNotSwallowOtherInteractions(t *testing.T) {
	for _, name := range []string{"empty porch", "coop", "well"} {
		t.Run(name, func(t *testing.T) {
			g, _, coop := prepareRiverDawnTest(t, false)
			s := g.s
			q := farmBinCell(s.Objects[0])
			if name == "coop" {
				q = s.Objects[coop].Door()
			}
			if name == "well" {
				q = s.Objects[2].Door()
				s.Can = 1
			}
			s.Player, g.dir = q.Add(1, 0).Center(), r.At(-1, 0)
			g.frame = 119
			stepRiverDawnFrame(t, g, riverInput{act: true}, false, false, false)
			if s.Minutes != r.Day+360 || s.Coins != 100+r.EggItem.Price() {
				t.Fatal("unrelated interaction advanced additional time")
			}
			switch name {
			case "empty porch":
				if !g.farmPanel.open || g.farmPanel.mode != farmShipping {
					t.Fatal("porch did not open shipping")
				}
			case "coop":
				if !g.farmPanel.open || g.farmPanel.mode != farmPen {
					t.Fatal("coop did not open after dawn")
				}
			case "well":
				if s.Can != s.Capacity() {
					t.Fatal("well interaction blocked at dawn")
				}
			}
		})
	}
}
