package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func TestRiverTownQARealTrip(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("town-return"); err != nil {
		t.Fatal(err)
	}
	if g.s.InTown() || g.s.Coins != 108 || g.s.BagQty(r.SeedItem(r.CropWheat)) != 14 || g.s.BagQty(r.ProduceItem(r.CropWheat)) != 1 || g.s.ShipQty(r.EggItem) != 1 {
		t.Fatalf("bad returned farm: wallet=%d", g.s.Coins)
	}
	before := g.s.Coins
	g.s.Advance(r.Day - g.s.Minutes%r.Day + 360)
	if g.s.ShipQty(r.EggItem) != 0 || g.s.Coins != before+r.EggItem.Price() {
		t.Fatal("the egg left in shipping must still pay at dawn")
	}
	g.s.Advance(r.Day)
	if g.s.Coins != before+r.EggItem.Price() {
		t.Fatal("the empty next dawn paid the egg twice")
	}
	if g.path != "" {
		t.Fatal("disposable save path escaped test")
	}
}
