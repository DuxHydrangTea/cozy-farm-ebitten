package river

import "testing"

func TestRiverStallQuotesAndSellsOnlyChosenMaterials(t *testing.T) {
	s := New()
	i := len(s.Objects)
	s.Objects = append(s.Objects, Object{Kind: Stall})
	s.Economy.Bag[EggItem] = 2
	if !s.Ship(EggItem, 2) {
		t.Fatal("fixture ship")
	}
	clock, pending := s.Minutes, s.ShipmentValue()
	for _, n := range []int{-1, 0, 13} {
		if s.PlanStallMaterialSale(i, n).Ready || s.SellStallMaterials(i, n) {
			t.Fatal("invalid amount accepted", n)
		}
	}
	if s.SellStallMaterials(0, 1) || s.Wood != 12 || s.Coins != 100 {
		t.Fatal("house or invalid amount changed wallet")
	}
	p := s.PlanStallMaterialSale(i, 5)
	if !p.Ready || p.Value != 10 || p.Keep != 7 || s.Wood != 12 || s.Coins != 100 {
		t.Fatalf("bad read-only quote %+v", p)
	}
	if !s.SellStallMaterials(i, 5) || s.Wood != 7 || s.Coins != 110 ||
		s.ShipmentValue() != pending || s.Economy.LatestReceipt != nil || s.Minutes != clock {
		t.Fatal("selling five changed the wrong state")
	}
	if !s.SellStallMaterials(i, 1) || s.Wood != 6 || s.Coins != 112 {
		t.Fatal("one-material older-farm fallback no longer works")
	}
	if !s.SellStallMaterials(i, 6) || s.Wood != 0 || s.Coins != 124 || s.SellStallMaterials(i, 1) {
		t.Fatal("entire remainder must sell once when explicitly requested")
	}
}

func TestRiverStallMaterialQuoteRejectsWalletOverflow(t *testing.T) {
	s := New()
	i := len(s.Objects)
	s.Objects = append(s.Objects, Object{Kind: Stall})
	s.Coins = int(^uint(0)>>1) - 1
	if s.PlanStallMaterialSale(i, 1).Ready || s.SellStallMaterials(i, 1) || s.Wood != 12 {
		t.Fatal("overflowing sale changed materials")
	}
}
