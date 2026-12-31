package ebitenkit

import (
	"image"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

func TestSheet(t *testing.T) {
	s := Sheet{Cell: image.Pt(5, 4), Margin: image.Pt(1, 1), Gap: image.Pt(2, 1)}
	b := image.Rect(3, 4, 17, 15)
	r, ok := s.region(b, 3)
	if !ok || r != image.Rect(11, 10, 16, 14) {
		t.Fatal(r)
	}
	for _, i := range []int{-1, 4} {
		if _, ok := s.region(b, i); ok {
			t.Fatal(i)
		}
	}
	s.Image = ebiten.NewImageWithOptions(b, nil)
	defer s.Image.Deallocate()
	if s.Frame(3).Bounds() != r || s.Frame(4) != nil {
		t.Fatal("subimage")
	}
	c := Clip{Frames: []*ebiten.Image{s.Frame(0), s.Frame(1)}, TicksPerFrame: 2}
	for i, v := range []int{0, 0, 1, 1, 1} {
		if c.Current() != c.Frames[v] || c.Done() != (i == 4) {
			t.Fatal(i)
		}
		c.Tick()
	}
	c.Reset()
	c.Loop = true
	c.Paused = true
	c.Tick()
	c.Paused = false
	for range 4 {
		c.Tick()
	}
	if c.index != 0 || c.elapsed != 0 || c.Done() {
		t.Fatal(c)
	}
}

func BenchmarkE04(b *testing.B) {
	c := Clip{Frames: make([]*ebiten.Image, 8), TicksPerFrame: 4, Loop: true}
	for b.Loop() {
		c.Tick()
		c.Current()
	}
}
