package fieldart

import "testing"

func TestFallowCoverage(t *testing.T) {
	b := fallowBeds()
	n := 0
	for id, kind := range b {
		if kind == 0 {
			continue
		}
		n++
		m := b.Mask(id, 1)
		if _, ok := Frame(m); !ok || m&15 == 0 {
			t.Fatalf("bad fallow tile %d mask %d", id, m)
		}
	}
	if n < len(b)/4 || n > len(b)*2/3 {
		t.Fatalf("expected mixed grass and soil, got %d soil cells", n)
	}
	if b != fallowBeds() || (*Art)(nil).DrawFallow(nil) {
		t.Fatal("unstable layout or unavailable fallback")
	}
}
