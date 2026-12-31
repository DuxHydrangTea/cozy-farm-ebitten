package ebitenkit

import (
	"image"
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/camera"
	"cozyfarm.local/golang/pkg/cozykit/tilemap"
	"github.com/hajimehoshi/ebiten/v2"
)

func TestAnimatedChunk(t *testing.T) {
	s, _ := tilemap.NewSet([]tilemap.Tile{{ID: 1, Name: "a", Animation: []int{0, 1}, TicksPerFrame: 1}})
	m, _ := tilemap.New(s, image.Rect(0, 0, 2, 1), 4, 2, "a")
	l := m.Layer("a")
	p := image.Point{}
	if err := l.Put(p, 1); err != nil {
		t.Fatal(err)
	}
	atlas := ebiten.NewImage(8, 4)
	defer atlas.Deallocate()
	c, err := NewChunks(m, Sheet{Image: atlas, Cell: image.Pt(4, 4)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Clear()
	dst := ebiten.NewImage(8, 4)
	defer dst.Deallocate()
	for i := range 5 {
		n := c.Draw(dst, camera.Transform{Zoom: 1}, dst.Bounds(), uint64(i))
		if (n != 0) != (i == 0) {
			t.Fatal(n)
		}
	}
	v := c.cache[chunkKey{l, p}]
	if v.img != nil || len(v.animated) != 1 {
		t.Fatal("baked animation")
	}
	if l.Put(p, 0) != nil || c.Draw(dst, camera.Transform{Zoom: 1}, dst.Bounds(), 6) != 1 || len(v.animated) != 0 {
		t.Fatal("stale frame")
	}
}
