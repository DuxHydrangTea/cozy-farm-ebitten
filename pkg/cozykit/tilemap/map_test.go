package tilemap

import (
	"image"
	"testing"
)

func TestMap(t *testing.T) {
	r := image.Rect(-3, -2, 4, 4)
	m, err := New(sampleSet(), r, 16, 4, "base", "top")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = New(sampleSet(), r, 16, 4, "a", "a"); err == nil {
		t.Fatal("duplicate")
	}
	p := r.Min
	l := m.Layer("top")
	if m.Layers()[1] != l || l.Put(r.Max, 1) == nil || l.Put(p, 3) == nil || l.Put(p, 2) != nil || !m.Solid(p) || m.Layer("base").At(p) != 0 {
		t.Fatal("layers")
	}
	if l.Put(p, 2) != nil || l.Version(image.Point{}) != 1 || l.Put(p, 0) != nil || m.Solid(p) {
		t.Fatal("reset")
	}
	if m.ChunkBounds(image.Pt(1, 1)) != image.Rect(1, 2, 4, 4) {
		t.Fatal("edge")
	}
}

func BenchmarkE14(b *testing.B) {
	m, _ := New(sampleSet(), image.Rect(0, 0, 256, 256), 16, 16, "base", "top")
	p := image.Pt(32, 41)
	_ = m.Layer("top").Put(p, 2)
	for b.Loop() {
		m.Solid(p)
	}
}
