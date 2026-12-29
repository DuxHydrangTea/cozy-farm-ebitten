package river

import (
	"errors"
	"testing"
)

func TestXPProductPenDrainPartialAndLegacy(t *testing.T) {
	for _, tc := range []struct {
		kind Kind
		item FarmItem
		want int64
	}{{Coop, EggItem, 12}, {Barn, MilkItem, 14}} {
		s, i := testCollectPen(t, tc.kind)
		// Different quantities / an already empty animal must not change XP.
		s.Objects[i].Herd = []Animal{{ID: 7, Goods: 3}, {ID: 8, Goods: 0}, {ID: 9, Goods: 2}}
		s.Objects[i].LegacyGoods = 5
		s.Economy.Bag = map[FarmItem]int{StoneItem: (BagSlots - 1) * StackLimit, tc.item: StackLimit - 2}
		s.PenCollection(i)
		if s.TotalXP != 0 {
			t.Fatal("preview earned XP")
		}
		if p := s.CollectPenYield(i); p.ProductToBag != 2 || s.TotalXP != 0 {
			t.Fatalf("partial drain %+v XP=%d", p, s.TotalXP)
		}
		if s.CollectPen(i) || s.TotalXP != 0 {
			t.Fatal("full-bag retry earned XP")
		}
		// Room for one unit completes only animal 7.
		s.Economy.Bag[tc.item]--
		if p := s.CollectPenYield(i); p.ProductToBag != 1 || s.TotalXP != tc.want {
			t.Fatalf("last drain %+v XP=%d want %d", p, s.TotalXP, tc.want)
		}
		// Leave only a legacy stack slot available; never credit these goods.
		s.Economy.Bag = map[FarmItem]int{StoneItem: (BagSlots - 1) * StackLimit, LegacyItem: StackLimit - 5}
		if p := s.CollectPenYield(i); p.ProductToBag != 0 || p.LegacyToBag != 5 || s.TotalXP != tc.want {
			t.Fatalf("legacy drain %+v XP=%d", p, s.TotalXP)
		}
		s.Economy.Bag = map[FarmItem]int{}
		if p := s.CollectPenYield(i); p.ProductToBag != 2 || s.TotalXP != 2*tc.want {
			t.Fatalf("second animal %+v XP=%d", p, s.TotalXP)
		}
		if s.CollectPen(i) || s.TotalXP != 2*tc.want {
			t.Fatal("empty retry earned XP")
		}
	}
}

func TestXPProductPenNormalCatalogNotQAClock(t *testing.T) {
	s, i := testCollectPen(t, Coop)
	rules := DefaultRealtimeProductionRules()
	rules.HenCycleMinutes = 1 // Qa-only timing, not a different XP economy.
	s.RealtimeRules = &rules
	s.Objects[i].Herd = []Animal{{ID: 1, Goods: 1}, {ID: 2, Goods: 3}}
	s.Economy.Bag = map[FarmItem]int{}
	if p := s.CollectPenYield(i); p.ProductToBag != 4 || s.TotalXP != 24 {
		t.Fatalf("bulk animal reward %+v XP=%d", p, s.TotalXP)
	}
}

func TestXPProductHiveOnlyCommittedWholeDrain(t *testing.T) {
	s := cleanPastureFixture(t)
	s.Coins = 600
	hiveDo(t, s, HiveActionRequest{Action: HiveBuy, Quantity: 1})
	req := HiveActionRequest{Action: HivePlace}
	req.ToCell = hiveSpot(t, s, req)
	v := hiveDo(t, s, req).Hive
	s.Player = v.Cell.Add(1, 0).Center()
	hiveDo(t, s, HiveActionRequest{Action: HiveUpgrade, HiveID: v.ID, FromCell: v.Cell})
	s.Advance(3 * Day)
	if s.TotalXP != 0 {
		t.Fatal("buy/place/upgrade/time earned XP")
	}
	collect := HiveActionRequest{Action: HiveCollect, HiveID: v.ID, FromCell: v.Cell}
	s.Economy.Bag = map[FarmItem]int{EggItem: BagSlots * StackLimit}
	if _, err := s.BeginHiveAction(collect); err == nil || s.TotalXP != 0 {
		t.Fatal("full bag hive granted XP")
	}
	s.Economy.Bag = map[FarmItem]int{}
	tk, err := s.BeginHiveAction(collect)
	if err != nil || s.TotalXP != 0 {
		t.Fatal("preview", err)
	}
	tk.Cancel()
	if _, err = s.CommitHiveAction(tk); err == nil || s.TotalXP != 0 {
		t.Fatal("cancel granted XP")
	}
	v = hiveDo(t, s, collect).Hive
	if v.Honey != 0 || s.TotalXP != 12 {
		t.Fatalf("hive backlog should be one award, XP=%d", s.TotalXP)
	}
	if _, err = s.BeginHiveAction(collect); err == nil || s.TotalXP != 12 {
		t.Fatal("empty hive granted XP")
	}
	s.Advance(v.NextReadyMinute - s.Minutes)
	if s.TotalXP != 12 {
		t.Fatal("tick granted XP")
	}
	hiveDo(t, s, collect)
	if s.TotalXP != 24 {
		t.Fatal("next distinct drain missing award", s.TotalXP)
	}
}

