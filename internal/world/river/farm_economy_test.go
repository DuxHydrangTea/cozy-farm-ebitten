package river

import "testing"

func penIndex(t *testing.T, s *State, k Kind) int {
	t.Helper()
	for i, o := range s.Objects {
		if o.Kind == k {
			return i
		}
	}
	t.Fatalf("missing pen %v", k)
	return -1
}
func TestFarmCycleAndShip(t *testing.T) {
	s := New()
	w := CropWheat
	seed, fruit := SeedItem(w), ProduceItem(w)
	if s.BagQty(seed) != 12 || s.BagQty(RationItem) != 9 || s.ShipmentValue() != 0 {
		t.Fatal("starter")
	}
	if s.Use(Sow, At(56, 92), At(1, 0), 0) != 0 || s.BagQty(seed) != 12 {
		t.Fatal("invalid sow cost")
	}
	for i := 0; i < 12; i++ {
		c := At(59+i/4, 94+i%4)
		if s.Use(Sow, c, At(1, 0), 0) != 1 {
			t.Fatal("sow", i)
		}
	}
	if s.BagQty(seed) != 0 {
		t.Fatal("seed not consumed")
	}
	s.DebugGrowth = 120
	s.Advance(180)
	for i := 0; i < 12; i++ {
		c := At(59+i/4, 94+i%4)
		if s.Use(Reap, c, At(1, 0), 0) != 1 {
			t.Fatal("harvest", i, s.Fields[c.ID()])
		}
	}
	if s.BagQty(fruit) != 12 || s.Coins != 100 || !s.Ship(fruit, 12) || s.ShipmentValue() != 72 {
		t.Fatal("auction", s.Economy)
	}
	if !s.WithdrawShip(fruit, 2) || s.BagQty(fruit) != 2 || s.ShipQty(fruit) != 10 || !s.Ship(fruit, 2) {
		t.Fatal("withdraw")
	}
	s.Advance(Day + 359 - s.Minutes)
	if s.Coins != 100 {
		t.Fatal("early pay")
	}
	s.Advance(1)
	if s.Coins != 172 || s.Economy.LastPayment != 72 || s.ShipmentValue() != 0 {
		t.Fatal("payday", s.Coins, s.Economy)
	}
	s.settleFarm()
	s.Advance(Day)
	if s.Coins != 172 {
		t.Fatal("paid twice")
	}
}
func TestPenFeedGoodsAndLimits(t *testing.T) {
	s := New()
	cow, ch := penIndex(t, s, Barn), penIndex(t, s, Coop)
	if s.FeedPen(cow) != 3 || s.FeedPen(ch) != 6 || s.BagQty(RationItem) != 0 {
		t.Fatal("load feed")
	}
	s.Advance(Day)
	if !s.CollectPen(cow) || !s.CollectPen(ch) || s.CollectPen(ch) || s.BagQty(EggItem) != 2 || s.BagQty(MilkItem) != 1 || s.Coins != 100 {
		t.Fatal("products")
	}
	s.Advance(Day * 5)
	if s.Objects[ch].Herd[0].Goods != 2 || s.Objects[ch].Herd[1].Goods != 2 {
		t.Fatal("hungry produced")
	}
	if !s.ProcessFarm(2) || s.BagQty(MilkItem) != 0 || s.BagQty(CheeseItem) != 1 {
		t.Fatal("cheese")
	}
	if !s.BuyFeed(12) || s.Coins != 64 || s.FeedPen(ch) != 6 {
		t.Fatal("feed purchase")
	}
	s.Advance(Day * 3)
	if s.Objects[ch].Feed != 4 || s.Objects[ch].Herd[0].Goods != 3 || s.Objects[ch].Herd[1].Goods != 3 {
		t.Fatal("overfull")
	}
	if !s.BuyAnimal(ch) || s.Coins != 28 || len(s.Objects[ch].Herd) != 3 || s.BuyAnimal(cow) {
		t.Fatal("buy species price")
	}
	if !s.CutFodder() || s.CutFodder() {
		t.Fatal("forage should be available once per care day")
	}
	s.Coins = 72
	if !s.BuyAnimal(ch) || s.BuyAnimal(ch) || len(s.Objects[ch].Herd) != 4 || s.Coins != 36 {
		t.Fatal("pen cap charged twice")
	}
}
func TestCropAndPenStayWhenBagFull(t *testing.T) {
	s := New()
	s.Economy.Bag = map[FarmItem]int{RationItem: BagSlots * StackLimit}
	p := At(59, 94)
	s.Fields[p.ID()] = Plot{Planted: true, Crop: CropWheat, Growth: 1}
	if s.Use(Reap, p, At(1, 0), 0) != 0 || s.Fields[p.ID()].Growth != 1 {
		t.Fatal("crop lost")
	}
	i := penIndex(t, s, Coop)
	s.Objects[i].Herd[0].Goods = 1
	if s.CollectPen(i) || s.Objects[i].Herd[0].Goods != 1 || s.Coins != 100 {
		t.Fatal("egg lost")
	}
	s.Economy.Shipping[EggItem] = 2
	if s.WithdrawShip(EggItem, 2) || s.ShipQty(EggItem) != 2 {
		t.Fatal("shipping lost")
	}
	s.Economy.Bag[RationItem] -= StackLimit
	if !s.CollectPen(i) || s.Objects[i].Herd[0].Goods != 0 || s.BagQty(EggItem) != 1 {
		t.Fatal("collect retry")
	}
	c := ProduceItem(CropWheat)
	s.Economy.Bag = map[FarmItem]int{c: 1, RationItem: (BagSlots - 1) * StackLimit}
	if !s.ProcessFarm(1) || s.BagQty(FlourItem) != 1 || s.BagQty(c) != 0 {
		t.Fatal("one-slot exchange")
	}
}
func TestStockControlsAndNormalTime(t *testing.T) {
	s := New()
	q := At(59, 94)
	s.SelectedCrop = CropCarrot
	if s.Use(Sow, q, At(1, 0), 0) != 0 || s.BuySeeds(Crop(250), 1) || s.BuySeeds(CropWheat, -1) {
		t.Fatal("invalid transaction")
	}
	if !s.BuySeeds(CropCarrot, 1) || s.Use(Sow, q, At(1, 0), 0) != 1 || s.Coins != 98 {
		t.Fatal("seed shop")
	}
	s.Advance(1)
	if s.Fields[q.ID()].Growth > 0.001 {
		t.Fatal("accelerated normal play")
	}
	s.Economy.Bag[ProduceItem(CropWheat)] = 1
	if !s.ProcessFarm(0) || s.BagQty(RationItem) != 12 || s.ProcessFarm(1) {
		t.Fatal("feed exchange")
	}
}

