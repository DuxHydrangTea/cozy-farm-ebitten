package favors

import (
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/quests"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
)

func example() farm.State {
	g := farm.New()
	g.Day = 8
	g.Area = farm.Town
	g.Quests[0][1] = quests.Record{Status: quests.Active, Item: farm.Wheat, Qty: 4, Reward: 60, OfferDay: 7, Deadline: 8}
	return g
}
func TestFavorIdentityValidationAndDynamicTownSubject(t *testing.T) {
	g := example()
	before := g
	ref, ok := Track(&g, 0, 1)
	if !ok || ref.PhotoSubject(&g) != 0 || g != before {
		t.Fatal(ref)
	}
	for _, clock := range []float64{30, 145, 315} {
		g.Clock = clock
		view, ok := ref.Resolve(&g)
		if !ok || view.Destination != town.Positions(g.Day, clock)[0] || view.Due != 8 || view.Farm {
			t.Fatal(view, clock)
		}
	}
	g.Area = farm.Farm
	v, ok := ref.Resolve(&g)
	if !ok || v.Destination != world.GateFarm || !v.Farm || ref.PhotoSubject(&g) != -1 {
		t.Fatal("farm gate / no Town photo subject")
	}
	for _, mut := range []func(*farm.State){
		func(p *farm.State) { p.Day = 9 },
		func(p *farm.State) { p.Quests[0][1].Status = quests.Complete; p.Quests[0][1].ClosedDay = 8 },
		func(p *farm.State) { p.Quests[0][1].Qty++ },
		func(p *farm.State) { p.Quests[0][1].Reward++ },
		func(p *farm.State) { p.Quests[0][1].OfferDay = 8; p.Quests[0][1].Deadline = 9 },
		func(p *farm.State) { p.Quests[0][1].Item = farm.Berry },
	} {
		g = before
		mut(&g)
		if _, ok := ref.Resolve(&g); ok || ref.PhotoSubject(&g) != -1 {
			t.Fatal("old row inherited replaced terms")
		}
	}
	for _, i := range [][2]int{{0, 0}, {0, -1}, {1, 1}, {2, 0}, {0, 2}} {
		if _, ok := Track(&g, i[0], i[1]); ok {
			t.Fatal("invalid or inactive", i)
		}
	}
}
func TestFavorGuidanceNotesOnlyUsableBagAndCoinCapacity(t *testing.T) {
	g := example()
	ref, _ := Track(&g, 0, 1)
	g.Inv[farm.Wheat] = 1
	g.Stash[farm.Wheat] = 2
	v, ok := ref.Resolve(&g)
	if !ok || v.Delivery != quests.BagShort || v.Missing != 3 || v.InChest != 2 {
		t.Fatal(v)
	}
	g.Stash[farm.Wheat] = 99
	v, ok = ref.Resolve(&g)
	if !ok || v.InChest != 3 || v.Delivery != quests.BagShort {
		t.Fatal(v)
	}
	g.Inv[farm.Wheat] = 4
	g.Coins = coinCapacity - 55
	v, ok = ref.Resolve(&g)
	if !ok || v.Delivery != quests.PouchFull || v.CoinSpace != 5 || v.Missing != 0 {
		t.Fatal(v)
	}
	g.Coins -= 5
	v, ok = ref.Resolve(&g)
	if !ok || v.Delivery != quests.Ready || v.CoinSpace != 0 {
		t.Fatal(v)
	}
	if !g.Quests.Deliver(0, 1, g.Day, &g.Coins, &g.Inv) || ref.PhotoSubject(&g) != -1 {
		t.Fatal("old delivered order was eligible")
	}
}
func TestStoriesReadOnlyReferenceForTwoNeighbors(t *testing.T) {
	for i, title := range []string{"The fountain bench", "Workshop trail"} {
		x, ok := Stories(i)
		s, en := x[0].Copy(false)
		v, vi := x[0].Copy(true)
		if !ok || s != title || v == s || en == vi || x[1] == x[0] {
			t.Fatal(i, x)
		}
	}
	if _, ok := Stories(2); ok {
		t.Fatal("unknown neighbor")
	}
}
