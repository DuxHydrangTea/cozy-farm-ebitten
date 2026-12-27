package river

import (
	"reflect"
	"testing"
)

func activateUnitFixture(s *State) { s.Version = UnitEconomySaveVersion; s.UnitEconomy = true }
func TestUnitProductionAllCropYields(t *testing.T) {
	p, d := At(59, 94), At(1, 0)
	for _, c := range Crops() {
		t.Run(c.Name(), func(t *testing.T) {
			s := New()
			activateUnitFixture(s)
			s.Economy.Bag = map[FarmItem]int{}
			s.Fields[p.ID()] = Plot{Planted: true, Crop: c, Growth: 1}
			item := ProduceItem(c)
			qty := s.ItemYield(item)
			if s.Use(Reap, p, d, 0) != 1 || s.BagQty(item) != qty || s.Harvest != 1 {
				t.Fatal(c, s.BagQty(item), qty, s.Fields[p.ID()])
			}
			if c.Orchard() && !s.Fields[p.ID()].Planted {
				t.Fatal("lost orchard")
			}
			if s.Use(Reap, p, d, 0) != 0 {
				t.Fatal("duplicate harvest")
			}
		})
	}
}
func TestUnitProductionWholePenCycle(t *testing.T) {
	s, _ := siloFixture(t, 1)
	enableLivestockScheduler(s)
	activateUnitFixture(s)
	s.Minutes = 360
	i := siloPenFixture(s, Coop, At(90, 106), 3)
	o := &s.Objects[i]
	cycle := s.realtimePenCycle(Coop)
	due := s.Minutes + cycle
	for j := range o.Herd {
		o.Herd[j].LifeStage = AnimalAdult
		o.Herd[j].GrowthMeals = animalGrowthRequired(Coop)
		o.Herd[j].MatureMinute = s.Minutes
		o.Herd[j].RetireMinute = s.Minutes + animalLifespanMinutes(Coop)
		o.Herd[j].NextReadyMinute = due
	}
	o.Herd[0].Goods = 21 // one incomplete cycle short of capacity
	o.Herd[1].Goods = 20 // exact next full cycle fits
	o.Herd[2].Goods = 0
	o.Feed = 3
	before := siloBytes(t, s)
	f := s.NextPenDawn(i)
	if f.Full != 1 || f.Producing != 2 || f.Fed != 2 || !reflect.DeepEqual(before, siloBytes(t, s)) {
		t.Fatal(f)
	}
	s.Minutes = due
	s.settleRealtimePensMinute()
	if o.Herd[0].Goods != 21 || o.Herd[1].Goods != 30 || o.Herd[2].Goods != 10 || o.Feed != 1 {
		t.Fatal(o.Herd, o.Feed)
	}
	if s.PenGoodsCapacity(Barn) != 60 || s.PenGoodsYield(Barn) != 20 {
		t.Fatal("wrong cow capacity")
	}
	// A max-stack bag with a 7-unit partial space collects seven and keeps
	// the remaining goods, with no feed/timer mutation.
	s.Economy.Bag = map[FarmItem]int{EggItem: s.ItemStackLimit(EggItem)*BagSlots - 7}
	plan := s.PenCollection(i)
	if plan.ProductToBag != 7 || plan.ProductOnHand != 61 {
		t.Fatal(plan)
	}
	if got := s.CollectPenYield(i); got.ProductToBag != 7 || o.Herd[0].Goods != 14 || o.Feed != 1 {
		t.Fatal(got, o.Herd)
	}
}
func TestUnitProductionHoneyCapAndMigration(t *testing.T) {
	s := New()
	activateUnitFixture(s)
	s.Hives = &HiveState{NextHiveID: 1}
	s.Objects = append(s.Objects, Object{Kind: Hive, Foot: At(80, 110), Hive: &HiveMeta{ID: 1, Level: 1, Honey: 7, NextReadyMinute: s.Minutes + 1}}, Object{Kind: Coop, Foot: At(90, 110), Herd: []Animal{{ID: 1, Goods: 3}}}, Object{Kind: Barn, Foot: At(95, 110), Herd: []Animal{{ID: 2, Goods: 2}}})
	if err := s.MigrateUnitAnimalGoods(); err != nil {
		t.Fatal(err)
	}
	n := len(s.Objects)
	h := s.Objects[n-3].Hive
	if h.Honey != 70 || s.Objects[n-2].Herd[0].Goods != 30 || s.Objects[n-1].Herd[0].Goods != 40 {
		t.Fatal("wrong migrated quantities")
	}
	s.Minutes = h.NextReadyMinute
	s.advanceHives()
	if h.Honey != 80 || h.NextReadyMinute <= s.Minutes {
		t.Fatal(h)
	}
	v, ok := s.HiveView(1)
	if !ok || v.Capacity != 80 || v.Bees != 3 || s.HiveProduction(1) != 30 || s.HiveCapacity(2) != 120 || s.HiveCapacity(3) != 180 {
		t.Fatal(v)
	}
	if s.HiveBuildCost() != 9600 || s.HiveUpgradeCost(1) != 6400 {
		t.Fatal("wrong cost")
	}
}

func TestUnitProductionHarvestWholeLotGate(t *testing.T) {
	s := New()
	activateUnitFixture(s)
	p, d := At(59, 94), At(1, 0)
	item := ProduceItem(CropWheat)
	qty := s.ItemYield(item)
	s.Fields[p.ID()] = Plot{Planted: true, Crop: CropWheat, Growth: 1}
	s.Economy.Bag = map[FarmItem]int{item: BagSlots*s.ItemStackLimit(item) - qty + 1}
	before := s.Fields[p.ID()]
	for _, target := range s.Targets(Reap, p, d, 0) {
		if target.Cell == p && target.Status != BagFull {
			t.Fatal("preview did not gate whole lot", target)
		}
	}
	if s.Use(Reap, p, d, 0) != 0 || s.Fields[p.ID()] != before || s.Harvest != 0 {
		t.Fatal("partial harvest mutated plot")
	}
	s.Economy.Bag[item]--
	if s.Use(Reap, p, d, 0) != 1 || s.BagQty(item) != BagSlots*s.ItemStackLimit(item) {
		t.Fatal("exact fit rejected")
	}
}
