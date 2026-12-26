package river

import "testing"

func TestPenUpgradeEconomyPricing(t *testing.T) {
	for _, tc := range []struct {
		kind        Kind
		level, days int
		cost        PenActionCost
	}{
		{Coop, 2, 28, PenActionCost{80, 20, 8}},
		{Coop, 3, 35, PenActionCost{136, 32, 12}},
		{Barn, 2, 28, PenActionCost{224, 32, 12}},
		{Barn, 3, 35, PenActionCost{364, 44, 16}},
	} {
		got, ok := PenUpgradePrice(tc.kind, tc.level)
		if !ok || got != tc.cost {
			t.Fatalf("%v level %d cost=%+v", tc.kind, tc.level, got)
		}
		product := EggItem
		if tc.kind == Barn {
			product = MilkItem
		}
		cash := got.Coins + 4*PenAnimalPrice(tc.kind)
		daily := 4 * (product.Price() - FeedUnitPrice)
		if cash != tc.days*daily {
			t.Fatalf("payback cost=%d daily=%d target=%d", cash, daily, tc.days)
		}
	}
	for _, kind := range []Kind{House, Well, Lamp} {
		if cost, ok := PenUpgradePrice(kind, 2); ok || cost != (PenActionCost{}) {
			t.Fatal("non-pen price")
		}
	}
	for _, level := range []int{0, 1, 4, 99} {
		if cost, ok := PenUpgradePrice(Coop, level); ok || cost != (PenActionCost{}) {
			t.Fatal("invalid level")
		}
	}
}
