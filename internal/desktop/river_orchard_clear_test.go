package desktop

import (
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverOrchardClearWarnsCancelsAndExpires(t *testing.T) {
	g := farmCheckGame()
	g.tool, g.dir = r.Clear, r.At(0, 1)
	g.s.Player = r.StarterPosition().Center()
	p := r.At(59, 94)
	g.s.Fields[p.ID()] = r.Plot{Planted: true, Crop: r.CropApple, Growth: .8}
	step := func(in riverInput) {
		t.Helper()
		if err := g.stepRiver(in, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	use := riverInput{use: true}
	step(use)
	if !g.orchardClear.active || !g.s.Fields[p.ID()].Planted || g.swing != nil || !strings.Contains(g.msg, "bỏ cả gốc") {
		t.Fatal("first action must warn without cutting", g.msg)
	}
	step(riverInput{cancel: true})
	if g.orchardClear.active || !g.s.Fields[p.ID()].Planted {
		t.Fatal("cancellation discarded tree or kept the confirmation")
	}
	step(use)
	g.frame = g.orchardClear.expires
	step(use)
	if !g.orchardClear.active || g.swing != nil || !g.s.Fields[p.ID()].Planted {
		t.Fatal("expired confirmation accepted")
	}
	step(use)
	if g.swing == nil || g.orchardClear.active {
		t.Fatal("repeat on the same tree did not start safe tool action")
	}
	for range poseTicks {
		step(riverInput{})
	}
	if _, stillPlanted := g.s.Fields[p.ID()]; stillPlanted {
		t.Fatal("tool did not clear after manual confirmation")
	}
}

func TestRiverOrchardClearDoesNotAffectOrdinaryPlots(t *testing.T) {
	g := farmCheckGame()
	g.tool, g.dir = r.Clear, r.At(0, 1)
	g.s.Player = r.StarterPosition().Center()
	p := r.At(59, 94)
	g.s.Fields[p.ID()] = r.Plot{Moist: 80}
	if err := g.stepRiver(riverInput{use: true}, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if g.swing == nil || g.orchardClear.active {
		t.Fatal("empty plot should still clear from one action")
	}
	for range poseTicks {
		if err := g.stepRiver(riverInput{}, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, exists := g.s.Fields[p.ID()]; exists {
		t.Fatal("one ordinary action did not clear its empty plot")
	}
}
