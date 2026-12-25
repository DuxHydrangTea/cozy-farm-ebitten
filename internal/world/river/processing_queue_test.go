package river

import (
	"encoding/json"
	"errors"
	"testing"
)

func sampleTimedRecipe() RecipeDefinition {
	return RecipeDefinition{ID: "test_fixture", StationKind: TimedProcessingStationKind, IconKey: "fixture", Inputs: []ItemAmount{{EggItem, 1}, {MilkItem, 1}}, Outputs: []ItemAmount{{CheeseItem, 1}}, DurationMinutes: 60, MaxBatch: 10}
}
func TestProcessingQueueSequentialAndPersistedSnapshot(t *testing.T) {
	s := New()
	s.Economy.Bag = map[FarmItem]int{EggItem: 2, MilkItem: 2}
	q := &ProcessingQueue{StationID: "test:mill"}
	r := sampleTimedRecipe()
	first, err := q.PreviewStart(s, r, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.CommitStart(s, first); err != nil {
		t.Fatal(err)
	}
	if _, err = q.CommitStart(s, first); !errors.Is(err, ErrProcessingStale) {
		t.Fatal("double start")
	}
	next, err := q.PreviewStart(s, r, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.CommitStart(s, next); err != nil {
		t.Fatal(err)
	}
	if q.Jobs[0].ReadyMinute != 420 || q.Jobs[1].StartMinute != 420 || q.Jobs[1].ReadyMinute != 480 || s.BagQty(EggItem) != 0 || s.BagQty(MilkItem) != 0 {
		t.Fatal(q.Jobs)
	}
	if _, err = q.PreviewStart(s, r, 1); !errors.Is(err, ErrProcessingFull) {
		t.Fatal("queue full", err)
	}
	if _, err = q.PreviewCollect(s, 1); !errors.Is(err, ErrProcessingNotReady) {
		t.Fatal("early collect", err)
	}
	raw, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	var loaded ProcessingQueue
	if err = json.Unmarshal(raw, &loaded); err != nil || !loaded.Valid() {
		t.Fatal(err)
	}
	r.Outputs[0].Quantity = 99
	s.Minutes = 420
	ticket, err := loaded.PreviewCollect(s, 1)
	if err != nil {
		t.Fatal(err)
	}
	event, err := loaded.CommitCollect(s, ticket)
	if err != nil || event.Transaction.EventKind != EventItemProcessed || s.BagQty(CheeseItem) != 1 {
		t.Fatal(event, err)
	}
	if _, err = loaded.CommitCollect(s, ticket); !errors.Is(err, ErrProcessingStale) {
		t.Fatal("double collect", err)
	}
	s.Minutes = 480
	ticket, err = loaded.PreviewCollect(s, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = loaded.CommitCollect(s, ticket); err != nil || s.BagQty(CheeseItem) != 2 || len(loaded.Jobs) != 0 || loaded.NextID != 2 {
		t.Fatal(err, loaded)
	}
}
func TestProcessingQueueFullBagAndStalePreview(t *testing.T) {
	s := New()
	s.Economy.Bag = map[FarmItem]int{EggItem: 1, MilkItem: 1, StoneItem: 34 * StackLimit}
	q := &ProcessingQueue{StationID: "test:mill"}
	r := sampleTimedRecipe()
	start, err := q.PreviewStart(s, r, 1)
	if err != nil {
		t.Fatal(err)
	}
	s.Economy.Bag[EggItem] = 2
	if _, err = q.CommitStart(s, start); !errors.Is(err, ErrEconomyStale) || len(q.Jobs) != 0 || s.BagQty(MilkItem) != 1 {
		t.Fatal("stale start", err)
	}
	s.Economy.Bag[EggItem] = 1
	start, err = q.PreviewStart(s, r, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.CommitStart(s, start); err != nil {
		t.Fatal(err)
	}
	s.Minutes = 420
	s.Economy.Bag[StoneItem] = 36 * StackLimit
	if _, err = q.PreviewCollect(s, 1); !errors.Is(err, ErrEconomyCapacity) || len(q.Jobs) != 1 || s.BagQty(CheeseItem) != 0 {
		t.Fatal("full bag output lost", err)
	}
	s.Economy.Bag[StoneItem] = 35 * StackLimit
	ticket, err := q.PreviewCollect(s, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.CommitCollect(s, ticket); err != nil || s.BagQty(CheeseItem) != 1 {
		t.Fatal(err)
	}
}

func TestProcessingQueueBatchAndDawn(t *testing.T) {
	s := New()
	s.Minutes = 1795
	s.Economy.Bag = map[FarmItem]int{EggItem: 10, MilkItem: 10}
	q := &ProcessingQueue{StationID: "test:mill"}
	r := sampleTimedRecipe()
	if _, err := q.PreviewStart(s, r, 11); !errors.Is(err, ErrProcessingRecipe) {
		t.Fatal("batch max", err)
	}
	ticket, err := q.PreviewStart(s, r, 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.CommitStart(s, ticket); err != nil {
		t.Fatal(err)
	}
	if q.Jobs[0].ReadyMinute != 2095 || s.BagQty(EggItem) != 5 || s.BagQty(MilkItem) != 5 {
		t.Fatal(q.Jobs)
	}
	s.Minutes = 1800
	if q.Jobs[0].Phase(s.Minutes) != ProcessingWorking {
		t.Fatal("dawn incorrectly processed")
	}
	s.Minutes = 2095
	collect, err := q.PreviewCollect(s, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.CommitCollect(s, collect); err != nil || s.BagQty(CheeseItem) != 5 {
		t.Fatal(err)
	}
}
func TestProcessingQueueRejectsMalformedJobsAndRecipe(t *testing.T) {
	s := New()
	s.Economy.Bag = map[FarmItem]int{EggItem: 1, MilkItem: 1}
	q := &ProcessingQueue{StationID: "test:mill"}
	r := sampleTimedRecipe()
	r.Inputs = nil
	if _, err := q.PreviewStart(s, r, 1); !errors.Is(err, ErrProcessingRecipe) {
		t.Fatal(err)
	}
	r = sampleTimedRecipe()
	r.DurationMinutes = int(^uint(0) >> 1)
	if _, err := q.PreviewStart(s, r, 1); !errors.Is(err, ErrProcessingRecipe) {
		t.Fatal(err)
	}
	r = sampleTimedRecipe()
	ticket, err := q.PreviewStart(s, r, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.CommitStart(s, ticket); err != nil {
		t.Fatal(err)
	}
	copy := cloneProcessingQueue(q)
	copy.Jobs[0].ReadyMinute = copy.Jobs[0].StartMinute
	if copy.Valid() {
		t.Fatal("invalid ready accepted")
	}
	copy = cloneProcessingQueue(q)
	copy.Jobs[0].Outputs[0].Quantity = 0
	if copy.Valid() {
		t.Fatal("invalid output accepted")
	}
}
