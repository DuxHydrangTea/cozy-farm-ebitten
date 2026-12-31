//go:build cozydev && !js

package desktop

import (
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	d "cozyfarm.local/golang/pkg/cozykit/diagnostics"
)

func TestDevWorld(t *testing.T) {
	s := r.New()
	p := r.StarterPosition()
	f := r.Plot{Planted: true, Growth: .4, Moist: .9}
	s.Fields[p.ID()] = f
	var w d.WorldInfo
	inspectCell(&w, s, p)
	if !w.Planted || w.Growth != .4 || w.Moist != .9 || s.Fields[p.ID()] != f {
		t.Fatal(w)
	}
	w = d.WorldInfo{}
	inspectCell(&w, s, s.Objects[0].Foot)
	if !w.Object {
		t.Fatal(w)
	}
}

func BenchmarkE24(b *testing.B) {
	s := r.New()
	p := r.StarterPosition()
	for b.Loop() {
		var w d.WorldInfo
		inspectCell(&w, s, p)
	}
}
