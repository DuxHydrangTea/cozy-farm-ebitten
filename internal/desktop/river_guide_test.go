package desktop

import (
	"encoding/json"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverGuideRespondsToFarmAndDawn(t *testing.T) {
	g := farmCheckGame()
	g.guideOpen = true
	s := g.s
	s.DebugGrowth = 120
	assertPhase := func(want riverGuidePhase) {
		t.Helper()
		if got := g.guideCue(); got.phase != want {
			t.Fatalf("guide phase %+v, want %v", got, want)
		}
	}
	assertPhase(guideSow)
	p := r.At(59, 94)
	g.tool, g.aim, g.dir = r.Sow, p, r.At(0, 1)
	g.applyTool(0)
	assertPhase(guideWater)
	// A failed water action (empty can) must not advance the card.
	g.tool, s.Can = r.Pour, 0
	g.applyTool(0)
	assertPhase(guideWater)
	if got := g.guideCue().title; got != "Châm nước vào bình" {
		t.Fatal("no refill hint", got)
	}
	s.Can = s.Capacity()
	g.applyTool(0)
	assertPhase(guideGrow)
	if err := qaGrow(s, p, 1); err != nil {
		t.Fatal(err)
	}
	assertPhase(guideReap)
	g.tool = r.Reap
	g.applyTool(0)
	assertPhase(guideShip)
	g.openFarmPanel(farmShipping, -1)
	if g.riverGuideVisible() {
		t.Fatal("starter card visible over shipping modal")
	}
	for i, item := range g.farmPouch() {
		if item == r.ProduceItem(r.CropWheat) {
			farmClick(t, g, fCell+i)
		}
	}
	farmClick(t, g, fAct)
	assertPhase(guideDawn)
	farmClick(t, g, fAct+2)
	assertPhase(guideShip)
	farmClick(t, g, fAct)
	farmClick(t, g, fClose)
	before := s.Coins
	dawn := s.Economy.LastPaidDay
	s.Advance(r.Day)
	g.farmPaymentNotice(dawn)
	assertPhase(guideDone)
	if s.Coins != before+6 {
		t.Fatal("guide altered sale", s.Coins, before)
	}
	s.Advance(r.Day)
	assertPhase(guideDone) // A later day with no shipment doesn't undo completion.
}

func TestRiverGuideDismissIsNonModalAndTransient(t *testing.T) {
	g := farmCheckGame()
	g.guideOpen = true
	s := g.s
	before, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	b := riverGuideHide.b
	var in riverInput
	g.routeMouse(&in, b.x+9, b.y+8, true, true, false)
	if over, id := g.routeMouse(&in, b.x+9, b.y+8, false, false, true); !over || id != rhGuide || in.use {
		t.Fatal("dismiss click reached world", over, id)
	}
	g.toggleRiverGuide()
	if g.riverGuideVisible() || g.hitHUD(riverGuideBox.x+5, riverGuideBox.y+7) != 0 {
		t.Fatal("hidden card blocking input")
	}
	after, err := json.Marshal(s)
	if err != nil || string(before) != string(after) {
		t.Fatal("guide modified saved farm data", err)
	}
	g.help = true
	if b := riverGuideHelp.b; g.hitHUD(b.x+8, b.y+6) != rhGuide {
		t.Fatal("no mouse reopen from help")
	}
	g.toggleRiverGuide()
	if !g.riverGuideVisible() || g.help {
		t.Fatal("help stayed modal after reopen")
	}
	if g.hitHUD(riverGuideBox.x+6, riverGuideBox.y+7) != -1 {
		t.Fatal("card body falls through to world")
	}
	b2 := guideAvoidCard(farmCardBox(120, 228))
	if b2.y < riverGuideBox.y+riverGuideBox.h || b2.y+b2.h > 600 {
		t.Fatal("field tooltip and guide collide", b2)
	}
}
