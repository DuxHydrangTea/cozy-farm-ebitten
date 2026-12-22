package desktop

import (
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
