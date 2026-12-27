package desktop

import (
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"image/color"
	"os"
	"testing"
)

func TestRiverLampFramesRejectUnverifiedGeometry(t *testing.T) {
	sheet := image.NewNRGBA(image.Rect(0, 0, 48, 48))
	for frame := 0; frame < 3; frame++ {
		for _, pane := range riverLampPanes {
			for y := pane.Min.Y; y < pane.Max.Y; y++ {
				for x := pane.Min.X; x < pane.Max.X; x++ {
					sheet.SetNRGBA(frame*16+x, y, color.NRGBA{255, uint8(80 + frame*50), 25, 255})
				}
			}
		}
	}
	if !riverLampFramesValid(sheet) {
		t.Fatal("valid opaque panes rejected")
	}
	sheet.SetNRGBA(32+6, 13, color.NRGBA{255, 200, 40, 128})
	if riverLampFramesValid(sheet) {
		t.Fatal("transparent pane would expose a hole")
	}
	sheet.SetNRGBA(32+6, 13, color.NRGBA{255, 200, 40, 255})
	sheet.SetNRGBA(32+8, 13, color.NRGBA{255, 200, 40, 255})
	if riverLampFramesValid(sheet) {
		t.Fatal("changed separator is not part of the verified emissive mask")
	}
	if riverLampFramesValid(nil) || riverLampFramesValid(image.NewNRGBA(image.Rect(0, 0, 47, 48))) {
		t.Fatal("invalid sheet dimensions")
	}
}

// A small GPU witness is opt-in so ordinary pure test runs do not require
// a display, or conflict with the project's other RunGame-based proof.
// Run once in the platform's actual Ebitengine window/browser.
func TestRiverLampRenderGPU(t *testing.T) {
	if os.Getenv("COZYFARM_LAMP_GPU") != "1" {
		t.Skip("set COZYFARM_LAMP_GPU=1 for the isolated GPU witness")
	}
	p := &lampProof{t: t}
	if err := e.RunGame(p); err != nil {
		t.Fatal(err)
	}
	if !p.done {
		t.Fatal("GPU witness never drew")
	}
}

type lampProof struct {
	t    *testing.T
	done bool
}

func (*lampProof) Layout(int, int) (int, int) { return 96, 96 }
func (p *lampProof) Update() error {
	if p.done {
		return e.Termination
	}
	return nil
}

func (p *lampProof) Draw(_ *e.Image) {
	if p.done {
		return
	}
	defer func() { p.done = true }()
	t := p.t
	sprite := e.NewImage(16, 48)
	defer sprite.Deallocate()
	sprite.Fill(color.RGBA{45, 55, 65, 255})
	paneColor := color.RGBA{255, 200, 37, 255}
	for _, pane := range riverLampPanes {
		sprite.SubImage(pane).(*e.Image).Fill(paneColor)
	}
	for _, tc := range []struct {
		name              string
		night, dim, alpha float32
		scale, offset, x  int
		occlude, split    bool
	}{
		{"day", 0, 0, 1, 1, 0, 20, false, false},
		{"dusk", .5, 0, 1, 1, 0, 20, false, false},
		{"night", 1, 0, 1, 1, 0, 20, false, false},
		{"rain", 1, .18, 1, 1, 0, 20, false, false},
		{"occluded", 1, .18, 1, 1, 0, 20, true, false},
		{"player-depth-split", 1, 0, 1, 2, -1, 20, true, true},
		{"partial-alpha", 1, 0, .45, 1, 0, 20, false, false},
		{"viewport-edge", 1, 0, 1, 2, -1, -8, false, false},
	} {
		view := e.NewImage(48, 48)
		dst := e.NewImage(96, 96)
		baseline := e.NewImage(96, 96)
		red, green, blue := riverSceneTint(tc.night, tc.dim)
		var op e.DrawImageOptions
		op.Filter = e.FilterNearest
		op.ColorScale.Scale(red, green, blue, 1)
		op.GeoM.Scale(float64(tc.scale), float64(tc.scale))
		op.GeoM.Translate(float64(tc.offset), float64(tc.offset))
		ground := color.RGBA{80, 105, 66, 255}
		view.Fill(ground)
		l := riverLampLighting{screen: dst, scene: op, night: tc.night, dim: tc.dim}
		l.draw(view, sprite, tc.x, 0, tc.alpha, true)
		// Reproduce the player depth break and a later foreground surface.
		if tc.split {
			dst.DrawImage(view, &op)
			view.Clear()
		}
		if tc.occlude {
			view.SubImage(image.Rect(tc.x+6, 13, tc.x+8, 18)).(*e.Image).Fill(color.RGBA{40, 120, 90, 255})
		}
		dst.DrawImage(view, &op)
		view.Fill(ground)
		blitRiver(view, sprite, tc.x, 0, tc.alpha)
		if tc.occlude {
			view.SubImage(image.Rect(tc.x+6, 13, tc.x+8, 18)).(*e.Image).Fill(color.RGBA{40, 120, 90, 255})
		}
		baseline.DrawImage(view, &op)
		a, b := make([]byte, 96*96*4), make([]byte, 96*96*4)
		dst.ReadPixels(a)
		baseline.ReadPixels(b)
		pixel := func(buf []byte, x, y int) [4]byte {
			x = x*tc.scale + tc.offset + tc.scale/2
			y = y*tc.scale + tc.offset + tc.scale/2
			n := (y*96 + x) * 4
			return [4]byte{buf[n], buf[n+1], buf[n+2], buf[n+3]}
		}
		right, old := pixel(a, tc.x+9, 15), pixel(b, tc.x+9, 15)
		if tc.night > 0 && tc.alpha == 1 {
			if right[0] <= old[0]+20 || right[1] <= old[1]+15 || right[3] != 255 {
				t.Errorf("%s emissive pane %v baseline %v", tc.name, right, old)
			}
		} else if right != old {
			t.Errorf("%s must be identical: %v != %v", tc.name, right, old)
		}
		if tc.x >= 0 {
			// Far from halo: frame stays normal tinted color.
			if pixel(a, tc.x+8, 35) != pixel(b, tc.x+8, 35) {
				t.Errorf("%s non-emissive pole changed", tc.name)
			}
			if tc.occlude && pixel(a, tc.x+6, 15) != pixel(b, tc.x+6, 15) {
				t.Errorf("%s foreground failed to obscure glass", tc.name)
			}
		}
		view.Deallocate()
		dst.Deallocate()
		baseline.Deallocate()
	}
}
