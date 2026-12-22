package river

import "testing"

func TestRiverFodderPreviewUsesExactCapacityAndDawnQuota(t *testing.T) {
	s := New()
	s.Coins = 0
	s.Advance(Day - 1)
	s.Economy.Bag = map[FarmItem]int{RationItem: StackLimit - 1}
	crops := Crops()
	for i := 0; i < BagSlots-1; i++ {
		if i < len(crops) {
			s.Economy.Bag[ProduceItem(crops[i])] = StackLimit
		} else {
			s.Economy.Bag[SeedItem(crops[i%len(crops)])] = StackLimit
		}
	}
	before := s.Economy.LastForageDay
	if s.CutFodderStatus() != FodderNeedsBagRoom || s.CutFodder() || s.Economy.LastForageDay != before || s.BagQty(RationItem) != StackLimit-1 {
		t.Fatal("capacity refusal granted partial rations or consumed the day")
	}
	delete(s.Economy.Bag, ProduceItem(crops[0]))
	if s.CutFodderStatus() != FodderReady || !s.CutFodder() || s.BagQty(RationItem) != StackLimit-1+DailyFodder {
		t.Fatal("opened slot did not permit the intact free cut")
	}
	delete(s.Economy.Bag, ProduceItem(crops[1]))
	if s.CutFodderStatus() != FodderAlreadyCut || s.CutFodder() || s.Coins != 0 {
		t.Fatal("free cut can be claimed twice or changes coins")
	}
	s.Advance(1)
	if s.Minutes%Day != 360 || s.CutFodderStatus() != FodderReady || !s.CutFodder() || s.CutFodder() ||
		s.BagQty(RationItem) != StackLimit-1+2*DailyFodder || s.Coins != 0 {
		t.Fatal("the next actual dawn must restore the free cut once")
	}
}
