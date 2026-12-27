package river

import (
	"errors"
	"testing"
)

// HIVE V1 is honey for sale, plus ordinary shared storage. It deliberately
// does not unlock the generic animal-product branches in other mechanics.
func TestHiveHoneySaleOnlyScope(t *testing.T) {
	if HiveCapacity(0) != 0 || HiveCapacity(1) != 8 || HiveCapacity(2) != 12 || HiveCapacity(3) != 18 || HiveCapacity(4) != 0 {
		t.Fatal("wrong hive tier capacity")
	}
	item := HoneyItem
	info, ok := FarmItemInfo(item)
	if !ok || item != 82 || info.Category != CategoryAnimal || info.BasePrice != 4 || !info.Sellable || TownUnitPrice(TownSell, item) != 4 || TownUnitPrice(TownBuy, item) != 0 {
		t.Fatal("HoneyItem82 sale catalog", info)
	}
	if _, allowed := StallUnitPrice(item, 100); allowed {
		t.Fatal("autonomous stall accepts honey")
	}
	if _, allowed := FairEntryCategory(item); allowed {
		t.Fatal("fair accepts honey")
	}
	if residentOrderItemUnlocked(item) {
		t.Fatal("resident order accepts honey")
	}
	if AffinityGiftValue("hoa", item) != 0 {
		t.Fatal("gift accepts honey")
	}
	s := New()
	s.Hives = &HiveState{}
	s.Version = HiveSaveVersion
	s.Economy.Bag[item] = 4
	if !s.Ship(item, 1) || s.BagQty(item) != 3 || s.ShipQty(item) != 1 {
		t.Fatal("existing ship service cannot sell honey")
	}
	s.Player = s.Objects[1].Door().Center()
	ticket, e := s.BeginWarehouseAction(1, WarehouseDeposit, item, 1)
	if e != nil {
		t.Fatal("shared warehouse deposit", e)
	}
	if _, e = s.CommitWarehouseAction(ticket); e != nil {
		t.Fatal(e)
	}
	if s.WarehouseQty(item) != 1 || s.BagQty(item) != 2 || s.Version != 9 || s.Validate() != nil {
		t.Fatal("honey storage or V9 marker")
	}
	if _, e = s.CommitWarehouseAction(ticket); !errors.Is(e, ErrWarehouseStale) {
		t.Fatal("warehouse replay")
	}
}
