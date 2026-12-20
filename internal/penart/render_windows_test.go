//go:build windows

package penart

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"github.com/hajimehoshi/ebiten/v2"
)

type nativePenProbe struct {
	a    *Art
	done bool
	err  error
}

var markerByRole = [RoleCount]color.NRGBA{
	{201, 13, 211, 255}, {141, 31, 221, 255}, {81, 51, 231, 255}, {241, 171, 31, 255},
	{21, 174, 225, 255}, {61, 18, 220, 255}, {34, 196, 99, 255}, {236, 44, 93, 255},
}
var fakeBackdrop = color.NRGBA{11, 12, 13, 255}

func waveColor(n int) color.NRGBA { return color.NRGBA{uint8(80 + n*17), 17, 229, 255} }

func (g *nativePenProbe) Layout(_, _ int) (int, int) { return 440, 320 }
func (g *nativePenProbe) Update() error {
	if g.done {
		if g.err != nil {
			return g.err
		}
		return ebiten.Termination
	}
	return nil
}
func (g *nativePenProbe) Draw(screen *ebiten.Image) {
	if g.done {
		return
	}
	stage := ebiten.NewImage(440, 320)
	defer stage.Deallocate()
	stage.Fill(fakeBackdrop)
	if !Enclosure(stage, farm.Duck, 330, 112, true, false) ||
		!g.a.DrawHouse(stage, farm.Chicken, 80, 140, 1, false) ||
		!g.a.DrawHouse(stage, farm.Cow, 200, 145, 1, false) ||
		!g.a.DrawHouse(stage, farm.Sheep, 200, 260, 1, false) ||
		!g.a.DrawHouse(stage, farm.Bee, 70, 240, 1, false) ||
		!g.a.DrawDeck(stage, 330, 112, 1, false) ||
		!g.a.DrawWater(stage, 330, 112, 1, .5, false, false) ||
		!g.a.DrawTrough(stage, farm.Cow, 200, 260, 1, false) ||
		g.a.DrawWater(stage, 120, 220, 1, .5, false, true) ||
		g.a.DrawWater(stage, -1000, 112, 1, .5, false, false) ||
		g.a.DrawHouse(stage, farm.Chicken, 380, 290, 1, true) ||
		g.a.DrawTrough(stage, farm.Chicken, 140, 280, 1, false) {
		g.err = fmt.Errorf("available role or contrast/fallback contract failed")
		g.done = true
		return
	}
	screen.DrawImage(stage, nil)
	pixels := make([]byte, 440*320*4)
	stage.ReadPixels(pixels)
	for _, check := range []struct {
		x, y int
		want color.NRGBA
		what string
	}{
		{53, 26, markerByRole[Coop], "exact coop crop at upper-left"},
		{52, 26, fakeBackdrop, "no off-crop coop paint"},
		{53, 132, fakeBackdrop, "coop bottom offset, not collision edge"},
		{149, 20, markerByRole[Barn], "Barn pivot"},
		{165, 159, markerByRole[Shelter], "Shelter pivot"},
		{70, 220, markerByRole[Hive], "Hive half-pixel pivot"},
		{66, 234, color.NRGBAModel.Convert(fenceDark).(color.NRGBA), "small wooden hive leg underneath"},
		{122, 273, markerByRole[Trough], "correct trough crop and noninteractive anchor"},
		{270, 79, color.NRGBAModel.Convert(openYard).(color.NRGBA), "transparent grass key exposes yard"},
		{271, 79, markerByRole[Shore], "unchanged native shoreline before wave"},
		{286, 95, waveColor(2), "wave substitutes middle cell and progresses with clock"},
		{373, 134, waveColor(4), "clipped wave preserves 8x8 right-bottom interior"},
		{374, 134, markerByRole[Shore], "outside rim is never an animation cell"},
		{308, 156, markerByRole[Deck], "deck starts inland of water"},
		{308, 187, markerByRole[Deck], "deck repeat is from authored first row"},
		{330, 191, color.NRGBAModel.Convert(openYard).(color.NRGBA), "open approach behind the deck"},
		{379, 259, fakeBackdrop, "high contrast suppressed sprite"},
	} {
		o := (check.y*440 + check.x) * 4
		got := color.NRGBA{pixels[o], pixels[o+1], pixels[o+2], pixels[o+3]}
		if got != check.want {
			g.err = fmt.Errorf("%s at %d,%d: got %v want %v", check.what, check.x, check.y, got, check.want)
			break
		}
	}
	g.done = true
}

func TestNativePenSyntheticPixelLayers(t *testing.T) {
	if os.Getenv("COZY_PEN_NATIVE") != "1" {
		t.Skip("opt-in Windows offscreen renderer; no screenshot")
	}
	root := t.TempDir()
	for _, s := range Specs() {
		syntheticSheet(t, root, s, func(im *image.NRGBA) {
			decoy := color.NRGBA{251, 33, 7, 255}
			switch s.Role {
			case Shore:
				fillSwatch(im, im.Bounds(), markerByRole[Shore])
				im.SetNRGBA(0, 0, color.NRGBA{62, 137, 72, 255})
			case Ripple:
				for n := 0; n < 8; n++ {
					fillSwatch(im, image.Rect(16*n, 0, 16*(n+1), 16), waveColor(n))
				}
			case Deck:
				fillSwatch(im, im.Bounds(), decoy)
				fillSwatch(im, image.Rect(0, 0, 48, 16), markerByRole[Deck])
			default:
				fillSwatch(im, im.Bounds(), decoy)
				fillSwatch(im, sprites[s.Role].src, markerByRole[s.Role])
			}
		})
	}
	a, r := Load(root)
	if r.Count != int(RoleCount) {
		t.Fatal(r)
	}
	defer a.Close()
	ebiten.SetWindowSize(440, 320)
	ebiten.SetWindowPosition(-18000, -18000)
	ebiten.SetRunnableOnUnfocused(true)
	g := &nativePenProbe{a: a}
	if e := ebiten.RunGameWithOptions(g, &ebiten.RunGameOptions{InitUnfocused: true, SkipTaskbar: true}); e != nil {
		t.Fatal(e)
	}
	if !g.done {
		t.Fatal("no native draw completed")
	}
	t.Log("native Windows generated swatches verify all eight roles, crop pivots, color key, clipped ripple, deck layer and high-contrast bypass; no licensed sheets opened")
}
