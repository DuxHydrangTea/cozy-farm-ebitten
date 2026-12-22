package river_test

import (
	"maps"
	"testing"

	"cozyfarm.local/golang/internal/world/river"
)

func TestRiverWorkshopBatchCanFreeExactlyOneInputSlot(t *testing.T) {
	s := river.New()
	wheat := river.ProduceItem(river.CropWheat)
	s.Economy.Bag = map[river.FarmItem]int{
		wheat:         5,
		river.EggItem: (river.BagSlots - 1) * river.StackLimit,
	}
	before := maps.Clone(s.Economy.Bag)
	plan := s.PlanFarmBatch(0, 1)
	if plan.Status != river.FarmBatchNoSpace || s.ProcessFarmBatch(0, 1) || !maps.Equal(before, s.Economy.Bag) {
		t.Fatalf("partially used input incorrectly freed a slot: %+v", plan)
	}
	plan = s.PlanFarmBatch(0, 5)
	if plan.Status != river.FarmBatchReady || plan.Need != 5 || plan.Give != 15 || plan.SlotsAfter != river.BagSlots || !maps.Equal(before, s.Economy.Bag) {
		t.Fatalf("incorrect read-only preview: %+v", plan)
	}
	if !s.ProcessFarmBatch(0, 5) || s.BagQty(wheat) != 0 || s.BagQty(river.RationItem) != 15 || s.Coins != 100 {
		t.Fatal("batch did not complete exactly once")
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestRiverWorkshopBatchRefusesPartialAndOverflow(t *testing.T) {
	wheat := river.ProduceItem(river.CropWheat)
	s := river.New()
	s.Economy.Bag = map[river.FarmItem]int{
		wheat:            10,
		river.RationItem: 95,
		river.EggItem:    (river.BagSlots - 2) * river.StackLimit,
	}
	before := maps.Clone(s.Economy.Bag)
	if got := s.PlanFarmBatch(0, 5); got.Status != river.FarmBatchNoSpace || got.SlotsAfter != river.BagSlots+1 || s.ProcessFarmBatch(0, 5) {
		t.Fatalf("batch crossed stack boundary in a full bag: %+v", got)
	}
	if s.ProcessFarmBatch(3, 1) || s.ProcessFarmBatch(0, 0) || s.ProcessFarmBatch(0, river.MaxFarmBatchSize+1) || !maps.Equal(before, s.Economy.Bag) {
		t.Fatal("invalid options modified bag")
	}
	s.Economy.Bag[wheat] = 4
	before = maps.Clone(s.Economy.Bag)
	if got := s.PlanFarmBatch(1, 5); got.Status != river.FarmBatchNeedInput || got.Have != 4 || s.ProcessFarmBatch(1, 5) || !maps.Equal(before, s.Economy.Bag) {
		t.Fatalf("missing input allowed a partial process: %+v", got)
	}
}
