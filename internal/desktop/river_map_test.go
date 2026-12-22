package desktop

import (
	"encoding/json"
	"testing"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverMapSamplesActualTerrain(t *testing.T) {
	pix := riverMapPixels()
	if len(pix) != 4*r.Size {
		t.Fatal("unexpected map pixel count", len(pix))
	}
	var counts [len(riverMapPalette)]int
	for i := 0; i < r.Size; i++ {
		kind := r.Land(r.From(i))
		counts[kind]++
		if kind == r.Grass {
			continue // The grass shade is stable, but varies by cell.
		}
		c := riverMapPalette[kind]
		off := i * 4
		if pix[off] != c.R || pix[off+1] != c.G || pix[off+2] != c.B || pix[off+3] != c.A {
			t.Fatalf("map terrain differs at %+v", r.From(i))
		}
	}
	for kind, n := range counts {
		if n <= 0 {
			t.Fatalf("terrain %d missing from map coverage", kind)
		}
	}
	if a, b := riverMapPoint(world.Vec{X: -100, Y: -100}); a <= float64(riverMapArea.x) || b <= float64(riverMapArea.y) {
		t.Fatal("map point escaped frame")
	}
}

func TestRiverMapUsesCurrentLandmarksAndDoesNotMutateSave(t *testing.T) {
	g := farmCheckGame()
	g.guideOpen = true
	g.held = 4
	g.velocity = world.Vec{X: 1}
	var in riverInput
	b := box{1050, 204, 155, 40}
	g.routeMouse(&in, b.x+7, b.y+7, true, true, false)
	if _, cmd := g.routeMouse(&in, b.x+7, b.y+7, false, false, true); cmd != rhMap || in.use {
		t.Fatal("map activation leaked to world", cmd)
	}
	before, err := json.Marshal(g.s)
	if err != nil {
		t.Fatal(err)
	}
	g.showRiverMap()
	if !g.mapOpen || g.riverGuideVisible() || g.velocity != (world.Vec{}) || g.held != 0 {
		t.Fatal("map did not own movement and guide")
	}
	after, err := json.Marshal(g.s)
	if err != nil || string(before) != string(after) {
		t.Fatal("view-only map mutated farm")
	}
	first := riverMapMarkers(g.s)
	g.s.Objects[0].Foot = g.s.Objects[0].Foot.Add(1, 1)
	second := riverMapMarkers(g.s)
	if len(first) != 5 || len(second) != 5 || first[0].name != "Nhà / giỏ giao hàng" || second[0].pos != g.s.Objects[0].Anchor() || first[0].pos == second[0].pos {
		t.Fatal("map did not use moved world landmark", first, second)
	}
}
