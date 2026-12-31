package diagnostics

import (
	"testing"
	"time"
)

func TestProfile(t *testing.T) {
	var p Profiler
	for i := 1; i <= 121; i++ {
		p.Update.Add(time.Duration(i) * time.Microsecond)
	}
	v := p.Sample(60, 59, 17)
	if v.Update != (Cost{120, 61, 115, 121}) || v.Draw.Samples != 0 || v.TPS != 59 || v.GPUImages != 17 {
		t.Fatal(v)
	}
}

func BenchmarkE22(b *testing.B) {
	var w Window
	for b.Loop() {
		w.Add(3 * time.Millisecond)
	}
}
