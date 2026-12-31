package ebitenkit

import (
	"strings"
	"testing"
)

func TestDebug(t *testing.T) {
	d := Debug{Enabled: true}
	rate := func() float64 { return 60 }
	d.sample(1, rate, rate)
	for range 29 {
		d.sample(2, rate, rate)
	}
	if d.label != "FPS 60  TPS 60  visible 1" {
		t.Fatal(d.label)
	}
	d.sample(2, rate, rate)
	if !strings.HasSuffix(d.label, "visible 2") {
		t.Fatal(d.label)
	}
	d.Enabled = false
	d.Tick(3)
	d.Draw(nil, nil)
	if d.remaining != 0 {
		t.Fatal("stale")
	}
}

func BenchmarkE12(b *testing.B) {
	d := Debug{Enabled: true}
	for b.Loop() {
		d.Tick(4)
	}
}
