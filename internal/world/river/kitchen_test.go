package river

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func kitchenState(t *testing.T) *State {
	t.Helper()
	s := New()
	s.Minutes = 360
	s.Economy.Bag[EggItem] = 25
	s.Player = FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town")
	}
	s.Player = At(16, 6).Center()
	if id, _ := s.GreetResident(0); id != KitchenChef {
		t.Fatal("real chef greeting", id)
	}
	s.Player = At(13, 24).Center()
	if !s.AtKitchen() {
		t.Fatal("near kitchen", s.NearbyVenue())
	}
	return s
}
func TestKitchenEscrowCapacityAndStale(t *testing.T) {
	s := kitchenState(t)
	s.Economy.Shipping[EggItem] = 50
	seq := s.Economy.TransactionSeq
	// Unrecognized or dormant dishes never manufacture an item.
	for _, id := range []CookingID{CookingBread, CookingSalad, CookingFruitTart, "fish_dish", "bad"} {
		if _, err := s.PreviewKitchenStart(id, []FarmItem{EggItem}, 1); !errors.Is(err, ErrCookingCandidate) {
			t.Fatal(id, err)
		}
	}
	if _, err := s.PreviewKitchenStart(CookingOmelette, []FarmItem{RiverFishItem}, 1); !errors.Is(err, ErrCookingChoice) {
		t.Fatal(err)
	}
	p, err := s.PreviewKitchenStart(CookingOmelette, []FarmItem{EggItem}, 5)
	if err != nil {
		t.Fatal(err)
	}
	p.Cancel()
	if _, err = s.CommitKitchen(p); err == nil || s.Economy.Kitchen != nil || s.Economy.TransactionSeq != seq {
		t.Fatal("canceled")
	}
	p, err = s.PreviewKitchenStart(CookingOmelette, []FarmItem{EggItem}, 5)
	if err != nil {
		t.Fatal(err)
	}
	s.Advance(1)
	if _, err = s.CommitKitchen(p); !errors.Is(err, ErrProcessingStale) {
		t.Fatal("minute stale", err)
	}
	p, err = s.PreviewKitchenStart(CookingOmelette, []FarmItem{EggItem}, 5)
	if err != nil {
		t.Fatal(err)
	}
	s.Player = At(25, 44).Center()
	if _, err = s.CommitKitchen(p); !errors.Is(err, ErrProcessingStale) {
		t.Fatal("wrong venue", err)
	}
	s.Player = At(13, 24).Center()
	for _, b := range []int{5, 5} {
		p, err = s.PreviewKitchenStart(CookingOmelette, []FarmItem{EggItem}, b)
		if err != nil {
			t.Fatal(err)
		}
		e, err := s.CommitKitchen(p)
		if err != nil || e.Transaction.EventKind != EventEscrow {
			t.Fatal(e, err)
		}
		if _, err = s.CommitKitchen(p); err == nil {
			t.Fatal("start replay")
		}
	}
	jobs := s.KitchenJobs()
	if len(jobs) != 2 || jobs[0].ReadyMinute != s.Minutes+100 || jobs[1].StartMinute != jobs[0].ReadyMinute || s.BagQty(EggItem) != 5 || s.Economy.Shipping[EggItem] != 50 {
		t.Fatal(jobs)
	}
	if _, err = s.PreviewKitchenStart(CookingOmelette, []FarmItem{EggItem}, 1); !errors.Is(err, ErrProcessingFull) {
		t.Fatal(err)
	}
	if _, err = s.PreviewKitchenCollect(jobs[0].ID); !errors.Is(err, ErrProcessingNotReady) {
		t.Fatal(err)
	}
	s.Advance(jobs[1].ReadyMinute - s.Minutes)
	s.Economy.Bag = map[FarmItem]int{SeedItem(CropWheat): BagSlots * StackLimit}
	before, _ := json.Marshal(s.Economy)
	if _, err = s.PreviewKitchenCollect(jobs[0].ID); !errors.Is(err, ErrEconomyCapacity) {
		t.Fatal(err)
	}
	after, _ := json.Marshal(s.Economy)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("failed collect mutated")
	}
	s.Economy.Bag[SeedItem(CropWheat)] -= StackLimit
	p, err = s.PreviewKitchenCollect(jobs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	e, err := s.CommitKitchen(p)
	if err != nil || e.Transaction.EventKind != EventItemProcessed || s.BagQty(OmeletteItem) != 5 {
		t.Fatal(e, err)
	}
	if _, err = s.CommitKitchen(p); err == nil {
		t.Fatal("collect replay")
	}
	p, err = s.PreviewKitchenCollect(jobs[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitKitchen(p); err != nil || s.BagQty(OmeletteItem) != 10 || len(s.KitchenJobs()) != 0 {
		t.Fatal(err)
	}
	if !validKitchenQueue(s.Economy.Kitchen) || s.Economy.TransactionSeq != seq+4 {
		t.Fatal("canonical queue")
	}
}
func TestKitchenSnapshotCorruptionAndDetachedView(t *testing.T) {
	s := kitchenState(t)
	p, _ := s.PreviewKitchenStart(CookingOmelette, []FarmItem{EggItem}, 1)
	view := p.Job()
	view.Outputs[0].Item = RareFishItem
	if _, err := s.CommitKitchen(p); err != nil {
		t.Fatal(err)
	}
	jobs := s.KitchenJobs()
	jobs[0].Outputs[0].Quantity = 99
	if !validKitchenQueue(s.Economy.Kitchen) {
		t.Fatal("aliased view")
	}
	for _, mut := range []func(*ProcessingJob){
		func(j *ProcessingJob) { j.Outputs[0].Quantity = 2 }, func(j *ProcessingJob) { j.Outputs[0].Item = RareFishItem }, func(j *ProcessingJob) { j.Inputs[0].Quantity = 1 }, func(j *ProcessingJob) { j.RecipeID = "bread" },
	} {
		cp := cloneProcessingQueue(s.Economy.Kitchen)
		mut(&cp.Jobs[0])
		if validKitchenQueue(&cp) {
			t.Fatal("forged job accepted")
		}
	}
	if err := s.ValidateEconomy(); err != nil {
		t.Fatal(err)
	}
}

func TestKitchenOrderScopeAndLegacyFarmQueue(t *testing.T) {
	s := kitchenState(t)
	if s.AtResidentOrderBoard() {
		t.Fatal("market-only board predicate changed")
	}
	if err := s.RefreshResidentOrders(); err != nil {
		t.Fatal(err)
	}
	for _, o := range s.ResidentOffers() {
		if o.TemplateID != "hoa-omelette" && s.residentOrderDeliveryAt(o.ID) {
			t.Fatal("unrelated order can deliver to kitchen")
		}
	}
	p, err := s.PreviewKitchenStart(CookingOmelette, []FarmItem{EggItem}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitKitchen(p); err != nil {
		t.Fatal(err)
	}
	s.Player = TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("travel")
	}
	q := s.Economy.Kitchen
	if _, err = q.PreviewCollect(s, q.Jobs[0].ID); !errors.Is(err, ErrProcessingStale) {
		t.Fatal("town queue callable on farm", err)
	}
}
