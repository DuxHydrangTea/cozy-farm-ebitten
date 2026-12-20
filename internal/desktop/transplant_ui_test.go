package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	"testing"
)

func transCabin(t *testing.T) *Game {
	g := &Game{state: farm.New(), w: 840, h: 600}
	g.state.Level = 2
	g.state.Player = g.state.PlotPos(1)
	g.state.Plots[1] = farm.Plot{Crop: farm.CropBerry, Growth: .62, Fertilized: true}
	g.openNavigation(true)
	g.navView.board = nav.Board{Filter: nav.All, Plot: 1}
	g.navView.wait = false
	g.navView.painted = true
	return g
}
func TestTransplantNormalAcceptedStepNeedsExplicitChoiceAndFreshEdge(t *testing.T) {
	g := transCabin(t)
	old := g.state
	g.navView.guide.Mark = nav.Marker{Target: farm.Target{Kind: "plot", Index: 1}, Crop: farm.CropBerry}
	step := func(i input) { i.slot = -1; g.step(i) }
	step(input{transplant: true, ok: true})
	if !g.navView.transplant.Active || g.state != old {
		t.Fatal("open committed")
	}
	step(input{bagRight: true, ok: true, confirm: true})
	if g.navView.transplant.To != -1 {
		t.Fatal("held chord selected")
	}
	step(input{})
	step(input{bagRight: true, ok: true})
	if g.navView.transplant.To != 2 || g.state != old {
		t.Fatal("navigation did not win over commit")
	}
	step(input{})
	step(input{ok: true})
	want := old
	want.Plots[2], want.Plots[1] = want.Plots[1], farm.Plot{}
	if g.state != want || g.navView.board.Plot != 2 || g.navView.guide.Mark.Target.Kind != "" {
		t.Fatal("wrong transfer")
	}
	step(input{ok: true, confirm: true})
	if g.state != want {
		t.Fatal("duplicate")
	}
}
func TestTransplantMouseAndResizeDoNotMoveUntilReview(t *testing.T) {
	g := transCabin(t)
	base := g.state
	press := func(b box) { g.step(input{slot: -1, click: true, mouseHold: true, mx: b.x + 5, my: b.y + 3}) }
	rel := func(b box) { g.step(input{slot: -1, release: true, mx: b.x + 5, my: b.y + 3}) }
	a := g.transBox(1)
	press(a)
	rel(a)
	g.step(input{slot: -1})
	b := g.navBox(navPlots + 2)
	press(b)
	rel(b)
	if g.navView.transplant.To != 2 || g.state != base {
		t.Fatal("pick did not preserve farm")
	}
	press(g.transBox(3))
	g.navCancelPointer()
	rel(g.transBox(3))
	if g.state != base || g.navView.transplant.Active {
		t.Fatal("resize/cancel committed or stayed armed")
	}
}