func TestXPProductInstantBulkEqualsSingle(t *testing.T) {
	makeState := func() *State {
		s := New()
		s.Economy.Bag = map[FarmItem]int{ProduceItem(CropWheat): 5}
		return s
	}
	bulk, single := makeState(), makeState()
	if !bulk.ProcessFarmBatch(0, 5) || bulk.TotalXP != 25 {
		t.Fatal("instant bulk", bulk.TotalXP)
	}
	for range 5 {
		if !single.ProcessFarm(0) {
			t.Fatal("single process failed")
		}
	}
	if single.TotalXP != bulk.TotalXP || single.BagQty(RationItem) != 15 {
		t.Fatal("instant batches differ", single.TotalXP)
	}
	if bulk.ProcessFarmBatch(0, 1) || bulk.ProcessFarmBatch(0, 0) || bulk.TotalXP != 25 {
		t.Fatal("invalid or exhausted input earned XP")
	}
}

func TestXPProductTimedStationAndKitchenNoRetry(t *testing.T) {
	s, i := legacyBatchTestStation(t, Mill)
	s.Economy.Bag = map[FarmItem]int{ProduceItem(CropPurpleBerry): 6}
	start, err := s.PreviewStationStart(i, 0, CropPurpleBerry, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CommitStationStart(i, start); err != nil || s.TotalXP != 0 {
		t.Fatal("start", err, s.TotalXP)
	}
	id := start.Job().ID
	if _, err := s.PreviewStationCollect(i, id); !errors.Is(err, ErrProcessingNotReady) || s.TotalXP != 0 {
		t.Fatal("early", err)
	}
	s.Advance(start.Job().ReadyMinute - s.Minutes)
	if s.TotalXP != 0 {
		t.Fatal("timer granted XP")
	}
	s.Economy.Bag = map[FarmItem]int{StoneItem: BagSlots * StackLimit}
	if _, err := s.PreviewStationCollect(i, id); !errors.Is(err, ErrEconomyCapacity) || s.TotalXP != 0 {
		t.Fatal("full bag", err)
	}
	s.Economy.Bag = map[FarmItem]int{}
	tk, err := s.PreviewStationCollect(i, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitStationCollect(i, tk); err != nil || s.TotalXP != 18 || s.BagQty(BerryJamItem) != 3 {
		t.Fatal("station collect", err, s.TotalXP)
	}
	if _, err = s.CommitStationCollect(i, tk); err == nil || s.TotalXP != 18 {
		t.Fatal("station retry", err)
	}

	k := kitchenState(t)
	ks, err := k.PreviewKitchenStart(CookingOmelette, []FarmItem{EggItem}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.CommitKitchen(ks); err != nil || k.TotalXP != 0 {
		t.Fatal("kitchen start", err)
	}
	k.Advance(ks.Job().ReadyMinute - k.Minutes)
	kc, err := k.PreviewKitchenCollect(ks.Job().ID)
	if err != nil || k.TotalXP != 0 {
		t.Fatal("kitchen preview", err)
	}
	if _, err = k.CommitKitchen(kc); err != nil || k.TotalXP != 30 || k.BagQty(OmeletteItem) != 5 {
		t.Fatal("kitchen collect", err, k.TotalXP)
	}
	if _, err = k.CommitKitchen(kc); err == nil || k.TotalXP != 30 {
		t.Fatal("kitchen retry", err)
	}
}

func TestXPProductProcessingDurationCatalogNotTimestamp(t *testing.T) {
	for _, tc := range []struct {
		id   string
		want int64
	}{{"omelette", 20}, {"fruit_tart", 45}, {"untracked-old-recipe", 0}} {
		j := ProcessingJob{RecipeID: tc.id, StartMinute: -1, ReadyMinute: 9000, Batch: 5}
		if got := processingXPCycleMinutes(j); got != tc.want {
			t.Fatalf("%s got %d want %d", tc.id, got, tc.want)
		}
	}
	for kind := 0; kind < 2; kind++ {
		for _, crop := range TimedRecipeCrops(kind) {
			d, _ := TimedRecipe(kind, crop)
			j := ProcessingJob{RecipeID: d.ID, StartMinute: -1, ReadyMinute: 99, Batch: 2}
			if got := processingXPCycleMinutes(j); got != int64(d.DurationMinutes) {
				t.Fatal("catalog mismatch", d.ID, got)
			}
		}
	}
}
