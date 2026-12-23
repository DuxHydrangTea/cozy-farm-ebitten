package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"image"
	"image/color"
	"math"
	"testing"
)

func TestFootBrushSoleOnlyAndEasedReturn(t *testing.T) {
	s := r.New()
	var tr riverFootTrail
	b := rc.Active().Terrain.FootBrush
	sole := rc.Active().Terrain.PlayerSole
	for i := 0; i < 9; i++ {
		tr.advance(s)
		tr.walk(s, world.Vec{X: float64(i), Y: 14}, world.Vec{X: float64(i + 1), Y: 14})
	}
	peek := func(x, y int) float64 { return tr.displacement(x, y, b.Grass, sole) }
	if peek(14, 14) <= 0 || peek(14, 28) != 0 || peek(30, 14) != 0 {
		t.Fatalf("wrong root geometry %v %v", peek(14, 14), peek(14, 28))
	}
	for range 30 {
		tr.advance(s)
		tr.walk(s, world.Vec{X: 9, Y: 14}, world.Vec{X: 9, Y: 14})
	}
	if peek(14, 14) != 0 {
		t.Fatal("stationary plant never settled")
	}
	for range 4 {
		tr.advance(s)
		tr.walk(s, world.Vec{X: 18, Y: 14}, world.Vec{X: 16, Y: 14})
	}
	if peek(14, 14) >= 0 {
		t.Fatal("reverse traversal must bend left")
	}
	tr.advance(r.New())
	if tr.n != 0 {
		t.Fatal("cross-save trail")
	}
}
func TestFootBrushSparseSweepBoundedAndNoTeleport(t *testing.T) {
	if footHit(world.Vec{X: 0, Y: 0}, world.Vec{X: 10, Y: 10}, 0, 8, 2, 10) {
		t.Fatal("diagonal bounding-box false positive")
	}
	if !footHit(world.Vec{X: 0, Y: 0}, world.Vec{X: 10, Y: 10}, 3, 3, 5, 5) {
		t.Fatal("swept contact missed")
	}
	s := r.New()
	var tr riverFootTrail
	for i := 0; i < 250; i++ {
		tr.advance(s)
		tr.walk(s, world.Vec{X: float64(i)}, world.Vec{X: float64(i + 1)})
	}
	if tr.n != len(tr.log) {
		t.Fatal(tr.n)
	}
	tr.walk(s, world.Vec{X: 250}, world.Vec{X: 590})
	if tr.n != 0 {
		t.Fatal("teleport generated trail")
	}
	tr.quiet = true
	tr.walk(s, world.Vec{}, world.Vec{X: 1})
	if tr.n != 0 {
		t.Fatal("reduced setting generated trail")
	}
}
func TestFootBrushSourceRegistration(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 32, 16))
	for y := 2; y <= 10; y++ {
		im.Set(22, y, color.White)
	}
	im.Set(0, 0, color.White)
	q, ok := measureBrush(im, image.Rect(16, 0, 32, 16))
	if !ok || q != (brushShape{6, 2, 10}) {
		t.Fatal(q, ok)
	}
}
func TestFootBrushStagesAndNonGameClock(t *testing.T) {
	s := r.New()
	g := riverGame{s: s}
	p := r.At(55, 70)
	v := p.Center()
	v.Y += 4
	for i := 0; i < 4; i++ {
		g.footBrush.advance(s)
		g.footBrush.walk(s, world.Vec{X: v.X - 10 + float64(i*2), Y: v.Y}, world.Vec{X: v.X - 8 + float64(i*2), Y: v.Y})
	}
	young := math.Abs(g.cropBrush(p, r.Plot{Crop: r.CropWheat, Growth: 0.1}))
	mature := math.Abs(g.cropBrush(p, r.Plot{Crop: r.CropWheat, Growth: 1}))
	if young <= 0 || mature <= young || g.cropBrush(p, r.Plot{Crop: r.CropApple, Growth: 1}) != 0 {
		t.Fatalf("young %f mature %f", young, mature)
	}
	min := s.Minutes
	for range 28 {
		g.footBrush.advance(s)
	}
	if s.Minutes != min || g.cropBrush(p, r.Plot{Crop: r.CropWheat, Growth: 1}) != 0 {
		t.Fatal("paused game clock must not freeze recovery")
	}
}
