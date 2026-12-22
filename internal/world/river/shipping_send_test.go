package river

import "testing"

func TestMaxShipRespectsExistingLedgerWithoutMutating(t *testing.T) {
	s := New()
	i := ProduceItem(CropWheat)
	s.Economy.Bag[i] = 23
	s.Economy.Shipping[i] = ledgerLimit - 20
	if n := s.MaxShip(i); n != 20 || s.BagQty(i) != 23 || s.ShipQty(i) != ledgerLimit-20 {
		t.Fatalf("preview beyond queue headroom or changed inventory: %d", n)
	}
	if s.Ship(i, 21) || s.BagQty(i) != 23 || !s.Ship(i, 20) || s.BagQty(i) != 3 || s.ShipQty(i) != ledgerLimit || s.MaxShip(i) != 0 || s.Ship(i, 1) {
		t.Fatal("exact transaction did not preserve ledger limit")
	}
	for _, id := range []FarmItem{FarmItem(-1), RationItem, SeedItem(CropWheat)} {
		if n := s.MaxShip(id); n != 0 {
			t.Fatalf("unsellable id %v can send %d", id, n)
		}
	}
}
