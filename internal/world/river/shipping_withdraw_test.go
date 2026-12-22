package river

import (
	"reflect"
	"testing"
)

func TestMaxWithdrawShipFitsOnlyAvailableSlots(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		filler, have, queued, want int
	}{
		{"no bag room", 35 * StackLimit, StackLimit, 20, 0},
		{"one existing space", 35 * StackLimit, StackLimit - 1, 20, 1},
		{"partial five", 35 * StackLimit, StackLimit - 5, 20, 5},
		{"partial ninety-eight", 35 * StackLimit, 1, 113, 98},
		{"matching partial plus whole slot", 34 * StackLimit, StackLimit - 2, 200, StackLimit + 2},
		{"empty slots don't raise amount beyond the queue", 0, 0, 20, 20},
		{"empty queue", 10 * StackLimit, 1, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New()
			filler := ProduceItem(CropWheat)
			s.Economy.Bag = map[FarmItem]int{filler: tc.filler, EggItem: tc.have}
			s.Economy.Shipping = map[FarmItem]int{EggItem: tc.queued}
			got := s.MaxWithdrawShip(EggItem)
			if got != tc.want || s.ShipQty(EggItem) != tc.queued || s.BagQty(EggItem) != tc.have {
				t.Fatalf("preview changed state or gave %d instead of %d", got, tc.want)
			}
			if got < tc.queued && s.WithdrawShip(EggItem, got+1) {
				t.Fatal("exact withdrawal accepted an over-capacity request")
			}
			if got > 0 && (!s.CanCarry(EggItem, got) || !s.WithdrawShip(EggItem, got)) {
				t.Fatal("exact preview amount failed")
			}
			if s.ShipQty(EggItem) != tc.queued-got || s.BagQty(EggItem) != tc.have+got || s.BagQty(filler) != tc.filler ||
				s.ShipmentValue() != (tc.queued-got)*EggItem.Price() || s.Coins != 100 || s.MaxWithdrawShip(EggItem) != 0 {
				t.Fatal("lost goods, changed cash, or a repeated withdrawal remained available")
			}
		})
	}
}

func TestMaxWithdrawPreservesOldReceiptAndPaysOnlyWhatRemains(t *testing.T) {
	s := New()
	s.Economy.Bag[MilkItem] = 1
	if !s.Ship(MilkItem, 1) {
		t.Fatal("prior queue")
	}
	s.Advance(Day)
	if s.Economy.LatestReceipt == nil || s.Coins != 108 {
		t.Fatal("prior shipping payment")
	}
	old := s.Economy.LatestReceipt
	oldLines := append([]ShipmentLine(nil), old.Lines...)
	s.Economy.Bag = map[FarmItem]int{ProduceItem(CropWheat): 35 * StackLimit, EggItem: StackLimit - 5}
	s.Economy.Shipping[EggItem] = 20
	if n := s.MaxWithdrawShip(EggItem); n != 5 || !s.WithdrawShip(EggItem, n) {
		t.Fatal("partial withdrawal")
	}
	if s.Economy.LatestReceipt != old || !reflect.DeepEqual(old.Lines, oldLines) || old.Total != 8 || s.Coins != 108 {
		t.Fatal("withdrawal changed an existing receipt or paid money early")
	}
	s.Advance(Day)
	got := s.Economy.LatestReceipt
	if got == nil || got == old || got.Total != 75 || s.Coins != 183 || s.ShipQty(EggItem) != 0 ||
		!reflect.DeepEqual(got.Lines, []ShipmentLine{{Item: EggItem, Quantity: 15, UnitPrice: 5}}) {
		t.Fatalf("dawn paid a different batch: %+v coins=%d", got, s.Coins)
	}
	s.Advance(Day)
	if s.Economy.LatestReceipt != got || s.Coins != 183 {
		t.Fatal("empty dawn replaced receipt or repeated payment")
	}
}

func TestMaxWithdrawShipRejectsInvalidOrUnpricedItem(t *testing.T) {
	s := New()
	s.Economy.Shipping[RationItem] = 20
	for _, i := range []FarmItem{-1, RationItem, FarmItemCount} {
		if s.MaxWithdrawShip(i) != 0 || s.WithdrawShip(i, 1) {
			t.Fatalf("withdraw with %v", i)
		}
	}
	s.Economy = nil
	if n := s.MaxWithdrawShip(EggItem); n != 0 {
		t.Fatal(n)
	}
}
