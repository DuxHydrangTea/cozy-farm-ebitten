package river

import (
	"bytes"
	"cozyfarm.local/golang/internal/realtime"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"
)

func TestUnitEconomyCoreMapValueAndSlots(t *testing.T) {
	s := New()
	s.Version = LivestockSaveVersion
	s.Coins = 123456
	s.Economy.LastPayment = 987
	s.Economy.Bag = map[FarmItem]int{ProduceItem(CropWheat): 100, ProduceItem(CropCarrot): 98, EggItem: 101, MilkItem: 1, RationItem: 13, SeedItem(CropWheat): 12}
	s.Economy.Shipping = map[FarmItem]int{ProduceItem(CropCorn): 15, MilkItem: 3, HoneyItem: 9}
	s.Warehouse = &WarehouseState{Goods: map[FarmItem]int{ProduceItem(CropApple): 200, StoneItem: 100, FlourItem: 5}}
	oldBag, oldWarehouse, oldShipment := s.UsedBagSlots(), s.UsedItemSlots(s.Warehouse.Goods), s.ShipmentValue()
	oldWood, oldStock, oldHarvest, oldMinute := s.Wood, s.Stock, s.Harvest, s.Minutes
	s.Version, s.UnitEconomy = UnitEconomySaveVersion, true
	if err := s.migrateUnitCore(); err != nil {
		t.Fatal(err)
	}
	if s.Coins != 12345600 || s.Economy.LastPayment != 98700 || s.UsedBagSlots() != oldBag || s.UsedItemSlots(s.Warehouse.Goods) != oldWarehouse || s.ShipmentValue() != oldShipment*100 {
		t.Fatal("value or slots changed", s.Coins, s.Economy.LastPayment, s.UsedBagSlots(), s.UsedItemSlots(s.Warehouse.Goods), s.ShipmentValue())
	}
	if s.BagQty(ProduceItem(CropWheat)) != 10000 || s.BagQty(EggItem) != 1010 || s.BagQty(MilkItem) != 20 || s.ShipQty(HoneyItem) != 90 || s.Warehouse.Goods[ProduceItem(CropApple)] != 6000 || s.Warehouse.Goods[StoneItem] != 100 || s.BagQty(RationItem) != 13 || s.BagQty(SeedItem(CropWheat)) != 12 || s.Wood != oldWood || s.Stock != oldStock || s.Harvest != oldHarvest || s.Minutes != oldMinute {
		t.Fatal("map or unscaled resource changed")
	}
}
func TestUnitEconomyMigrationOverflowDoesNotTouchSource(t *testing.T) {
	v, err := New().StageRealtimeMigration(time.Date(2026, 12, 27, 2, 0, 0, 0, time.UTC), realtime.Vietnam, DefaultRealtimeProductionRules())
	if err != nil {
		t.Fatal(err)
	}
	old, err := v.StageLivestockMigration()
	if err != nil {
		t.Fatal(err)
	}
	old.Coins = math.MaxInt32/100 + 1
	raw, _ := json.Marshal(old)
	result, err := old.StageUnitEconomyMigration()
	after, _ := json.Marshal(old)
	if result != nil || !errors.Is(err, ErrUnitEconomyOverflow) || !bytes.Equal(raw, after) {
		t.Fatal("overflow modified source", err)
	}
}
