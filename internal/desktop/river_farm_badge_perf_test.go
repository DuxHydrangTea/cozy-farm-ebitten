package desktop

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"os"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Frozen pre-P3 badge draws, intentionally independent from the new atlas
// rect table. Compare actual Ebitengine ReadPixels with the old vector path.
func legacyFarmBadgeQA(dst *e.Image, x, y float64, ripe bool) {
	if ripe {
		fill(dst, x-6, y-17, 13, 13, bark)
		fill(dst, x-4, y-15, 9, 9, farmAmber)
		fill(dst, x-3, y-12, 2, 3, farmGreen)
		fill(dst, x-1, y-10, 2, 2, farmGreen)
		fill(dst, x+1, y-13, 2, 4, farmGreen)
	} else {
		fill(dst, x-1, y-18, 3, 3, white)
		fill(dst, x-3, y-15, 7, 4, white)
		fill(dst, x-4, y-11, 9, 4, farmBlue)
		fill(dst, x-2, y-8, 5, 2, farmBlue)
	}
}

func TestFarmWorldBadgeAtlasPixels(t *testing.T) {
	im := bakeFarmWorldBadges()
	if im.Bounds() != image.Rect(0, 0, 22, 13) {
		t.Fatalf("bad atlas dimensions %v", im.Bounds())
	}
	for y := 0; y < 13; y++ {
		for x := 0; x < 22; x++ {
			var want color.RGBA
			if x < 13 {
				want = color.RGBA(bark)
				if x >= 2 && x < 11 && y >= 2 && y < 11 {
					want = color.RGBA(farmAmber)
				}
				if (x >= 3 && x < 5 && y >= 5 && y < 8) ||
					(x >= 5 && x < 7 && y >= 7 && y < 9) ||
					(x >= 7 && x < 9 && y >= 4 && y < 8) {
					want = color.RGBA(farmGreen)
				}
			} else {
				w := x - 13
				if (w >= 3 && w < 6 && y < 3) || (w >= 1 && w < 8 && y >= 3 && y < 7) {
					want = color.RGBA(white)
				}
				if y >= 7 && y < 11 || (w >= 2 && w < 7 && y >= 10 && y < 12) {
					want = color.RGBA(farmBlue)
				}
			}
			if got := im.RGBAAt(x, y); got != want {
				t.Fatalf("atlas %d,%d: got %v want %v", x, y, got, want)
			}
		}
	}
}