func TestOneRationAndMovedPen(t *testing.T) {
	s := New()
	i := penIndex(t, s, Coop)
	s.Objects[i].Feed = 1
	before := s.Coins
	s.Advance(Day)
	goods := s.Objects[i].Herd[0].Goods + s.Objects[i].Herd[1].Goods
	if goods != 1 || s.Coins != before || s.Objects[i].Feed != 0 {
		t.Fatal("one ration bought multiple eggs")
	}
	if s.Interact(s.Objects[i].Foot) == "Đã thêm vật nuôi" || len(s.Objects[i].Herd) != 2 {
		t.Fatal("implicit purchase")
	}
}
func TestForageAndNoResourceLoss(t *testing.T) {
	s := New()
	s.Coins = 0
	s.Economy.Bag = map[FarmItem]int{}
	if !s.CutFodder() || s.CutFodder() || s.BagQty(RationItem) != 3 {
		t.Fatal("free forage unavailable")
	}
	for _, o := range s.Objects {
		if o.Kind == Weed {
			if s.Use(Clear, o.Foot, At(1, 0), 0) != 1 || s.BagQty(RationItem) != 4 {
				t.Fatal("cutting weed should give one ration")
			}
			break
		}
	}
	if s.Ship(RationItem, 1) || s.WithdrawShip(EggItem, 2) || s.BuyFeed(1) {
		t.Fatal("invalid action changed balance")
	}
}

func TestLegacyOverflowDrainsInSafeBatches(t *testing.T) {
	s := New()
	pen := penIndex(t, s, Barn)
	s.Objects[pen].LegacyGoods = 5000
	s.Objects[pen].Herd[0].Goods = 2
	s.Economy.Bag = map[FarmItem]int{RationItem: (BagSlots - 2) * StackLimit}
	if !s.CollectPen(pen) || s.BagQty(MilkItem) != 2 || s.BagQty(LegacyItem) != StackLimit || s.Objects[pen].LegacyGoods != 5000-StackLimit {
		t.Fatal("old entitlements clipped")
	}
	var total int
	for s.Objects[pen].LegacyGoods > 0 || s.BagQty(LegacyItem) > 0 {
		n := s.BagQty(LegacyItem)
		if n > 0 {
			if !s.Ship(LegacyItem, n) {
				t.Fatal("cannot free bag slot")
			}
			total += n
		}
		if s.Objects[pen].LegacyGoods > 0 && !s.CollectPen(pen) {
			t.Fatal("stranded legacy stock")
		}
	}
	if total != 5000 || s.ShipmentValue() != 25000 {
		t.Fatal(total, s.ShipmentValue())
	}
}
func TestCozyDryGrowthAndDayJumpEquivalence(t *testing.T) {
	a, b := New(), New()
	for _, s := range []*State{a, b} {
		s.Economy.Bag[MilkItem] = 1
		s.Ship(MilkItem, 1)
		s.FeedPen(penIndex(t, s, Coop))
		s.FeedPen(penIndex(t, s, Barn))
	}
	for range Day {
		a.Advance(1)
	}
	b.Player = b.Objects[0].Door().Center()
	b.Interact(b.Objects[0].Foot)
	if a.Minutes != b.Minutes || a.Coins != 108 || a.Coins != b.Coins || a.Economy.LastPayment != 8 || b.ShipmentValue() != 0 {
		t.Fatal("sleep skipped or double-settled")
	}
	for _, k := range []Kind{Barn, Coop} {
		i, j := penIndex(t, a, k), penIndex(t, b, k)
		if a.Objects[i].Feed != b.Objects[j].Feed {
			t.Fatal(k)
		}
		for n := range a.Objects[i].Herd {
			if a.Objects[i].Herd[n] != b.Objects[j].Herd[n] {
				t.Fatal(k, n)
			}
		}
	}
	plant := Plot{Planted: true}
	plant.growMinute()
	moist := Plot{Planted: true, Moist: 60}
	moist.growMinute()
	if plant.Growth*4 != moist.Growth {
		t.Fatal("dry growth is not 25%")
	}
}
