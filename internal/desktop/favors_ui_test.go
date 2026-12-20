package desktop

import (
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/quests"
	"cozyfarm.local/golang/internal/studio"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
)

func beginFavor(t *testing.T, npc int) *Game {
	t.Helper()
	g := &Game{w: 840, h: 600, state: farm.New()}
	g.state.Day = 2
	g.state.Clock = 140
	g.state.Area = farm.Town
	p := town.Positions(g.state.Day, g.state.Clock)[npc]
	g.state.Player = world.Vec{X: p.X, Y: p.Y + 20}
	g.state.Quests.Refresh(g.state.Day, g.state.Level)
	if err := g.step(input{slot: -1, interact: true}); err != nil || g.menu != neighbor || g.questsView.npc != npc {
		t.Fatal("did not reach live neighbor", npc, err, g.menu)
	}
	return g
}
func favorEdge(g *Game, i input) { g.questPaint(); g.favorPaint(); _ = g.step(i) }
func favorClick(g *Game, press, release int) {
	g.questPaint()
	g.favorPaint()
	layout := questBoxes(g.w)
	a, b := g.favorBox(layout, press), g.favorBox(layout, release)
	_ = g.step(input{slot: -1, mx: a.x + 5, my: a.y + 5, click: true, mouseHold: true})
	_ = g.step(input{slot: -1, mx: b.x + 5, my: b.y + 5, release: true})
}
func TestFavorNormalAcceptTrackAndStudioLiveSubject(t *testing.T) {
	g := beginFavor(t, 0)
	offer := g.state.Quests[0][0]
	g.state.Inv[offer.Item] = offer.Qty
	favorEdge(g, input{slot: -1, ok: true})
	if g.state.Quests[0][0].Status != quests.Active || g.trackedSubject() != -1 {
		t.Fatal("accept path")
	}
	saved := g.state
	favorEdge(g, input{slot: -1, trackFavor: true, ok: true})
	if g.trackedSubject() != 0 || g.state != saved {
		t.Fatal("P+accept should only track")
	}
	if p, _, ok := g.navView.guide.Pin.Target(&g.state); !ok || p != town.Positions(g.state.Day, g.state.Clock)[0] {
		t.Fatal("not dynamic NPC pin", p)
	}
	_ = g.step(input{slot: -1, back: true})
	_ = g.step(input{slot: -1, studio: studioKeys{open: true}})
	if g.menu != studioPanel {
		t.Fatal("normal Studio route")
	}
	for i := 0; i < 3; i++ {
		_ = g.step(input{slot: -1, studio: studioKeys{anchor: true}})
	}
	if g.photo.view.Anchor != 2 {
		t.Fatal("anchor cycle", g.photo.view.Anchor)
	}
	exact := studio.Subjects(&g.state, g.trackedSubject())[2]
	if exact.EN != "Mira" || g.photo.view.Camera.Target.X != exact.Point.X {
		t.Fatal("Studio did not choose tracked live Mira", exact, g.photo.view.Camera)
	}
	if g.state != saved {
		t.Fatal("Camera or tracking changed game state")
	}
	// A normal Map pin to the same person supersedes the order, but stays pinned.
	g.navView.guide.SetPin(nav.Pin{Place: nav.Mira})
	g.favorSync()
	if g.trackedSubject() != -1 || g.navView.guide.Pin.Place != nav.Mira || g.favor.ref.Set {
		t.Fatal("would clear or use a different pin")
	}
}
func TestStoriesIgnoreRetargetAndStockAndReturnSameRow(t *testing.T) {
	g := beginFavor(t, 0)
	favorEdge(g, input{slot: 1})
	saved := g.state
	favorEdge(g, input{slot: -1, openStories: true, ok: true})
	if !g.favor.story || saved != g.state {
		t.Fatal("story entry touched order")
	}
	for _, i := range []input{{slot: 0, ok: true}, {slot: -1, trackFavor: true, interact: true}, {slot: -1, up: true}, {slot: -1, ok: true}} {
		favorEdge(g, i)
	}
	if saved != g.state || g.questsView.row != 1 || g.favor.ref.Set {
		t.Fatal("Stories touched selection or progress")
	}
	favorClick(g, favorStory, favorStory)
	if g.favor.story || g.questsView.row != 1 {
		t.Fatal("did not return to same order row")
	}
	favorEdge(g, input{slot: -1, ok: true})
	if g.state.Quests[0][1].Status != quests.Active {
		t.Fatal("same request no longer accepts")
	}
}
func TestFavorMouseQuoteGuardsAndClearsAfterDelivery(t *testing.T) {
	g := beginFavor(t, 0)
	favorEdge(g, input{slot: -1, ok: true})
	favorClick(g, favorOne, favorTwo)
	if g.favor.ref.Set {
		t.Fatal("cross row release")
	}
	a := g.favorBox(questBoxes(g.w), favorOne)
	g.questPaint()
	g.favorPaint()
	_ = g.step(input{slot: -1, mx: a.x + 1, my: a.y + 1, click: true, mouseHold: true})
	g.state.Quests[0][0].Reward++
	_ = g.step(input{slot: -1, mx: a.x + 1, my: a.y + 1, release: true})
	if g.favor.ref.Set {
		t.Fatal("old mouse quote kept tracking despite changed terms")
	}
	favorClick(g, favorOne, favorOne)
	if g.trackedSubject() != 0 {
		t.Fatal("fresh pointer failed")
	}
	ref := g.state.Quests[0][0]
	g.state.Inv[ref.Item] = ref.Qty
	favorEdge(g, input{slot: -1, ok: true})
	if g.state.Quests[0][0].Status != quests.Complete || g.trackedSubject() != -1 {
		t.Fatal("delivery left photo subject")
	}
	g.favorSync()
	if g.navView.guide.Pin.Place != nav.NoPin || g.favor.ref.Set {
		t.Fatal("own invalid pin not cleared")
	}
}
func TestFavorGuideNotChestClaimAndSmokeLayout(t *testing.T) {
	g := beginFavor(t, 0)
	favorEdge(g, input{slot: -1, ok: true})
	favorEdge(g, input{slot: -1, trackFavor: true})
	r := g.state.Quests[0][0]
	g.state.Stash[r.Item] = r.Qty
	g.state.Area = farm.Farm
	v, ok := g.favorView()
	if !ok || g.trackedSubject() != -1 || v.Destination != world.GateFarm || !strings.Contains(g.favorLine(v), "farm chest") {
		t.Fatal(v)
	}
	for _, story := range []bool{false, true} {
		p := &Game{w: 840, h: 600, state: farm.New()}
		if e := p.setupFavorSmoke(story); e != nil {
			t.Fatal(e)
		}
		for _, id := range []int{favorOne, favorTwo, favorStory} {
			r := p.favorBox(questBoxes(p.w), id)
			if r.x < 0 || r.y < 0 || r.x+r.w > 840 || r.y+r.h > 600 {
				t.Fatal(r)
			}
		}
	}
}
