package actors

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"github.com/hajimehoshi/ebiten/v2"
)

var palette = color.Palette{color.Transparent, color.RGBA{R: 255, A: 255}, color.RGBA{G: 255, A: 255}, color.RGBA{B: 255, A: 255}, color.RGBA{R: 255, B: 255, A: 255}}

func picture(t *testing.T, root string, s spec, marks map[image.Point]uint8) {
	t.Helper()
	name := filepath.Join(root, filepath.FromSlash(s.name))
	if e := os.MkdirAll(filepath.Dir(name), 0700); e != nil {
		t.Fatal(e)
	}
	im := image.NewPaletted(image.Rect(0, 0, s.w, s.h), palette)
	for p, c := range marks {
		im.SetColorIndex(p.X, p.Y, c)
	}
	f, e := os.Create(name)
	if e != nil {
		t.Fatal(e)
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	e = enc.Encode(f, im)
	if f.Close() != nil || e != nil {
		t.Fatal("synthetic atlas write failed")
	}
}
func TestLayersAndDimensions(t *testing.T) {
	root := t.TempDir()
	p := image.Pt(32, 40)
	picture(t, root, player, map[image.Point]uint8{p: 1, image.Pt(30, 40): 1})
	picture(t, root, spec{clothes[0], pw, ph}, map[image.Point]uint8{p: 2})
	picture(t, root, villagers[0], map[image.Point]uint8{p: 1})
	picture(t, root, spec{villagers[1].name, 32, 32}, nil)
	s, r := loadCPU(root)
	if r.PlayerLayers != 0 || s.player != nil || r.NPCs != 1 || s.npc[1] != nil {
		t.Fatalf("shirt missing or invalid NPC did not fall back: %+v", r)
	}
	picture(t, root, spec{clothes[2], pw, ph}, map[image.Point]uint8{p: 3})
	picture(t, root, spec{clothes[4], pw, ph}, map[image.Point]uint8{p: 4})
	s, r = loadCPU(root)
	if r != (Report{PlayerLayers: 4, NPCs: 1}) || s.player.Bounds() != playerClip || s.npc[0].Bounds() != used {
		t.Fatalf("clips/counts: %+v", r)
	}
	if s.player.At(p.X, p.Y) != (color.RGBA{R: 255, B: 255, A: 255}) || s.player.At(30, 40) != (color.RGBA{R: 255, A: 255}) {
		t.Fatal("layer order or alpha composition incorrect")
	}
	if e := os.WriteFile(filepath.Join(root, filepath.FromSlash(player.name)), []byte("not PNG"), 0600); e != nil {
		t.Fatal(e)
	}
	s, r = loadCPU(root)
	if s.player != nil || r.PlayerLayers != 0 || r.NPCs != 1 {
		t.Fatal("invalid player must not affect valid NPC")
	}
}
func TestPoseAndEmpty(t *testing.T) {
	for _, v := range []struct {
		dir  int
		row  int
		flip bool
	}{{farm.South, 0, false}, {farm.East, 1, false}, {farm.West, 1, true}, {farm.North, 2, false}} {
		for _, walk := range []bool{false, true} {
			want := frame{v.row, 3, v.flip}
			elapsed := 1.
			if walk {
				want.row += 3
			}
			if f := playerFrame(v.dir, walk, elapsed); f != want {
				t.Fatalf("wrong pose %+v want %+v", f, want)
			}
		}
	}
	for _, elapsed := range []float64{-1, math.NaN(), math.Inf(1), 1e6} {
		if playerFrame(farm.South, true, elapsed).col != 0 {
			t.Error("invalid elapsed advanced frame")
		}
	}
	if npcFrame("north", true, 9) != (frame{5, 5, false}) || npcFrame("west", false, -4) != (frame{1, 0, true}) || MerchantColumn(0, 3) != 3 || MerchantColumn(601, 0) != 0 {
		t.Error("NPC pose mismatch")
	}
	for _, root := range []string{"", filepath.Join(t.TempDir(), "missing")} {
		s, r := Load(root)
		if r != (Report{}) || s.DrawPlayer(nil, 0, 0, 1, 0, false, 0) || s.DrawNPC(nil, 0, 0, 0, 1, "south", false, 0) {
			t.Fatal("empty fallback")
		}
		s.Close()
		s.Close()
	}
}
func TestExplicitLocalInventory(t *testing.T) {
	root := os.Getenv("COZY_ACTORS_VERIFY_ROOT")
	if root == "" {
		t.Skip("optional local art is never required for CI")
	}
	_, r := loadCPU(root)
	t.Logf("local inventory: %d player layers, %d NPC sheets", r.PlayerLayers, r.NPCs)
	if r.PlayerLayers < 3 || r.NPCs != 7 {
		t.Fatalf("incomplete user-selected art: %+v", r)
	}
}

type renderProbe struct {
	sprites  *Sprites
	t        *testing.T
	rendered bool
}

func (g *renderProbe) Layout(w, h int) (int, int) { return 128, 128 }
func (g *renderProbe) Update() error {
	if g.rendered {
		return ebiten.Termination
	}
	return nil
}
func (g *renderProbe) Draw(_ *ebiten.Image) {
	if g.rendered {
		return
	}
	g.rendered = true
	dst := ebiten.NewImage(128, 128)
	defer dst.Deallocate()
	if !g.sprites.DrawPlayer(dst, 64, 64, 1, farm.East, false, 0) {
		g.t.Error("east player missing")
		return
	}
	if dst.At(66, 63) != (color.RGBA{R: 255, A: 255}) {
		g.t.Errorf("east anchor = %v", dst.At(66, 63))
	}
	dst.Clear()
	if !g.sprites.DrawPlayer(dst, 64, 64, 1, farm.West, false, 0) || dst.At(61, 63) != (color.RGBA{R: 255, A: 255}) {
		g.t.Errorf("west mirror = %v", dst.At(61, 63))
	}
	dst.Clear()
	if !g.sprites.DrawNPC(dst, 0, 64, 64, 2, "north", true, 5) || dst.At(64, 62) != (color.RGBA{B: 255, A: 255}) || dst.At(64, 64) != (color.RGBA{}) {
		g.t.Errorf("NPC crop/anchor = %v / %v", dst.At(64, 62), dst.At(64, 64))
	}
}
func TestSyntheticNativeDraw(t *testing.T) {
	if os.Getenv("COZY_ACTORS_RENDER_TEST") != "1" {
		t.Skip("opt-in native GPU test")
	}
	root := t.TempDir()
	picture(t, root, player, map[image.Point]uint8{image.Pt(34, 64+40): 1})
	for _, i := range []int{0, 2} {
		picture(t, root, spec{clothes[i], pw, ph}, nil)
	}
	picture(t, root, villagers[0], map[image.Point]uint8{image.Pt(5*64+32, 5*64+40): 3, image.Pt(5*64+32, 5*64+41): 4})
	s, r := Load(root)
	defer s.Close()
	if r != (Report{PlayerLayers: 3, NPCs: 1}) {
		t.Fatal(r)
	}
	g := renderProbe{sprites: s, t: t}
	ebiten.SetWindowPosition(-18000, -18000)
	ebiten.SetWindowSize(128, 128)
	ebiten.SetRunnableOnUnfocused(true)
	if e := ebiten.RunGameWithOptions(&g, &ebiten.RunGameOptions{InitUnfocused: true, SkipTaskbar: true}); e != nil {
		t.Fatal(e)
	}
	if !g.rendered {
		t.Fatal("no native draw")
	}
}
