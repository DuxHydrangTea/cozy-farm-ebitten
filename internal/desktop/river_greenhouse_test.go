package desktop

import (
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverGreenhouseRequiresConfirmationBoundToCropAndKeepsLegacyProduction(t *testing.T) {
	g := farmCheckGame()
	i, err := qaOpenRiverGreenhouse(g)
	if err != nil {
		t.Fatal(err)
	}
	s := g.s
	o := &s.Objects[i]
	wheat, tomato := r.ProduceItem(r.CropWheat), r.ProduceItem(r.CropTomato)
	tomatoSeed := r.SeedItem(r.CropTomato)
	s.Economy.Bag[tomato] = 1
	wood, coins := s.Wood, s.Coins

	farmClick(t, g, fLegacyStart)
	if !g.farmPanel.legacyStartArmed || o.Work != 0 || o.Stored != 0 || s.Wood != wood || s.Coins != coins {
		t.Fatal("legacy start should preview without changing resources")
	}
	farmClick(t, g, fLegacyStart)
	if o.Work != 6 || o.Stored != 0 || s.Wood != wood-2 || s.Coins != coins {
		t.Fatal("legacy action should start only after the explicit confirmation")
	}
	farmClick(t, g, fAct)
	if !g.farmPanel.confirm || s.BagQty(wheat) != 1 || s.BagQty(tomato) != 1 {
		t.Fatal("first click should only preview")
	}
	farmClick(t, g, fCell+1)
	if g.farmPanel.confirm || g.farmPanel.pick != r.CropTomato {
		t.Fatal("crop selection did not disarm the wheat confirmation")
	}
	farmClick(t, g, fAct)
	if !g.farmPanel.confirm || s.BagQty(wheat) != 1 || s.BagQty(tomato) != 1 {
		t.Fatal("changing the crop somehow reused a previous confirmation")
	}
	farmClick(t, g, fAct)
	if s.BagQty(wheat) != 1 || s.BagQty(tomato) != 0 || s.BagQty(tomatoSeed) != 2 || o.Work != 6 || o.Stored != 0 ||
		s.Wood != wood-2 || s.Coins != coins || g.farmPanel.focus != fCell+1 || g.farmPanel.confirm {
		t.Fatal("seed extraction consumed the wrong item or changed the active legacy process")
	}
	g.farmActivate(g.farmPanel.focus)
	if s.BagQty(wheat) != 1 || s.BagQty(tomatoSeed) != 2 {
		t.Fatal("repeated confirmation on neutral crop changed the farm")
	}
	farmClick(t, g, fClose)
	s.Advance(6 * 60)
	if o.Work != 0 || o.Stored <= 0 {
		t.Fatal("legacy batch no longer completes off-panel")
	}
	legacyPay := o.Stored * 4
	if err := qaApproachRiverDoor(g, i); err != nil {
		t.Fatal(err)
	}
	farmClick(t, g, fLegacySell)
	if s.Coins != coins+legacyPay || o.Stored != 0 || s.BagQty(tomatoSeed) != 2 {
		t.Fatal("finished legacy batch cannot be collected separately")
	}

	farmClick(t, g, fClose)
	g.openFarmPanel(farmShop, -1)
	if g.inGreenhouseSeedPanel() {
		t.Fatal("global seed shop somehow became an extractor")
	}
	beforeMoney := s.Coins
	farmClick(t, g, fAct)
	if !g.mapOpen || g.mapPin.pin != r.FarmTownGate() || s.Coins != beforeMoney || s.BagQty(wheat) != 1 {
		t.Fatal("farm catalog should locate the town gate without buying or extracting")
	}
}
