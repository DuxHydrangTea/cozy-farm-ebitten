package river

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"cozyfarm.local/golang/internal/collection"
)

func collectionGroupForTest(t *testing.T, s *State, id string, nature bool) CollectionGroupView {
	t.Helper()
	for _, g := range s.CollectionGroups(nature) {
		if g.ID == id {
			return g
		}
	}
	t.Fatal("missing collection group", id)
	return CollectionGroupView{}
}

func TestCollectionRegisteredCatalogOwnershipProjection(t *testing.T) {
	s := New()
	s.Economy.Bag[ProduceItem(CropWheat)] = 9
	s.Economy.Shipping[EggItem] = 2
	s.Harvest = 12
	for _, nature := range []bool{false, true} {
		want := []int{28, 2, 4, 3}
		if nature {
			want = append(want, 4)
		}
		groups := s.CollectionGroups(nature)
		if len(groups) != len(want) {
			t.Fatal(groups)
		}
		for i, g := range groups {
			if g.Total != want[i] || g.Discovered != 0 || len(g.Entries) != g.Total || len(g.Milestones) != 3 {
				t.Fatal(g)
			}
			for _, r := range g.Entries {
				if r.Name != "" || r.Item != -1 || r.IconKey != "" || r.Quantity != 0 || r.FirstDay != 0 || r.Discovered {
					t.Fatal("fabricated history", r)
				}
				wanted := r.ID == "crop.wheat" || r.ID == "animal.egg"
				if r.CurrentlyOwned != wanted {
					t.Fatal("ownership", r)
				}
			}
		}
	}
	if s.Collection != nil {
		t.Fatal("reading older save produced history")
	}
	if ok, err := s.ClaimCollectionMilestone("crops:25", true, true, func(*State) error { t.Fatal("unearned writer"); return nil }); ok || !errors.Is(err, collection.ErrNotEarned) {
		t.Fatal(ok, err)
	}
}

func TestCollectionHarvestAndPartialPenActualCommit(t *testing.T) {
	s := New()
	s.Economy.Bag = map[FarmItem]int{}
	dir := At(0, 1)
	p := At(59, 94)
	s.Fields[p.ID()] = Plot{Planted: true, Crop: CropWheat, Growth: 1, Moist: 100}
	if n := s.Use(Reap, p, dir, 0); n != 1 || s.BagQty(ProduceItem(CropWheat)) != 1 || s.Fields[p.ID()].Planted || s.Collection.Cursor != 1 {
		t.Fatal(n, s.Collection)
	}
	// A failed harvest must not consume ripe orchard or sequence.
	q := At(59, 95)
	s.Fields[q.ID()] = Plot{Planted: true, Crop: CropApple, Growth: 1, Moist: 100}
	s.Economy.Bag = map[FarmItem]int{RationItem: BagSlots * StackLimit}
	old := s.Collection
	if n := s.Use(Reap, q, dir, 0); n != 0 || s.Collection != old || s.Fields[q.ID()].Growth != 1 {
		t.Fatal("full bag harvest", n)
	}
	s.Economy.Bag = map[FarmItem]int{}
	if n := s.Use(Reap, q, dir, 0); n != 1 || s.Collection.Cursor != 2 || !s.Fields[q.ID()].Planted || s.Fields[q.ID()].Growth != orchardFruitingStart || s.Collection.Discoveries["crop.apple"].Quantity != 1 {
		t.Fatal("orchard", n, s.Collection)
	}
	pen := -1
	for i, o := range s.Objects {
		if o.Kind == Coop {
			pen = i
			break
		}
	}
	if pen < 0 {
		t.Fatal("starter coop")
	}
	s.Objects[pen].Herd[0].Goods = 3
	s.Objects[pen].Herd[1].Goods = 2
	s.Objects[pen].LegacyGoods = 2
	s.Economy.Bag = map[FarmItem]int{RationItem: (BagSlots - 1) * StackLimit, EggItem: StackLimit - 1}
	got := s.CollectPenYield(pen)
	if got.ProductToBag != 1 || got.LegacyToBag != 0 || s.Collection.Cursor != 3 || s.Collection.Discoveries["animal.egg"].Quantity != 1 {
		t.Fatal("partial", got, s.Collection)
	}
	if _, ok := s.Collection.Milestones["animals:25"]; !ok {
		t.Fatal("small category 25")
	}
	if _, ok := s.Collection.Milestones["animals:50"]; !ok {
		t.Fatal("small category 50")
	}
	if _, ok := s.Collection.Milestones["animals:100"]; ok {
		t.Fatal("premature 100")
	}
	old = s.Collection
	if got = s.CollectPenYield(pen); got.Taken() != 0 || s.Collection != old {
		t.Fatal("empty capacity", got)
	}
	s.Economy.Bag = map[FarmItem]int{}
	got = s.CollectPenYield(pen)
	if got.ProductToBag != 4 || got.LegacyToBag != 2 || s.Collection.Discoveries["animal.egg"].Quantity != 5 || s.Collection.Cursor != 4 || s.Economy.TransactionSeq != 0 {
		t.Fatal("later product/legacy", got, s.Collection)
	}
}

