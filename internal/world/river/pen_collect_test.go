package river

import (
	"reflect"
	"testing"
)

func TestPenCollectionFitsExactStacks(t *testing.T) {
	for _, tc := range []struct {
		name                                  string
		filler, eggs, legacyBag               int
		onHandLegacy, wantProduct, wantLegacy int
	}{
		{"empty bag collects everything", 0, 0, 0, 5, 6, 5},
		{"full bag with no matching stacks", 36 * StackLimit, 0, 0, 5, 0, 0},
		{"only two eggs fit in existing stack", 35 * StackLimit, StackLimit - 2, 0, 0, 2, 0},
		{"both existing stacks are partly free", 34 * StackLimit, StackLimit - 1, StackLimit - 2, 5, 1, 2},
		{"new product reserves the last slot", 35 * StackLimit, 0, 0, 5, 6, 0},
		{"legacy stack available but no product room", 35 * StackLimit, 0, StackLimit - 2, 5, 0, 2},
		{"existing product leaves last free slot for legacy", 34 * StackLimit, 38, 0, 5000, 6, StackLimit},
		{"large legacy stock is capped by actual space", 0, 0, 0, 5000, 6, 35 * StackLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, pen := testCollectPen(t, Coop)
			filler := ProduceItem(CropWheat)
			catalog := map[FarmItem]int{filler: tc.filler, EggItem: tc.eggs, LegacyItem: tc.legacyBag}
			s.Economy.Bag = make(map[FarmItem]int)
			for id, n := range catalog {
				if n > 0 {
					s.Economy.Bag[id] = n
				}
			}
			o := &s.Objects[pen]
			o.Herd = []Animal{{ID: 13, Goods: 3}, {ID: 89, Goods: 3}}
			o.LegacyGoods, o.Feed = tc.onHandLegacy, 3
			coins, clock := s.Coins, s.Minutes
			ship := s.ShipmentValue()
			want := PenCollectPlan{Item: EggItem, ProductOnHand: 6, LegacyOnHand: tc.onHandLegacy, ProductToBag: tc.wantProduct, LegacyToBag: tc.wantLegacy}
			if got := s.PenCollection(pen); got != want {
				t.Fatalf("plan=%+v, want %+v", got, want)
			}
			if o.Herd[0].Goods != 3 || o.Herd[1].Goods != 3 || o.LegacyGoods != tc.onHandLegacy || s.BagQty(EggItem) != tc.eggs || s.BagQty(LegacyItem) != tc.legacyBag {
				t.Fatal("preview mutated storage or bag")
			}
			got := s.CollectPenYield(pen)
			if got != want || got.Stored() != 6+tc.onHandLegacy || got.Taken() != tc.wantProduct+tc.wantLegacy || got.Left() != got.Stored()-got.Taken() {
				t.Fatalf("commit differs from the immediate preflight: %+v / %+v", got, want)
			}
			if s.BagQty(EggItem) != tc.eggs+tc.wantProduct || s.BagQty(LegacyItem) != tc.legacyBag+tc.wantLegacy || s.BagQty(filler) != tc.filler || usedSlots(s.Economy.Bag) > BagSlots {
				t.Fatal("wrong bag quantities or slot overflow")
			}
			if !reflect.DeepEqual(o.Herd, []Animal{{ID: 13, Goods: 3 - min(3, tc.wantProduct)}, {ID: 89, Goods: 3 - max(0, tc.wantProduct-3)}}) || o.LegacyGoods != tc.onHandLegacy-tc.wantLegacy {
				t.Fatalf("unexpected herd order or goods lost: %+v, legacy %d", o.Herd, o.LegacyGoods)
			}
			if o.Feed != 3 || s.Coins != coins || s.Minutes != clock || s.ShipmentValue() != ship {
				t.Fatal("collection changed feed, cash, time or shipment")
			}
		})
	}
}

func TestPenCollectionReplansAndRetainsOverflowForLater(t *testing.T) {
	s, pen := testCollectPen(t, Barn)
	o := &s.Objects[pen]
	o.Herd = []Animal{{ID: 7, Goods: 3}, {ID: 9, Goods: 3}}
	s.Economy.Bag = map[FarmItem]int{ProduceItem(CropWheat): 35 * StackLimit, MilkItem: StackLimit - 2}
	first := s.PenCollection(pen)
	if first.Item != MilkItem || first.ProductToBag != 2 {
		t.Fatalf("initial room: %+v", first)
	}
	s.Economy.Bag[MilkItem]++ // Another bag action used a slot in the same stack.
	got := s.CollectPenYield(pen)
	if got.Taken() != 1 || got.Left() != 5 || s.BagQty(MilkItem) != StackLimit {
		t.Fatalf("collection trusted a stale quote: %+v", got)
	}
	if s.CollectPen(pen) || o.Herd[0].Goods != 2 || o.Herd[1].Goods != 3 {
		t.Fatal("repeat collection consumed items with full bag")
	}
	if !s.Ship(ProduceItem(CropWheat), StackLimit) {
		t.Fatal("could not free a stack via shipping")
	}
	if !s.CollectPen(pen) || s.BagQty(MilkItem) != StackLimit+5 || o.Herd[0].Goods != 0 || o.Herd[1].Goods != 0 {
		t.Fatal("leftover products did not remain collectible")
	}
}

func TestPenCollectionOnInvalidOrEmptyPens(t *testing.T) {
	s, pen := testCollectPen(t, Coop)
	for _, i := range []int{-1, 0, len(s.Objects)} {
		p := s.CollectPenYield(i)
		if p.Item != -1 || p.Stored() != 0 || p.Taken() != 0 || s.CollectPen(i) {
			t.Fatalf("collected invalid pen %d: %+v", i, p)
		}
	}
	p := s.CollectPenYield(pen)
	if p.Item != EggItem || p.Stored() != 0 || p.Taken() != 0 || s.CollectPen(pen) {
		t.Fatalf("empty pen: %+v", p)
	}
}

func testCollectPen(t *testing.T, kind Kind) (*State, int) {
	t.Helper()
	s := New()
	for i, o := range s.Objects {
		if o.Kind == kind {
			return s, i
		}
	}
	t.Fatalf("no starter pen kind %d", kind)
	return nil, -1
}
