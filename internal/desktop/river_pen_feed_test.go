package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func TestRiverPenSafeDefaultAndExactProductionFixture(t *testing.T) {
	g := &riverGame{s: r.New()}
	if err := g.prepareRiverPenFeed("pen-feed-after"); err != nil {
		t.Fatal(err)
	}
}

func TestRiverPenFeedDisabledControlsDoNotArm(t *testing.T) {
	s := r.New()
	g := &riverGame{s: s}
	if err := g.prepareRiverPenFeed("pen-feed-preview"); err != nil {
		t.Fatal(err)
	}
	b := farmActionBox(3)
	x, y := b.x+b.w/2, b.y+b.h/2
	if g.farmHit(x, y) != fAct+3 {
		t.Fatal("enabled forecast refill does not accept the pointer")
	}
	g.farmActivate(fAct + 3)
	coop := g.farmPanel.object
	if g.s.Objects[coop].Feed != 2 || g.s.BagQty(r.RationItem) != 1 || g.farmPanel.focus != fTab+int(farmPen) {
		t.Fatal("safe refill did not preserve other pen's ration or reset focus")
	}
	g.farmActivate(g.farmPanel.focus)
	g.farmPointer(x, y, true, false)
	g.farmPointer(x, y, false, true)
	if g.farmHit(x, y) != 0 || g.s.Objects[coop].Feed != 2 || g.s.BagQty(r.RationItem) != 1 {
		t.Fatal("disabled/refocused action consumed a second ration")
	}
	m := farmActionBox(0)
	g.farmPointer(m.x+1, m.y+1, true, false)
	g.farmPointer(m.x+1, m.y+1, false, true)
	if g.s.Objects[coop].Feed != 3 || g.s.BagQty(r.RationItem) != 0 || g.farmPanel.focus != fTab+int(farmPen) {
		t.Fatal("deliberate max action did not reserve the remaining ration")
	}
}
