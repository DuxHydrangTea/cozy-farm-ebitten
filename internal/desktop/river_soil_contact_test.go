package desktop

import (
	"bytes"
	r "cozyfarm.local/golang/internal/world/river"
	"image"
	"testing"
)

func TestSoilContactMatchesWorldTick(t *testing.T) {
	for _, scene := range []string{"feel-hoe-before", "feel-hoe-hit", "feel-hoe-settled", "feel-water-before", "feel-water-hit", "feel-water-empty", "feel-water-cancel", "feel-water-mixed"} {
		t.Run(scene, func(t *testing.T) {
			g := riverGame{s: r.New(), moving: -1}
			if err := g.prepareSoilContactQA(scene); err != nil {
				t.Fatal(err)
			}
			p := g.aim
			f, exists := g.s.Fields[p.ID()]
			switch scene {
			case "feel-hoe-before":
				if exists {
					t.Fatal("tilled before contact")
				}
			case "feel-hoe-hit", "feel-hoe-settled":
				if !exists || f.Bare {
					t.Fatal("unprepared at contact")
				}
			case "feel-water-before":
				if g.s.Can != 3 || f.Moist != 0 {
					t.Fatal("spent before strike")
				}
			case "feel-water-hit":
				if g.s.Can != 2 || f.Moist != 100 {
					t.Fatal("changed water and FX at different ticks")
				}
			case "feel-water-mixed":
				seen := map[r.Cell]bool{}
				for _, fx := range g.effects {
					if seen[fx.cell] || g.s.Fields[fx.cell.ID()].Moist != 100 || fx.cell == p.Add(0, -1) || fx.cell == p.Add(0, 1) {
						t.Fatal("incorrect charged FX", fx)
					}
					seen[fx.cell] = true
				}
			}
			for _, fx := range g.effects {
				if !g.contactOwnsTarget(fx.cell) {
					t.Fatal("post-use HUD covers contact", fx.cell)
				}
			}
			if g.contactOwnsTarget(p.Add(10, 10)) {
				t.Fatal("hid an unrelated target")
			}
			if scene == "feel-hoe-settled" && len(g.effects) != 0 {
				t.Fatal("stale contact")
			}
		})
	}
}

func TestSoilContactStampBoundsAndShapes(t *testing.T) {
	hoe, pour := riverContactStrip(r.Hoe), riverContactStrip(r.Pour)
	if !hoe.Bounds().Eq(image.Rect(0, 0, 16*riverContactTicks, 16)) || hoe.Bounds() != pour.Bounds() {
		t.Fatal("contact frames must be one cell")
	}
	for tick := 0; tick < riverContactTicks; tick++ {
		var ha, wa []byte
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				ha = append(ha, hoe.NRGBAAt(tick*16+x, y).A)
				wa = append(wa, pour.NRGBAAt(tick*16+x, y).A)
			}
		}
		if bytes.Equal(ha, wa) || bytes.Equal(ha, make([]byte, 256)) || bytes.Equal(wa, make([]byte, 256)) {
			t.Fatal("absent or indistinct soil silhouette", tick)
		}
	}
}
