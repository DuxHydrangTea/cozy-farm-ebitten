package desktop

import (
	"testing"

	"cozyfarm.local/golang/internal/activities"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

func rosterFixture(t *testing.T) *Game {
	t.Helper()
	g := &Game{w: 840, h: 600, state: farm.New()}
	g.state.Player = world.PenPos(farm.Chicken)
	g.state.Level = 2
	g.state.Animals[0] = farm.Animal{Kind: farm.Chicken, Progress: 1}
	g.state.Animals[3] = farm.Animal{Kind: farm.Chicken, Feed: 40, Progress: .25}
	g.state.Animals[5] = farm.Animal{Kind: farm.Chicken}
	g.state.Animals[9] = farm.Animal{Kind: farm.Duck}
	_ = g.step(input{slot: -1, openCare: true})
	_ = g.step(input{slot: -1, openRehome: true})
	if g.menu != rehomePanel {
		t.Fatal("could not open from Care")
	}
	return g
}
func rosterEdge(g *Game, i input) { _ = g.step(input{slot: -1}); g.rehomePaint(); _ = g.step(i) }
func rosterClick(g *Game, press, release int) {
	_ = g.step(input{slot: -1})
	g.rehomePaint()
	a, b := g.rehomeRect(press), g.rehomeRect(release)
	_ = g.step(input{slot: -1, mx: a.x + 2, my: a.y + 2, click: true, mouseHold: true})
	_ = g.step(input{slot: -1, mx: b.x + 2, my: b.y + 2, release: true})
}
func TestRehomeKeyboardIdleOnlyAndOneSpace(t *testing.T) {
	g := rosterFixture(t)
	before := g.state
	rosterEdge(g, input{slot: -1, ok: true})
	if g.rehome.token.Armed() || g.rehome.feedback != activities.RehomeReadyProduct || g.state != before {
		t.Fatal("ready mishandled")
	}
	rosterEdge(g, input{slot: -1, ok: true, down: true})
	if g.rehome.token.Armed() || g.rehome.cursor != 1 {
		t.Fatal("nav and confirm on same frame")
	}
	rosterEdge(g, input{slot: -1, ok: true})
	if g.rehome.token.Armed() || g.rehome.feedback != activities.RehomePaidFeed {
		t.Fatal("paid ration")
	}
	rosterEdge(g, input{slot: -1, bagHome: true})
	if g.rehome.cursor != 2 || g.rehome.token.Armed() {
		t.Fatal("find idle")
	}
	rosterEdge(g, input{slot: -1, ok: true})
	if !g.rehome.token.Armed() || g.state != before {
		t.Fatal("preview mutated")
	}
	g.rehomePaint()
	_ = g.step(input{slot: -1, ok: true, confirm: true})
	if g.state != before {
		t.Fatal("held confirm mutated")
	}
	rosterEdge(g, input{slot: -1, ok: true})
	if g.rehome.feedback != activities.RehomeDone || g.state.Animals[5].Kind != 0 || g.state.RosterRevision != before.RosterRevision+1 {
		t.Fatal("not rehomed")
	}
	before.Animals[5] = farm.Animal{}
	before.RosterRevision++
	if g.state != before {
		t.Fatal("unrelated state changed")
	}
	rosterEdge(g, input{slot: -1, back: true})
	if g.menu != care {
		t.Fatal("does not return to Care")
	}
}
func TestRehomePointerNeverConfirmsDifferentButtonOrStale(t *testing.T) {
	g := rosterFixture(t)
	before := g.state
	rosterClick(g, rehomeRow+2, rehomeRow+2)
	rosterClick(g, rehomePreview, rehomePreview)
	if !g.rehome.token.Armed() || g.state != before {
		t.Fatal("first click")
	}
	rosterClick(g, rehomeBack, rehomeConfirm)
	if g.state != before {
		t.Fatal("cancel press over confirm accepted")
	}
	rosterClick(g, rehomeBack, rehomeBack)
	if g.rehome.token.Armed() || g.menu != rehomePanel {
		t.Fatal("cancel leaves roster")
	}
	rosterClick(g, rehomePreview, rehomePreview)
	if !g.rehome.token.Armed() {
		t.Fatal("new preview")
	}
	_ = g.step(input{slot: -1})
	g.rehomePaint()
	target := g.rehomeRect(rehomeConfirm)
	_ = g.step(input{slot: -1, mx: target.x + 2, my: target.y + 2, click: true, mouseHold: true})
	g.state.RosterRevision++
	before = g.state
	_ = g.step(input{slot: -1, mx: target.x + 2, my: target.y + 2, release: true})
	if g.state != before || g.rehome.token.Armed() {
		t.Fatal("identical-looking replacement")
	}
	rosterClick(g, rehomePreview, rehomePreview)
	_ = g.step(input{slot: -1})
	g.rehomePaint()
	_ = g.step(input{slot: -1, mx: target.x + 2, my: target.y + 2, click: true, mouseHold: true})
	g.rehomeClear()
	_ = g.step(input{slot: -1, mx: target.x + 2, my: target.y + 2, release: true})
	if g.state != before || g.menu != rehomePanel {
		t.Fatal("focus discard")
	}
	rosterClick(g, rehomePreview, rehomePreview)
	rosterClick(g, rehomeConfirm, rehomeConfirm)
	if g.state.Animals[5].Kind != 0 {
		t.Fatal("fresh pointer confirmation")
	}
}
func TestRehomeNavigationDoesNotWorkPenOrReachRemote(t *testing.T) {
	g := rosterFixture(t)
	before := g.state
	rosterEdge(g, input{slot: -1, bagRight: true, ok: true})
	if g.rehome.species != farm.Duck || g.rehome.token.Armed() {
		t.Fatal("remote browse")
	}
	rosterEdge(g, input{slot: -1, ok: true})
	if g.rehome.feedback != activities.RehomeRemote || g.state != before {
		t.Fatal("remote denied")
	}
	rosterEdge(g, input{slot: -1, collect: true, ok: true})
	if g.state != before {
		t.Fatal("collect never confirms")
	}
}
