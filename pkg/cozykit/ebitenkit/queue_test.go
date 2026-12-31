package ebitenkit

import (
	"image"
	"testing"
)

func TestQueue(t *testing.T) {
	var q Queue
	r := image.Rect(0, 0, 8, 8)
	q.Reset(r)
	var a, b, c, d Sprite
	q.Add(&a, 1, 2, r)
	q.Add(&b, 0, 9, r)
	q.Add(&c, 1, 1, r)
	q.Add(&d, 1, 1, r.Add(image.Pt(-7, 0)))
	q.Add(&a, 0, 1, r.Add(image.Pt(8, 0)))
	q.order()
	if q.Len() != 4 {
		t.Fatal(q.Len())
	}
	for i, want := range []*Sprite{&b, &c, &d, &a} {
		if q.items[i].s != want {
			t.Fatal(i)
		}
	}
	q.Reset(r)
	if q.Len() != 0 || q.items[:1][0].s != nil {
		t.Fatal("reset")
	}
}

func BenchmarkE07(b *testing.B) {
	var q Queue
	var s Sprite
	r := image.Rect(0, 0, 128, 16)
	q.items = make([]item, 0, 128)
	for b.Loop() {
		q.Reset(r)
		for i := range 256 {
			q.Add(&s, 0, float64(i%17), image.Rect(i, 0, i+1, 1))
		}
		q.order()
	}
}
