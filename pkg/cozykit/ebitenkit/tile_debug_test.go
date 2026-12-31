package ebitenkit

import (
	"image"
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/camera"
	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"github.com/hajimehoshi/ebiten/v2"
)

func TestTileDebug(t *testing.T) {
	c := chunkFixture(t)
	p := image.Pt(1, 1)
	if _, ok := c.Inspect("bad", p); ok {
		t.Fatal("unknown")
	}
	if err := c.layers[0].Put(p, 1); err != nil {
		t.Fatal(err)
	}
	info, _ := c.Inspect("bottom", p)
	if !info.Dirty || info.ID != 1 {
		t.Fatal(info)
	}
	dst := ebiten.NewImage(32, 32)
	defer dst.Deallocate()
	cam := camera.Transform{Zoom: 2, Offset: geometry.Vec2{X: 2, Y: 1}}
	view := image.Rect(0, 0, 12, 12)
	c.Draw(dst, cam, view, 0)
	seen := 0
	c.DrawDebug(dst, cam, view, "bottom", TileDebug{Grid: true, Chunks: true, IDs: true, Masks: true, Label: func(_ *ebiten.Image, text string, x, y int) {
		seen++
		if text != "1 #0" || x != 10 || y != 9 {
			t.Fatal(text, x, y)
		}
	}})
	info, _ = c.Inspect("bottom", p)
	if seen != 1 || info.Dirty || !info.Rebuilt || c.Draw(dst, cam, view, 1) != 0 {
		t.Fatal(info)
	}
	info, _ = c.Inspect("bottom", p)
	if info.Rebuilt {
		t.Fatal(info)
	}
	if err := c.layers[0].Put(p, 0); err != nil {
		t.Fatal(err)
	}
	info, _ = c.Inspect("bottom", p)
	if !info.Dirty {
		t.Fatal(info)
	}
}
func BenchmarkE19(b *testing.B) {
	c := chunkFixture(b)
	p := image.Pt(1, 1)
	_ = c.layers[0].Put(p, 1)
	c.prepare(chunkKey{c.layers[0], c.world.Chunk(p)})
	for b.Loop() {
		c.Inspect("bottom", p)
	}
}
