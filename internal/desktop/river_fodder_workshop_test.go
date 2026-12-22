package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func TestRiverFreeFodderControlsRespectRealEligibility(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*r.State)
	}{
		{"already cut today", func(s *r.State) {
			if !s.CutFodder() {
				panic("first cut failed")
			}
		}},
		{"only one ration fits", func(s *r.State) {
			s.Economy.Bag = map[r.FarmItem]int{r.RationItem: r.StackLimit - 1}
			for i := 0; i < r.BagSlots-1; i++ {
				c := r.Crops()[i%len(r.Crops())]
				if i < len(r.Crops()) {
					s.Economy.Bag[r.ProduceItem(c)] = r.StackLimit
				} else {
					s.Economy.Bag[r.SeedItem(c)] = r.StackLimit
				}
			}
			if !s.CanCarry(r.RationItem, 1) || s.CanCarry(r.RationItem, 3) {
				panic("test bag capacity not exact")
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := r.New()
			s.Coins = 0
			tc.setup(s)
			g := &riverGame{s: s}
			g.openFarmPanel(farmWorkshop, -1)
			for _, b := range g.farmButtons() {
				if b.id == fAct+3 {
					if b.enabled {
						t.Fatal("free fodder advertised as enabled despite refusing real transaction")
					}
					if got := g.farmHit(b.b.x+1, b.b.y+1); got != 0 {
						t.Fatalf("disabled action bound pointer: %d", got)
					}
					return
				}
			}
			t.Fatal("free fodder control missing")
		})
	}
}

func TestRiverZeroCashWorkshopResetsAtQuotedDawn(t *testing.T) {
	g := &riverGame{s: r.New()}
	if err := g.prepareRiverFodderWorkshop("workshop-fodder-wait"); err != nil {
		t.Fatal(err)
	}
	if g.farmPanel.focus != fTab+int(farmWorkshop) {
		t.Fatal("used tool did not return to safe workshop focus")
	}
	g.farmActivate(g.farmPanel.focus)
	if g.s.CutFodderStatus() != r.FodderAlreadyCut || g.farmPanel.focus != fTab+int(farmWorkshop) {
		t.Fatal("repeated confirm refreshed or reopened another action")
	}
	g.s.Advance(1)
	if !g.s.CutFodder() || g.s.BagQty(r.RationItem) != 6 {
		t.Fatal("free cut did not reopen at 06:00")
	}
}
