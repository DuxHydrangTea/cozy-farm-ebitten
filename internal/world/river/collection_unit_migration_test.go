package river

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/collection"
	"cozyfarm.local/golang/internal/realtime"
)

func unitJournalLegacyV11(t *testing.T) *State {
	t.Helper()
	rt, err := New().StageRealtimeMigration(time.Date(2026, 12, 27, 1, 0, 0, 0, time.UTC), realtime.Vietnam, DefaultRealtimeProductionRules())
	if err != nil {
		t.Fatal(err)
	}
	s, err := rt.StageLivestockMigration()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func unitJournalSnapshot(t *testing.T, s *State) []byte {
	t.Helper()
	b, err := json.Marshal(s.Collection)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func unitJournalAcquire(t *testing.T, s *State, source collection.Source, items ...ItemAmount) {
	t.Helper()
	next, err := s.planCollectionAcquisition(source, items)
	if err != nil || next == nil {
		t.Fatal("acquisition", err)
	}
	s.installCollection(next)
}

func TestUnitCollectionV11ToV12HistoryClaimAndAcquisition(t *testing.T) {
	old := unitJournalLegacyV11(t)
	// Synthetic acquisitions through the authoritative journal adapter,
	// matching actual legacy producer amounts. No inferred bag history.
	unitJournalAcquire(t, old, collection.Harvest, ItemAmount{ProduceItem(CropWheat), 2}, ItemAmount{ProduceItem(CropTomato), 1})
	unitJournalAcquire(t, old, collection.Animal, ItemAmount{EggItem, 3})
	unitJournalAcquire(t, old, collection.Fishing, ItemAmount{CommonFishItem, 2})
	unitJournalAcquire(t, old, collection.Processing, ItemAmount{FlourItem, 1})
	old.Collection.Discoveries["legacy.unknown"] = collection.Discovery{Category: "removed", FirstDay: 1, Quantity: 7}
	if err := old.validateCollectionState(); err != nil {
		t.Fatal(err)
	}
	writerCalls := 0
	write := func(*State) error { writerCalls++; return nil }
	money := old.Coins
	if ok, err := old.ClaimCollectionMilestone("animals:25", true, false, write); !ok || err != nil || old.Coins != money+5 {
		t.Fatal("legacy claim", ok, err, old.Coins)
	}
	before := unitJournalSnapshot(t, old)
	oldCursor, oldSeq := old.Collection.Cursor, old.Economy.TransactionSeq
	if old.UnitEconomyActive() || old.Version != LivestockSaveVersion || old.Collection.Schema != collection.SchemaVersion {
		t.Fatal("legacy changed")
	}
	if err := old.MigrateUnitCollection(); !errors.Is(err, collection.ErrState) || !bytes.Equal(before, unitJournalSnapshot(t, old)) {
		t.Fatal("unmarked old journal migrated", err)
	}

	// L1 owns all other ledgers and installs this flag on a detached
	// candidate before calling MigrateUnitCollection. Exercise the exact
	// helper here without invoking unrelated migration components.
	next, err := detachedRealtimeState(old)
	if err != nil {
		t.Fatal(err)
	}
	next.Version = UnitEconomySaveVersion
	next.UnitEconomy = true
	if !next.UnitEconomyActive() {
		t.Fatal("expected marked V12")
	}
	if err = next.MigrateUnitCollection(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, unitJournalSnapshot(t, old)) {
		t.Fatal("V11 source changed")
	}
	if next.Collection.Schema != collection.UnitSchemaVersion || next.Collection.Cursor != oldCursor || next.Economy.TransactionSeq != oldSeq || next.Collection.LastMinute != old.Collection.LastMinute || !reflect.DeepEqual(next.Collection.ObservedOn, old.Collection.ObservedOn) {
		t.Fatal("identity or chronology lost")
	}
	for id, want := range map[string]uint64{"crop.wheat": 200, "crop.tomato": 50, "animal.egg": 30, "fish.common": 2, "food.flour": 1, "legacy.unknown": 7} {
		d, ok := next.Collection.Discoveries[id]
		if !ok || d.Quantity != want || d.Category != old.Collection.Discoveries[id].Category || d.FirstDay != old.Collection.Discoveries[id].FirstDay {
			t.Fatalf("%s: %+v want %d", id, d, want)
		}
	}
	for id, m := range old.Collection.Milestones {
		n := next.Collection.Milestones[id]
		if n.Claimed != m.Claimed || n.Reward.Coins != m.Reward.Coins*100 || n.EarnedDay != m.EarnedDay || n.EarnedCount != m.EarnedCount || n.TotalAtEarn != m.TotalAtEarn {
			t.Fatalf("milestone %s changed %+v %+v", id, m, n)
		}
	}
	once := unitJournalSnapshot(t, next)
	if err = next.MigrateUnitCollection(); err != nil || !bytes.Equal(once, unitJournalSnapshot(t, next)) {
		t.Fatal("double conversion", err)
	}
	if err = next.validateCollectionState(); err != nil {
		t.Fatal("invalid V12 journal", err)
	}
	group := collectionGroupForTest(t, next, "animals", false)
	if group.Discovered != 1 || group.Total != 2 || group.Milestones[0].Coins != 500 || !group.Milestones[0].Claimed || group.Milestones[1].Coins != 1000 || group.Milestones[1].Claimed || group.Milestones[2].Earned {
		t.Fatal("wrong V12 projection", group)
	}
	if ok, err := next.ClaimCollectionMilestone("animals:25", true, false, write); ok || !errors.Is(err, collection.ErrClaimed) {
		t.Fatal("claim replay", ok, err)
	}
	// The existing pending 50% reward pays x100 and does not affect discovery
	// count/cursor. A second claim must not invoke the writer.
	cash := next.Coins
	if ok, err := next.ClaimCollectionMilestone("animals:50", true, false, write); !ok || err != nil || next.Coins != cash+1000 || next.Economy.TransactionSeq != oldSeq+1 || next.Collection.Cursor != oldCursor {
		t.Fatal("migrated pending payout", ok, err, next.Coins)
	}
	if ok, err := next.ClaimCollectionMilestone("animals:50", true, false, write); ok || !errors.Is(err, collection.ErrClaimed) || writerCalls != 2 {
		t.Fatal("duplicate writer", ok, err, writerCalls)
	}

	// Repeated acquired physical units cannot increase the unique progress
	// threshold or earn duplicate rewards. A new item earns only its own.
	unitJournalAcquire(t, next, collection.Animal, ItemAmount{EggItem, 10})
	if next.Collection.Discoveries["animal.egg"].Quantity != 40 || len(next.Collection.Milestones) != len(old.Collection.Milestones) || collectionGroupForTest(t, next, "animals", false).Discovered != 1 || next.Collection.Cursor != oldCursor+1 {
		t.Fatal("repeat acquisition inflated progress")
	}
	unitJournalAcquire(t, next, collection.Animal, ItemAmount{MilkItem, 20})
	if next.Collection.Discoveries["animal.milk"].Quantity != 20 || next.Collection.Milestones["animals:100"].Reward.Coins != 1500 || next.Collection.Cursor != oldCursor+2 || next.Collection.Schema != collection.UnitSchemaVersion {
		t.Fatal("new V12 acquisition reward")
	}
	if err = next.validateCollectionState(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, unitJournalSnapshot(t, old)) {
		t.Fatal("source alias after gameplay")
	}
}

func TestUnitCollectionV12FirstEventAndOverflowRollback(t *testing.T) {
	s := unitJournalLegacyV11(t)
	s.Version = UnitEconomySaveVersion
	s.UnitEconomy = true
	if err := s.MigrateUnitCollection(); err != nil || s.Collection != nil {
		t.Fatal("nil journal manufactured", err)
	}
	group := collectionGroupForTest(t, s, "animals", false)
	if group.Milestones[0].Coins != 500 || group.Discovered != 0 || s.Collection != nil {
		t.Fatal("nil read changed state", group)
	}
	unitJournalAcquire(t, s, collection.Animal, ItemAmount{EggItem, 10})
	if s.Collection.Schema != collection.UnitSchemaVersion || s.Collection.Discoveries["animal.egg"].Quantity != 10 || s.Collection.Milestones["animals:25"].Reward.Coins != 500 {
		t.Fatal("first acquisition wrong")
	}
	s = unitJournalLegacyV11(t)
	unitJournalAcquire(t, s, collection.Harvest, ItemAmount{ProduceItem(CropWheat), 1})
	d := s.Collection.Discoveries["crop.wheat"]
	d.Quantity = math.MaxUint64
	s.Collection.Discoveries["crop.wheat"] = d
	before := unitJournalSnapshot(t, s)
	prior := s.Collection
	s.Version = UnitEconomySaveVersion
	s.UnitEconomy = true
	if err := s.MigrateUnitCollection(); !errors.Is(err, collection.ErrQuantity) || prior != s.Collection || !bytes.Equal(before, unitJournalSnapshot(t, s)) {
		t.Fatal("overflow published partially", err)
	}
}
