package animalart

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

type pose struct {
	name           string
	species, index int
	t, shelter     float64
	day            bool
	row, col       int
	flip           bool
}

var poses = []pose{
	{"chicken still", farm.Chicken, 8, 0, 0, true, 0, 0, false},
	{"chicken night", farm.Chicken, 8, 4, 0, false, 0, 0, false},
	{"chicken left", farm.Chicken, 0, .05, 0, true, 1, 0, true},
	{"chicken advance", farm.Chicken, 0, .25, 0, true, 1, 1, true},
	{"chicken right", farm.Chicken, 0, 8, 0, true, 1, 4, false},
	{"chicken index phase", farm.Chicken, 2, .05, 0, true, 1, 1, true},
	{"duck shore", farm.Duck, 0, .28, .6, true, 1, 1, true},
	{"duck swim", farm.Duck, 0, .28, .1, true, 8, 1, true},
	{"duck calm water", farm.Duck, 3, 0, 0, true, 7, 0, false},
	{"duck night", farm.Duck, 0, .28, 1, false, 0, 0, false},
	{"duck at threshold", farm.Duck, 0, .28, .55, true, 1, 1, true},
	{"cow walk", farm.Cow, 0, .28, 0, true, 3, 1, true},
	{"cow last walked frame", farm.Cow, 0, 1.5, 0, true, 3, 7, true},
	{"cow still", farm.Cow, 0, 0, 0, true, 0, 0, false},
	{"sheep walk", farm.Sheep, 0, .28, 0, true, 3, 1, true},
	{"sheep night", farm.Sheep, 0, .28, 1, false, 0, 0, false},
	{"bee rest", farm.Bee, 3, 0, 0, true, 0, 0, false},
	{"bee flap 1", farm.Bee, 0, .126, 0, true, 0, 1, false},
	{"bee flap 2", farm.Bee, 0, .251, 0, true, 0, 2, false},
	{"bee flap 3", farm.Bee, 0, .376, 0, true, 0, 3, false},
	{"bee flap wraps", farm.Bee, 0, .501, 0, true, 0, 0, false},
	{"bee index phase", farm.Bee, 3, .126, 0, true, 0, 0, false},
	{"bee night", farm.Bee, 2, 1, 0, false, 0, 0, false},
}

func TestReferencePoses(t *testing.T) {
	for _, p := range poses {
		if got, flip := selectFrame(p.species, p.t, p.index, p.day, p.shelter); got != (frame{p.row, p.col}) || flip != p.flip {
			t.Errorf("%s: frame=%+v mirrored=%t", p.name, got, flip)
		}
	}
	for _, elapsed := range []float64{-1, math.NaN(), math.Inf(1), 1e7} {
		if f, flip := selectFrame(farm.Chicken, elapsed, 0, true, 0); f != (frame{}) || flip {
			t.Fatalf("invalid clock used: %v", elapsed)
		}
	}
	if f, flip := selectFrame(farm.Cow, 1, -1, true, 0); f != (frame{}) || flip {
		t.Fatal("negative index used")
	}
	if f, _ := selectFrame(farm.Cow, 1, math.MaxInt, true, 0); f.row != 3 || f.col < 0 || f.col >= 8 {
		t.Fatal("large index defaulted outside mapped range", f)
	}
	for i, expected := range []int{7, 12, 27, 27, 4} {
		species := farm.Chicken + i
		seen := map[frame]bool{}
		s := specs[species]
		for _, f := range framesFor(species) {
			if seen[f] || f.row >= rows || f.col >= columns || !f.rect(s.size).In(image.Rect(0, 0, s.w, s.h)) {
				t.Errorf("invalid listed frame for species %d: %v", species, f)
			}
			seen[f] = true
		}
		if len(seen) != expected {
			t.Errorf("species %d: %d source frames", species, len(seen))
		}
	}
}

func markColor(species int, f frame) color.RGBA {
	return color.RGBA{R: uint8(species * 25), G: uint8(f.row * 19), B: uint8(18 + f.col*28), A: 255}
}

func writeFixture(t *testing.T, root string, species, variant int) {
	t.Helper()
	s := specs[species]
	w := s.w
	if variant == 1 {
		w++
	}
	im := image.NewRGBA(image.Rect(0, 0, w, s.h))
	for i, f := range framesFor(species) {
		if variant == 2 && i == 0 {
			continue // Right dimensions, one unsupported transparent pose.
		}
		xy := f.rect(s.size).Min.Add(image.Pt(s.footX+3, s.footY-2))
		im.SetRGBA(xy.X, xy.Y, markColor(species, f))
	}
	p := filepath.Join(root, filepath.FromSlash(s.path))
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, im)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("fixture: encode=%v close=%v", err, closeErr)
	}
}

