package desktop

import (
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func annualUprootGame() (*riverGame, r.Cell) {
	g := farmCheckGame()
	g.tool, g.dir = r.Clear, r.At(0, 1)
	g.s.Player = r.StarterPosition().Center()
	p := r.At(59, 94)
	g.s.Fields[p.ID()] = r.Plot{Planted: true, Crop: r.CropTomato, Growth: .37, Moist: 61}
	return g, p
}

func TestRiverAnnualUprootRequiresFreshReleaseAfterWarning(t *testing.T) {
	for _, source := range []string{"keyboard or pad A", "world mouse"} {
		t.Run(source, func(t *testing.T) {
			g, p := annualUprootGame()
			before := g.s.Fields[p.ID()]
			mouse := source == "world mouse"
			step := func(press, down, release bool) {
				t.Helper()
				in, x, y := riverInput{use: press, down: down}, 0, 0
				if mouse {
					cam := g.cameraPixels()
					x, y = int(2*p.Center().X)-cam.x, int(2*p.Center().Y)-cam.y
					in = riverInput{}
					over, _ := g.routeMouse(&in, x, y, press, down, release)
					g.routeRiverAim(in, x, y, over, press, down, false)
				}
				if err := g.stepRiver(in, x, y, false); err != nil {
					t.Fatal(err)
				}
			}
			step(true, true, false)
			for range 8 {
				step(false, true, false)
			}
			if g.plantClear.active || g.swing != nil || g.s.Fields[p.ID()] != before {
				t.Fatal("holding the first press committed anything")
			}
			step(false, false, true)
			if !g.plantClear.active || g.swing != nil || !strings.Contains(g.msg, "Mất hạt") {
				t.Fatal("release must show the warning only", g.msg)
			}
			for range 8 {
				step(false, false, false)
			}
			step(true, true, false)
			for range 8 {
				step(false, true, false)
			}
			if !g.plantClear.active || g.swing != nil || g.s.Fields[p.ID()] != before {
				t.Fatal("second held press must not act until released")
			}
			step(false, false, true)
			if g.plantClear.active || g.swing == nil || g.s.Fields[p.ID()] != before {
				t.Fatal("fresh release should start the animation, not act immediately")
			}
			for range 7 * poseTicks {
				step(false, false, false)
			}
			if g.s.Fields[p.ID()] != (r.Plot{Moist: before.Moist}) || g.s.Harvest != 0 {
				t.Fatal("animation did not uproot once and preserve the tilled soil")
			}
		})
	}
}

func TestRiverAnnualUprootLosesConsentOnCancelOtherTargetToolAndTimeout(t *testing.T) {
	for _, branch := range []string{"cancel", "other aim", "other tool", "expired", "help", "replaced crop"} {
		t.Run(branch, func(t *testing.T) {
			g, p := annualUprootGame()
			use := riverInput{use: true}
			g.stepRiver(use, 0, 0, false)
			if !g.plantClear.active {
				t.Fatal("no first confirmation")
			}
			switch branch {
			case "cancel":
				g.stepRiver(riverInput{cancel: true}, 0, 0, false)
			case "other aim":
				g.dir = r.At(1, 0)
				g.stepRiver(riverInput{}, 0, 0, false)
				g.dir = r.At(0, 1)
			case "other tool":
				g.stepRiver(riverInput{number: 4}, 0, 0, false)
				g.stepRiver(riverInput{number: 5}, 0, 0, false)
			case "expired":
				g.frame = g.plantClear.expires
			case "help":
				g.riverHelpFrame(true, false)
				g.riverHelpFrame(true, false)
			case "replaced crop":
				f := g.s.Fields[p.ID()]
				f.Growth = .01 // Cannot be the same plant; annual growth never reverses.
				g.s.Fields[p.ID()] = f
			}
			g.stepRiver(use, 0, 0, false)
			if !g.plantClear.active || g.swing != nil || !g.s.Fields[p.ID()].Planted {
				t.Fatal("stale consent authorized destruction")
			}
		})
	}
}

func TestRiverAnnualUprootProtectsRipeningAndChangedPlantAtImpact(t *testing.T) {
	for _, branch := range []string{"ripe before release", "ripe at impact", "removed at impact", "different crop at impact", "cancel at impact"} {
		t.Run(branch, func(t *testing.T) {
			g, p := annualUprootGame()
			f := g.s.Fields[p.ID()]
			f.Growth = .999999
			g.s.Fields[p.ID()] = f
			use := riverInput{use: true}
			g.stepRiver(use, 0, 0, false)
			if branch == "ripe before release" {
				g.stepRiver(riverInput{use: true, down: true}, 0, 0, false)
				g.frame = 119
				g.advanceRiverFrame()
				g.stepRiver(riverInput{}, 0, 0, false)
				if g.swing != nil || g.s.Fields[p.ID()].Growth != 1 || !strings.Contains(g.msg, "Thu hoạch") {
					t.Fatal("ripening between press and release must never clear", g.msg)
				}
				return
			}
			g.stepRiver(use, 0, 0, false)
			if g.swing == nil {
				t.Fatal("unripe crop should commence the authorized swing")
			}
			for range poseTicks - 1 {
				g.stepRiver(riverInput{}, 0, 0, false)
			}
			in := riverInput{}
			switch branch {
			case "ripe at impact":
				g.frame = 119
				g.advanceRiverFrame()
			case "removed at impact":
				g.s.Fields[p.ID()] = r.Plot{Moist: f.Moist}
			case "different crop at impact":
				f.Crop = r.CropCarrot
				g.s.Fields[p.ID()] = f
			case "cancel at impact":
				in.cancel = true
			}
			want := g.s.Fields[p.ID()]
			g.stepRiver(in, 0, 0, false)
			if g.s.Fields[p.ID()] != want || len(g.effects) != 0 || g.s.Harvest != 0 {
				t.Fatal("canceled/invalid impact acted on the current field")
			}
			if branch == "ripe at impact" && (want.Growth != 1 || !strings.Contains(g.msg, "Thu hoạch")) {
				t.Fatal("maturity crossed at impact without a harvest hint", g.msg)
			}
		})
	}
}
