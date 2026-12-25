package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"cozyfarm.local/golang/internal/collection"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverCollectionObservedOneProfileAcrossZones(t *testing.T) {
	path := filepath.Join(t.TempDir(), "collection.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate inventory from the former build, not collection events.
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 3
	s.Economy.Shipping[r.EggItem] = 2
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	legacy := fishingReadFile(t, path)
	s, rev, err = OpenRiverObserved(path)
	if err != nil || s.Collection != nil || bytes.Contains(legacy, []byte("collectionJournal")) || !bytes.Equal(legacy, fishingReadFile(t, path)) {
		t.Fatal("legacy load invented history or wrote", err)
	}

	p := r.At(59, 94)
	s.Fields[p.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Growth: 1, Moist: 90}
	if s.Use(r.Reap, p, r.At(0, 1), 0) != 1 || !s.ProcessFarmBatch(1, 2) {
		t.Fatal("real crop and processing")
	}
	for i := range s.Objects {
		if s.Objects[i].Kind == r.Coop {
			s.Objects[i].Herd[0].Goods = 2
			if s.CollectPenYield(i).ProductToBag != 2 {
				t.Fatal("pen")
			}
			break
		}
	}
	if s.Collection.Cursor != 3 || len(s.Collection.Discoveries) != 3 || s.Economy.TransactionSeq != 0 {
		t.Fatal(s.Collection)
	}
	mill := r.Object{Kind: r.Mill, Foot: r.At(58, 104)}
	s.Stock[r.Mill] = 1
	if why := s.Place(mill, -1, true); why != "" {
		t.Fatal(why)
	}
	i := s.Index(mill.Foot)
	s.Player = mill.Door().Center()
	s.Economy.Bag[r.ProduceItem(r.CropPurpleBerry)] = 2 // pre-existing stock, not discovery
	ticket, err := s.PreviewStationStart(i, 0, r.CropPurpleBerry, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitStationStart(i, ticket); err != nil || s.Collection.Cursor != 3 || s.Economy.TransactionSeq != 1 {
		t.Fatal("escrow counted", err)
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	oldOwner := s
	spot := fishingPondForSaveTest(t, s)
	if s != oldOwner || s.Version != 2 {
		t.Fatal("travel owner")
	}
	write := func(owner *r.State) error {
		if owner != s {
			t.Fatal("copied authoritative owner")
		}
		return SaveRiverObserved(path, owner, &rev)
	}
	if ok, e := s.FishingIntroduce(true, r.FishingInput{Facing: spot.Facing}, func() (uint64, error) { return 1243, nil }, write); !ok || e != nil {
		t.Fatal(ok, e)
	}
	catch := fishingSaveTestCatch(t, s, spot, 1)
	if s.Collection.Cursor != 3 || s.Economy.TransactionSeq != 1 {
		t.Fatal("landed pending invented discovery")
	}
	if err = write(s); err != nil {
		t.Fatal(err)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil || s.Version != 2 || s.Collection.Cursor != 3 || s.Fishing.Progress.Pending == nil {
		t.Fatal("away restore", err)
	}
	priorBag := s.Economy.Bag
	s.Economy.Bag = map[r.FarmItem]int{r.RationItem: r.BagSlots * r.StackLimit}
	before := fishingStateBytes(t, s)
	if _, err = s.FishingClaim(catch.CastID); !errors.Is(err, r.ErrEconomyCapacity) || !bytes.Equal(before, fishingStateBytes(t, s)) {
		t.Fatal("full bag partial journal", err)
	}
	s.Economy.Bag = priorBag
	if _, err = s.FishingClaim(catch.CastID); err != nil || s.Economy.TransactionSeq != 2 || s.Collection.Cursor != 4 || s.Fishing.Progress.Pending != nil {
		t.Fatal("successful fish", err)
	}
	if _, e := s.FishingClaim(catch.CastID); !errors.Is(e, r.ErrFishingStale) {
		t.Fatal(e)
	}
	// Normal acquisition is RAM-only until the observed save boundary.
	oldDisk, _, e := OpenRiverObserved(path)
	if e != nil || oldDisk.Collection.Cursor != 3 || oldDisk.Fishing.Progress.Pending == nil {
		t.Fatal("premature persisted fish", e)
	}
	if err = write(s); err != nil {
		t.Fatal(err)
	}
	s.Advance(60)
	s.Player = r.At(19, 10).Center()
	if ok, e := s.ObserveCollection("meadow-gold", true, true, write); !ok || e != nil || s.Collection.Cursor != 5 || s.Economy.TransactionSeq != 2 {
		t.Fatal("nature observed save", ok, e)
	}
	// Two windows share the exact prior durable revision. Only first claim can publish.
	stale, staleRev, e := OpenRiverObserved(path)
	if e != nil {
		t.Fatal(e)
	}
	staleJSON := fishingStateBytes(t, stale)
	coins := s.Coins
	if ok, e := s.ClaimCollectionMilestone("animals:25", true, true, write); !ok || e != nil || s.Coins != coins+5 || s.Economy.TransactionSeq != 3 || s.Collection.Cursor != 5 {
		t.Fatal(ok, e)
	}
	disk := fishingReadFile(t, path)
	if ok, e := stale.ClaimCollectionMilestone("animals:25", true, true, func(owner *r.State) error { return SaveRiverObserved(path, owner, &staleRev) }); ok || !errors.Is(e, ErrRiverSaveConflict) || !bytes.Equal(staleJSON, fishingStateBytes(t, stale)) || !bytes.Equal(disk, fishingReadFile(t, path)) {
		t.Fatal("stale rollback", ok, e)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil || !s.Collection.Milestones["animals:25"].Claimed || s.Coins != coins+5 || s.Version != 2 {
		t.Fatal("claim reload", err)
	}
	if ok, e := s.ClaimCollectionMilestone("animals:25", true, true, write); ok || !errors.Is(e, collection.ErrClaimed) {
		t.Fatal(ok, e)
	}
	s.Player = r.TownExit().Center()
	if !s.TryTravel() || s.Version != 1 {
		t.Fatal("farm return")
	}
	s.Player = mill.Door().Center()
	tx, e := s.PreviewStationCollect(s.Index(mill.Foot), 1)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.CommitStationCollect(s.Index(mill.Foot), tx); e != nil || s.Collection.Cursor != 6 || s.Economy.TransactionSeq != 4 {
		t.Fatal("actual timed output", e)
	}
	journal := s.Collection
	if err = write(s); err != nil {
		t.Fatal(err)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil || s.Version != 1 || !reflect.DeepEqual(s.Collection, journal) {
		t.Fatal("v1 restore", err)
	}
	if _, rod, e := s.FishingStatus(); !rod || e != nil {
		t.Fatal("canonical fish binding", e)
	}
}

func TestRiverCollectionUnknownSchemaAndFutureJournalRefused(t *testing.T) {
	s := r.New()
	p := r.At(59, 94)
	s.Fields[p.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Growth: 1, Moist: 90}
	if s.Use(r.Reap, p, r.At(0, 1), 0) != 1 {
		t.Fatal("harvest")
	}
	for _, edit := range []func(*collection.State){func(p *collection.State) { p.Schema = 999 }, func(p *collection.State) { p.LastMinute = s.Minutes + 1 }} {
		raw := fishingStateBytes(t, s)
		var changed r.State
		if err := json.Unmarshal(raw, &changed); err != nil {
			t.Fatal(err)
		}
		edit(changed.Collection)
		if _, err := decodeRiver(fishingStateBytes(t, &changed)); !errors.Is(err, collection.ErrState) {
			t.Fatal("malformed journal accepted", err)
		}
	}
}

func TestRiverCollectionAnimalPayoutAcrossObservedReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "collection-animals.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	write := func(owner *r.State) error { return SaveRiverObserved(path, owner, &rev) }
	pens := map[r.Kind]int{}
	for i, o := range s.Objects {
		if o.Kind == r.Coop || o.Kind == r.Barn {
			pens[o.Kind] = i
		}
	}
	if len(pens) != 2 {
		t.Fatal("missing starter pens")
	}
	take := func(kind r.Kind) {
		i := pens[kind]
		s.Objects[i].Herd[0].Goods = 1
		if got := s.CollectPenYield(i).ProductToBag; got != 1 {
			t.Fatalf("collect %v = %d", kind, got)
		}
	}
	reopen := func() {
		t.Helper()
		s, rev, err = OpenRiverObserved(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	coins := s.Coins
	take(r.Coop)
	if err := write(s); err != nil {
		t.Fatal(err)
	}
	reopen()
	g := s.CollectionGroups(true)[1]
	if g.ID != "animals" || g.Discovered != 1 || g.Total != 2 || len(g.Milestones) != 3 ||
		!g.Milestones[0].Earned || g.Milestones[0].Coins != 5 ||
		!g.Milestones[1].Earned || g.Milestones[1].Coins != 10 ||
		g.Milestones[2].Earned || g.Milestones[2].Coins != 15 {
		t.Fatalf("animal progress after reload: %+v", g)
	}
	for _, id := range []string{"animals:25", "animals:50"} {
		if ok, err := s.ClaimCollectionMilestone(id, true, true, write); !ok || err != nil {
			t.Fatal(id, ok, err)
		}
		reopen()
		if ok, err := s.ClaimCollectionMilestone(id, true, true, write); ok || !errors.Is(err, collection.ErrClaimed) {
			t.Fatal("already claimed", id, ok, err)
		}
	}
	take(r.Coop)
	if s.Coins != coins+15 || len(s.Collection.Milestones) != 2 {
		t.Fatalf("repeat egg changed 100%% milestone: %d %+v", s.Coins-coins, s.Collection)
	}
	take(r.Barn)
	if ok, err := s.ClaimCollectionMilestone("animals:100", true, true, write); !ok || err != nil {
		t.Fatal(ok, err)
	}
	reopen()
	if s.Coins != coins+30 || !s.Collection.Milestones["animals:100"].Claimed {
		t.Fatal("wrong reward after milk and reload", s.Coins-coins, s.Collection)
	}
}