func TestCollectionInstantTimedDistinctCommitSeams(t *testing.T) {
	s, i := legacyBatchTestStation(t, Mill)
	s.Economy.Bag = map[FarmItem]int{ProduceItem(CropWheat): 3, MilkItem: 1, ProduceItem(CropPurpleBerry): 2, ProduceItem(CropApple): 2}
	if !s.ProcessFarmBatch(0, 1) || s.Collection != nil {
		t.Fatal("ration should not count")
	}
	if !s.ProcessFarmBatch(1, 2) || !s.ProcessFarmBatch(2, 1) || s.Collection.Cursor != 2 || s.Collection.Discoveries["food.flour"].Quantity != 2 || s.Collection.Discoveries["food.cheese"].Quantity != 1 || s.Economy.TransactionSeq != 0 {
		t.Fatal(s.Collection)
	}
	for kind, crop := range []Crop{CropPurpleBerry, CropApple} {
		tx, err := s.PreviewStationStart(i, kind, crop, 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.CommitStationStart(i, tx); err != nil {
			t.Fatal(err)
		}
	}
	if s.Collection.Cursor != 2 || s.Economy.TransactionSeq != 2 {
		t.Fatal("start discovered output")
	}
	s.Advance(105)
	s.Economy.Bag = map[FarmItem]int{RationItem: BagSlots * StackLimit}
	if _, err := s.PreviewStationCollect(i, 1); !errors.Is(err, ErrEconomyCapacity) || s.Collection.Cursor != 2 || len(s.ProcessingJobs(i)) != 2 {
		t.Fatal("full timed bag", err)
	}
	s.Economy.Bag = map[FarmItem]int{}
	for id := uint64(1); id <= 2; id++ {
		tx, err := s.PreviewStationCollect(i, id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.CommitStationCollect(i, tx); err != nil {
			t.Fatal(err)
		}
		if _, err = s.CommitStationCollect(i, tx); err == nil {
			t.Fatal("replayed job")
		}
	}
	if s.Collection.Cursor != 4 || s.Economy.TransactionSeq != 4 || s.Collection.Discoveries["food.berry-jam"].Quantity != 1 || s.Collection.Discoveries["food.fruit-juice"].Quantity != 1 {
		t.Fatal(s.Collection)
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestCollectionObservationAndWalletKeepCanonicalFishingOwner(t *testing.T) {
	s := New()
	enterVillage(t, s)
	s.Player = At(32, 119).Center()
	if ok, err := s.FishingIntroduce(true, FishingInput{Facing: FishNorth}, func() (uint64, error) { return 1234, nil }, func(owner *State) error {
		if owner != s {
			t.Fatal("copied owner")
		}
		return owner.Validate()
	}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	rod, owner := s.Fishing, s.fishingRuntime.live
	s.Player = At(19, 10).Center()
	s.Advance(59)
	o := s.CollectionObservations(true)
	if len(o) != 1 || o[0].ID != "meadow-gold" {
		t.Fatal("06:59 visibility", o)
	}
	s.Advance(1)
	o = s.CollectionObservations(true)
	if len(o) != 2 || o[0].ID != "meadow-gold" || o[1].ID != "garden-butterfly" || len(s.CollectionObservations(false)) != 0 {
		t.Fatal("shared choice or asset gate", o)
	}
	writeErr := errors.New("injected writer refusal")
	write := func(got *State) error {
		if got != s || got.Fishing != rod || got.fishingRuntime.live != owner {
			t.Fatal("changed owner")
		}
		return got.Validate()
	}
	if ok, err := s.ObserveCollection("garden-butterfly", true, false, write); ok || err == nil || s.Collection != nil {
		t.Fatal("unready assets discovered", ok, err)
	}
	if ok, err := s.ObserveCollection("garden-butterfly", true, true, func(got *State) error {
		if e := write(got); e != nil {
			t.Fatal(e)
		}
		return writeErr
	}); ok || !errors.Is(err, writeErr) || s.Collection != nil {
		t.Fatal("observation rollback", ok, err)
	}
	if ok, err := s.ObserveCollection("garden-butterfly", true, true, write); !ok || err != nil || s.Collection.Cursor != 1 || s.Economy.TransactionSeq != 0 {
		t.Fatal("observed", ok, err)
	}
	old := s.Collection
	if ok, err := s.ObserveCollection("garden-butterfly", true, true, write); ok || !errors.Is(err, collection.ErrAlreadyObserved) || s.Collection != old {
		t.Fatal("duplicate", ok, err)
	}
	if ok, err := s.ClaimCollectionMilestone("nature:25", true, false, write); ok || !errors.Is(err, collection.ErrDisabled) {
		t.Fatal("feature-disabled claim", ok, err)
	}
	s.Coins = math.MaxInt - 2
	if ok, err := s.ClaimCollectionMilestone("nature:25", true, true, write); ok || !errors.Is(err, collection.ErrWalletCapacity) || s.Collection != old {
		t.Fatal("cap", ok, err)
	}
	s.Coins = math.MaxInt - 3
	before := s.Economy.Bag
	if ok, err := s.ClaimCollectionMilestone("nature:25", true, true, func(got *State) error {
		if e := write(got); e != nil {
			t.Fatal(e)
		}
		if got.Coins != math.MaxInt || got.Economy.TransactionSeq != 1 || !got.Collection.Milestones["nature:25"].Claimed {
			t.Fatal("unstaged claim")
		}
		return writeErr
	}); ok || !errors.Is(err, writeErr) || s.Coins != math.MaxInt-3 || s.Economy.TransactionSeq != 0 || s.Collection != old || !reflect.DeepEqual(s.Economy.Bag, before) {
		t.Fatal("claim rollback", ok, err)
	}
	if ok, err := s.ClaimCollectionMilestone("nature:25", true, true, write); !ok || err != nil || s.Coins != math.MaxInt || s.Economy.TransactionSeq != 1 || s.Collection.Cursor != 1 {
		t.Fatal("claim exact cap", ok, err)
	}
	if ok, err := s.ClaimCollectionMilestone("nature:25", true, true, write); ok || !errors.Is(err, collection.ErrClaimed) {
		t.Fatal("already claimed", ok, err)
	}
	if _, rodOK, err := s.FishingStatus(); !rodOK || err != nil {
		t.Fatal("fishing broken", err)
	}
}

func TestCollectionRewardProjectionAllGroups(t *testing.T) {
	want := map[string][3]int{
		"crops": {10, 25, 50}, "animals": {5, 10, 15}, "processed": {10, 25, 50},
		"fish": {10, 25, 50}, "nature": {3, 5, 10},
	}
	var entries, milestones, coins int
	for _, g := range New().CollectionGroups(true) {
		tiers, ok := want[g.ID]
		if !ok || len(g.Milestones) != len(tiers) {
			t.Fatalf("unexpected group: %s", g.ID)
		}
		delete(want, g.ID)
		entries += g.Total
		for i, m := range g.Milestones {
			if m.Coins != tiers[i] || m.Earned || m.Claimed {
				t.Fatalf("%s: %+v want %d unearned", g.ID, m, tiers[i])
			}
			coins += m.Coins
			milestones++
		}
	}
	if len(want) != 0 || entries != 41 || milestones != 15 || coins != 303 {
		t.Fatalf("missing=%v entries=%d milestones=%d coins=%d", want, entries, milestones, coins)
	}
}
