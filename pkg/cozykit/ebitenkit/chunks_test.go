package ebitenkit

import (
	"image"
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/camera"
	"cozyfarm.local/golang/pkg/cozykit/tilemap"
	"github.com/hajimehoshi/ebiten/v2"
)

func chunkFixture(t testing.TB) *Chunks {
	s, _ := tilemap.NewSet([]tilemap.Tile{{ID: 1, Name: "sample"}})
	m, _ := tilemap.New(s, image.Rect(-1, -1, 7, 3), 4, 4, "bottom", "top")
	atlas := ebiten.NewImage(4, 4)
	t.Cleanup(atlas.Deallocate)
	c, err := NewChunks(m, Sheet{Image: atlas, Cell: image.Pt(4, 4)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Clear)
	return c
}
func TestChunks(t *testing.T) {
	c := chunkFixture(t)
	dst := ebiten.NewImage(32, 16)
	defer dst.Deallocate()
	cam := camera.Transform{Zoom: 1}
	draw := func() int { return c.Draw(dst, cam, image.Rect(-4, -4, 28, 12), 0) }
	l := c.layers[0]
	p := image.Pt(3, 1)
	if draw() != 4 || draw() != 0 || l.Put(p, 1) != nil || draw() != 1 || l.Put(p, 1) != nil || draw() != 0 || l.Put(p, 0) != nil || draw() != 1 {
		t.Fatal("cache")
	}
	c.Draw(dst, cam, image.Rect(0, 0, 12, 12), 0)
	if len(c.cache) != 2 {
		t.Fatal(len(c.cache))
	}
	c.Clear()
	if draw() != 4 {
		t.Fatal("clear")
	}
}
func BenchmarkE16(b *testing.B) {
	c := chunkFixture(b)
	k := chunkKey{c.layers[0], image.Point{}}
	c.prepare(k)
	for b.Loop() {
		c.prepare(k)
	}
}