func TestFarmWorldBadgeNativeOracle(t *testing.T) {
	if os.Getenv("COZY_BADGE_GPU") != "1" {
		t.Skip("opt-in native badge renderer test")
	}
	q := &farmJPEGNativeWitness{}
	q.check = func() error {
		a, b := e.NewImage(1280, 720), e.NewImage(1280, 720)
		defer a.Deallocate()
		defer b.Deallocate()
		var comparisons int
		equal := func(a, b *e.Image, label string) error {
			w, h := a.Bounds().Dx(), a.Bounds().Dy()
			x, y := make([]byte, w*h*4), make([]byte, w*h*4)
			a.ReadPixels(x)
			b.ReadPixels(y)
			if !bytes.Equal(x, y) {
				for i := range x {
					if x[i] != y[i] {
						return fmt.Errorf("%s first mismatch at %d,%d channel %d (%d vs %d)", label, i/4%w, i/4/w, i%4, x[i], y[i])
					}
				}
			}
			comparisons++
			return nil
		}
		for _, bg := range []color.Color{color.Transparent, color.RGBA{23, 76, 57, 255}, color.RGBA{47, 31, 13, 101}} {
			for _, ripe := range []bool{false, true} {
				// All crop badge callsites are integer; include odd/negative,
				// every edge of screen, subimage clipping and future fractional callers.
				for _, pt := range [][2]float64{{2, 2}, {0, 0}, {-3, 15}, {3, 15}, {24, 31}, {25, 33}, {1278, 18}, {1281, 36}, {7, 717}, {1278, 735}, {-2, -2}, {13.25, 24.5}, {13.5, 24.75}} {
					a.Fill(bg)
					b.Fill(bg)
					legacyFarmBadgeQA(a, pt[0], pt[1], ripe)
					farmWorldBadge(b, pt[0], pt[1], ripe)
					if err := equal(a, b, fmt.Sprintf("badge %v at %v bg %v", ripe, pt, bg)); err != nil {
						return err
					}
				}
				a.Fill(bg)
				b.Fill(bg)
				aa := a.SubImage(image.Rect(50, 31, 74, 62)).(*e.Image)
				bb := b.SubImage(image.Rect(50, 31, 74, 62)).(*e.Image)
				legacyFarmBadgeQA(aa, 51, 50, ripe)
				farmWorldBadge(bb, 51, 50, ripe)
				if err := equal(a, b, "subimage clip"); err != nil {
					return err
				}
			}
		}
		// Actual HUD entry point with mature, barely immature, dry, exactly
		// 60% watered, and unplanted crops. No fixture objects/hover UI;
		// those paths are not changed by this optimization.
		s := r.New()
		s.Objects = nil
		s.Fields = map[int]r.Plot{
			r.At(1, 1).ID():     {Planted: true, Growth: 1, Moist: 100},
			r.At(1, 2).ID():     {Planted: true, Growth: .999, Moist: 59.99},
			r.At(1, 3).ID():     {Planted: true, Growth: .999, Moist: 60},
			r.At(1, 4).ID():     {Planted: false, Growth: 1, Moist: 0},
			r.At(2, 1).ID():     {Planted: true, Growth: 1, Moist: 0},
			r.At(2, 4).ID():     {Planted: true, Growth: .7, Moist: 0},
			r.At(19, 40).ID():   {Planted: true, Growth: 1},
			r.At(127, 199).ID(): {Planted: true, Growth: 1},
		}
		g := &riverGame{s: s, aim: r.At(-1, -1)}
		for _, origin := range [][2]int{{0, 0}, {1, 3}, {33, 17}, {-7, -3}, {32 * 160, 32 * 109}} {
			for _, tool := range []r.Tool{r.Sow, r.Pour} {
				g.tool = tool
				for mode := 0; mode < 6; mode++ {
					g.help = mode == 1
					g.build = mode == 2
					g.inv.open = mode == 3
					g.cropPicker = mode == 4
					g.farmPanel.open = mode == 5
					a.Clear()
					b.Clear()
					ox, oy := origin[0], origin[1]
					if mode == 0 {
						for row := max(0, oy/32); row <= min(r.Rows-1, (oy+598)/32); row++ {
							for col := max(0, ox/32); col <= min(r.Cols-1, (ox+1279)/32); col++ {
								f, ok := s.Fields[r.At(row, col).ID()]
								if ok && f.Planted && (f.Growth >= 1 || (tool == r.Pour && f.Moist < 60)) {
									legacyFarmBadgeQA(a, float64(col*32-ox+23), float64(row*32-oy+18), f.Growth >= 1)
								}
							}
						}
					}
					g.drawFarmFieldHUD(b, ox, oy, box{})
					if err := equal(a, b, fmt.Sprintf("HUD %v tool %v modal %d", origin, tool, mode)); err != nil {
						return err
					}
				}
			}
		}
		// Same actual logical badge renders at the two desktop output sizes.
		a.Fill(color.RGBA{67, 100, 65, 255})
		b.Fill(color.RGBA{67, 100, 65, 255})
		for _, pt := range [][2]float64{{25, 31}, {1279, 719}, {121, 127}, {195, 221}} {
			legacyFarmBadgeQA(a, pt[0], pt[1], true)
			farmWorldBadge(b, pt[0], pt[1], true)
			legacyFarmBadgeQA(a, pt[0]+14, pt[1]+9, false)
			farmWorldBadge(b, pt[0]+14, pt[1]+9, false)
		}
		if err := equal(a, b, "unscaled logical output"); err != nil {
			return err
		}
		// Reuse exactly the same source and target GPU allocations for
		// the two final-scale passes. Independently allocated texture
		// coordinates can introduce a 1-LSB bilinear precision difference
		// even when the logical RGBA frames are already identical.
		rawA, rawB := make([]byte, 1280*720*4), make([]byte, 1280*720*4)
		a.ReadPixels(rawA)
		b.ReadPixels(rawB)
		scalingInput := e.NewImage(1280, 720)
		defer scalingInput.Deallocate()
		for _, size := range [][2]int{{1280, 720}, {960, 600}} {
			target := e.NewImage(size[0], size[1])
			var op e.DrawImageOptions
			scale := float64(size[0]) / 1280
			op.GeoM.Scale(scale, scale)
			op.GeoM.Translate(0, (float64(size[1])-720*scale)/2)
			if scale < 1 {
				op.Filter = e.FilterLinear
			}
			capture := func(raw []byte) []byte {
				scalingInput.WritePixels(raw)
				target.Clear()
				target.DrawImage(scalingInput, &op)
				pixels := make([]byte, size[0]*size[1]*4)
				target.ReadPixels(pixels)
				return pixels
			}
			first, second := capture(rawA), capture(rawB)
			target.Deallocate()
			if !bytes.Equal(first, second) {
				return fmt.Errorf("scaled output %v mismatch", size)
			}
			comparisons++
		}
		p0, p1 := farmWorldRipeSprite, farmWorldWaterSprite
		for i := 0; i < 1000; i++ {
			farmWorldBadge(a, float64(i%100), 20, true)
			farmWorldBadge(a, float64(i%100), 40, false)
		}
		if farmWorldRipeSprite != p0 || farmWorldWaterSprite != p1 || p0 == nil || p1 == nil {
			return fmt.Errorf("badge cache recreated")
		}
		t.Logf("%d complete RGBA comparisons: clipping, alpha, camera, HUD gate, output scaling; atlas reused", comparisons)
		return nil
	}
	e.SetRunnableOnUnfocused(true)
	if err := e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.err != nil || !q.done {
		t.Fatalf("native badge witness incomplete: %v", q.err)
	}
}