func TestIndependentFallback(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, farm.Chicken, 0)
	writeFixture(t, root, farm.Duck, 1)
	writeFixture(t, root, farm.Cow, 2)
	p := filepath.Join(root, filepath.FromSlash(specs[farm.Sheep].path))
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("not a PNG"), 0600); err != nil {
		t.Fatal(err)
	}
	a, n := Load(root)
	defer a.Close()
	if n != 1 || a.atlas[farm.Chicken] == nil {
		t.Fatalf("got %d sheets; expect chicken only", n)
	}
	dst := ebiten.NewImage(32, 32)
	defer dst.Deallocate()
	for _, k := range []int{-1, 0, farm.Duck, farm.Cow, farm.Sheep, farm.Bee, farm.Bee + 1} {
		if a.Draw(dst, k, 12, 12, 1, .2, 0, true, 0, false) {
			t.Fatalf("unavailable %d did not fall back", k)
		}
	}
	empty, n := Load("")
	if n != 0 || empty.Draw(dst, farm.Chicken, 12, 12, 1, .2, 0, true, 0, false) {
		t.Fatal("disabled assets drew a sprite")
	}
	empty.Close()
	a.Close()
	if a.Draw(dst, farm.Chicken, 12, 12, 1, .2, 0, true, 0, false) {
		t.Fatal("closed atlas still drawable")
	}
}

func TestExplicitLocalAnimals(t *testing.T) {
	path := os.Getenv("COZY_ANIMALS_VERIFY_ROOT")
	if path == "" {
		t.Skip("explicit owner-installed art only")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	frames := 0
	for species := farm.Chicken; species <= farm.Bee; species++ {
		if readSpecies(root, species) == nil {
			t.Fatal("species missing or invalid", species)
		}
		frames += len(framesFor(species))
	}
	t.Logf("five local sheets validated: %d mapped nonempty frames, no pixels exported", frames)
}

type probe struct {
	a    *Art
	t    *testing.T
	done bool
}

func (g *probe) Layout(int, int) (int, int) { return 128, 128 }
func (g *probe) Update() error {
	if g.done {
		return ebiten.Termination
	}
	return nil
}

func (g *probe) Draw(_ *ebiten.Image) {
	if g.done {
		return
	}
	g.done = true
	dst := ebiten.NewImage(128, 128)
	defer dst.Deallocate()
	const worldX, worldY, zoom = 60, 70, 2
	for _, p := range poses {
		dst.Clear()
		if !g.a.Draw(dst, p.species, worldX, worldY, zoom, p.t, p.index, p.day, p.shelter, false) {
			g.t.Error("no art", p.name)
			continue
		}
		const translatedY = worldY - 2*zoom
		x := worldX + 3*zoom
		if p.flip {
			x = worldX - 4*zoom // Flipped pixel interval [-4,-3).
		}
		want := markColor(p.species, frame{p.row, p.col})
		for dy := 0; dy < zoom; dy++ {
			for dx := 0; dx < zoom; dx++ {
				if got := dst.At(x+dx, translatedY+dy); got != want {
					g.t.Errorf("%s wrong anchor, frame, mirror, or scale at (%d,%d): %v / %v", p.name, x+dx, translatedY+dy, got, want)
				}
			}
		}
		if dst.At(x-1, translatedY) != (color.RGBA{}) || dst.At(x+zoom, translatedY) != (color.RGBA{}) {
			g.t.Error("interpolated outside marker", p.name)
		}
	}
	// The new world path must use the supplied heading in the genuine
	// renderer, with the same foot anchor for mirrored and native vertical rows.
	for _, p := range motionCases {
		dst.Clear()
		m := Motion{Facing: p.heading, Side: p.side, Moving: p.moving}
		if !g.a.DrawMotion(dst, p.species, worldX, worldY, zoom, .2, 0, m, p.shelter, false) {
			g.t.Fatal("motion art not drawn", p)
		}
		x := worldX + 3*zoom
		if p.flip {
			x = worldX - 4*zoom
		}
		y := worldY - 2*zoom
		col := 0
		if p.moving {
			col = 1
		}
		expect := markColor(p.species, frame{p.row, col})
		for dy := range zoom {
			for dx := range zoom {
				if got := dst.At(x+dx, y+dy); got != expect {
					g.t.Fatalf("motion wrong actual source/position %v pixel %v want %v", p, got, expect)
				}
			}
		}
		if dst.At(x-1, y) != (color.RGBA{}) || dst.At(x+zoom, y) != (color.RGBA{}) {
			g.t.Fatal("motion frame clipped or filtered", p)
		}
	}
	dst.Clear()
	if g.a.Draw(dst, farm.Bee, worldX, worldY, zoom, 1, 0, true, 0, true) ||
		g.a.Draw(dst, farm.Cow, worldX, worldY, zoom, 1, 0, true, 0, true) ||
		dst.At(worldX+6, worldY-4) != (color.RGBA{}) {
		g.t.Error("contrast must return unmodified fallback")
	}
}

func TestSyntheticNativeAnimals(t *testing.T) {
	if os.Getenv("COZY_ANIMALS_RENDER_TEST") != "1" {
		t.Skip("opt-in off-screen native GPU")
	}
	root := t.TempDir()
	for k := farm.Chicken; k <= farm.Bee; k++ {
		writeFixture(t, root, k, 0)
	}
	a, n := Load(root)
	defer a.Close()
	if n != 5 {
		t.Fatal(n)
	}
	g := probe{a: a, t: t}
	ebiten.SetWindowPosition(-18000, -18000)
	ebiten.SetWindowSize(128, 128)
	ebiten.SetRunnableOnUnfocused(true)
	if err := ebiten.RunGameWithOptions(&g, &ebiten.RunGameOptions{InitUnfocused: true, SkipTaskbar: true}); err != nil {
		t.Fatal(err)
	}
	if !g.done {
		t.Fatal("no native draw")
	}
}
