package river

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/realtime"
)

func lifecycleFarm(t *testing.T) *State {
	t.Helper()
	old := New()
	rt, err := old.StageRealtimeMigration(time.Date(2026, 12, 27, 1, 0, 0, 0, time.UTC), realtime.Vietnam, DefaultRealtimeProductionRules())
	if err != nil {
		t.Fatal(err)
	}
	next, err := rt.StageLivestockMigration()
	if err != nil {
		t.Fatal(err)
	}
	return next
}
func lifecycleAdvance(t *testing.T, s *State, minutes int) *State {
	t.Helper()
	now := time.Unix(s.Realtime.AppliedUnix+int64(minutes)*60, 0)
	chunk, err := s.Realtime.Plan(now, minutes)
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.StageRealtimeChunk(chunk)
	if err != nil {
		t.Fatal(err)
	}
	return next
}
func TestLivestockLifecyclePurchaseAndPreview(t *testing.T) {
	s := lifecycleFarm(t)
	for _, kind := range []Kind{Coop, Barn} {
		i := penIndex(t, s, kind)
		s.Coins = 1000
		before := penActionBytes(t, s)
		rules := s.PenLifecycleRules(kind)
		views := s.PenAnimalLifecycle(i)
		if len(views) == 0 || rules.GrowthRequired != animalGrowthRequired(kind) || rules.LifeMinutes != animalLifespanMinutes(kind) ||
			rules.EarliestFirstProductMinutes-rules.EarliestMaturityMinutes != rules.CareCycleMinutes {
			t.Fatal(rules, views)
		}
		for _, a := range views {
			if a.Stage != AnimalAdult || a.GrowthMeals != rules.GrowthRequired || a.MinutesToRetire != rules.LifeMinutes {
				t.Fatal(a)
			}
		}
		views[0].Stage = AnimalRetired
		if !bytes.Equal(before, penActionBytes(t, s)) {
			t.Fatal("view mutated state")
		}
		ref, _ := s.PenRefAt(i)
		ticket, err := s.BeginPenAction(ref, PenBuyAnimal)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.CommitPenAction(ticket); err != nil {
			t.Fatal(err)
		}
		a := s.Objects[i].Herd[len(s.Objects[i].Herd)-1]
		if a.LifeStage != AnimalJuvenile || a.ID != s.NextAnimal || a.Goods != 0 || a.GrowthMeals != 0 || a.MatureMinute != 0 || a.RetireMinute != 0 ||
			a.NextReadyMinute != s.Minutes+rules.CareCycleMinutes+1 {
			t.Fatal(a)
		}
		if _, err = s.CommitPenAction(ticket); !errors.Is(err, ErrPenActionStale) {
			t.Fatal(err)
		}
		ref, _ = s.PenRefAt(i)
		if q := s.QuotePenRetire(ref, a.ID); q.Enabled || q.Reason != PenActionNotRetired {
			t.Fatal(q)
		}
		if err = s.Validate(); err != nil {
			t.Fatal(err)
		}
	}
}
func TestLivestockRetireGoodsFeedAndReplay(t *testing.T) {
	s := lifecycleFarm(t)
	i := penIndex(t, s, Coop)
	// Advance through exact expiration with products already stored. Feed
	// remains even though the animal cannot produce while full or retired.
	s.Objects[i].Herd[0].Goods = 3
	s.Objects[i].Herd[1].Goods = 3
	s.Objects[i].Feed = 6
	start := s.Minutes
	s = lifecycleAdvance(t, s, animalLifespanMinutes(Coop))
	if s.Minutes != start+animalLifespanMinutes(Coop) {
		t.Fatal("clock")
	}
	a := s.Objects[i].Herd[0]
	if a.LifeStage != AnimalRetired || a.Goods != 3 || s.Objects[i].Feed != 6 {
		t.Fatal(a, s.Objects[i].Feed)
	}
	ref, _ := s.PenRefAt(i)
	if q := s.QuotePenRetire(ref, a.ID); q.Enabled || q.Reason != PenActionGoodsRemaining {
		t.Fatal(q)
	}
	s.Economy.Bag = map[FarmItem]int{ProduceItem(CropWheat): BagSlots * StackLimit}
	if s.CollectPen(i) {
		t.Fatal("full bag accepted")
	}
	if q := s.QuotePenRetire(ref, a.ID); q.Enabled || q.Goods != 3 {
		t.Fatal(q)
	}
	s.Economy.Bag = map[FarmItem]int{}
	if !s.CollectPen(i) || s.BagQty(EggItem) != 6 {
		t.Fatal("goods not retained")
	}
	ref, _ = s.PenRefAt(i)
	pre := penActionBytes(t, s)
	q := s.QuotePenRetire(ref, a.ID)
	if !q.Enabled || q.Goods != 0 || q.Feed != 6 || q.HerdCount != 2 {
		t.Fatal(q)
	}
	cancel, err := s.BeginPenRetire(ref, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	cancel.Cancel()
	if _, err = s.CommitPenRetire(cancel); !errors.Is(err, ErrPenActionStale) || !bytes.Equal(pre, penActionBytes(t, s)) {
		t.Fatal("cancel", err)
	}
	ticket, err := s.BeginPenRetire(ref, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	twin := *ticket
	seq, cash, high := s.Economy.TransactionSeq, s.Coins, s.NextAnimal
	if _, err = s.CommitPenRetire(ticket); err != nil {
		t.Fatal(err)
	}
	if s.Coins != cash || s.NextAnimal != high || s.Economy.TransactionSeq != seq+1 || len(s.Objects[i].Herd) != 1 || s.Objects[i].Feed != 6 {
		t.Fatal("retire did not conserve")
	}
	if _, err = s.CommitPenRetire(&twin); !errors.Is(err, ErrPenActionStale) {
		t.Fatal(err)
	}
	if s.PlanPenFeed(i).ToMax != 0 {
		t.Fatal("refill would exceed herd cap")
	}
	if err = s.Validate(); err != nil {
		t.Fatal(err)
	}
	remainingID := s.Objects[i].Herd[0].ID
	ref, _ = s.PenRefAt(i)
	last, err := s.BeginPenRetire(ref, remainingID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitPenRetire(last); err != nil {
		t.Fatal(err)
	}
	if len(s.Objects[i].Herd) != 0 || s.Objects[i].Feed != 6 || s.NextPenProductionMinute(i) != 0 || s.PlanPenFeed(i).ToMax != 0 {
		t.Fatal("empty retired herd lost feed or scheduled events")
	}
	if err = s.Validate(); err != nil {
		t.Fatal("zero herd surplus invalid", err)
	}
	reloaded := new(State)
	if err = json.Unmarshal(penActionBytes(t, s), reloaded); err != nil {
		t.Fatal(err)
	}
	if err = reloaded.ValidateLoaded(); err != nil {
		t.Fatal("reload surplus", err)
	}
	s = reloaded
	i = penIndex(t, s, Coop)
	if len(s.Objects[i].Herd) != 0 || s.Objects[i].Feed != 6 {
		t.Fatal("reload lost surplus")
	}
	s.Coins = 1000
	if !s.BuyAnimal(i) {
		t.Fatal("replacement purchase")
	}
	a = s.Objects[i].Herd[0]
	if a.ID != high+1 || a.LifeStage != AnimalJuvenile || s.Objects[i].Feed != 6 {
		t.Fatal(a, s.Objects[i].Feed)
	}
}
func TestLivestockRetireExpiryWarningAndTicketBinding(t *testing.T) {
	s := lifecycleFarm(t)
	i := penIndex(t, s, Coop)
	a := s.Objects[i].Herd[0]
	s = lifecycleAdvance(t, s, animalLifespanMinutes(Coop)-Day-1)
	if s.PenAnimalLifecycle(i)[0].NearExpiry {
		t.Fatal("warning early")
	}
	s = lifecycleAdvance(t, s, 1)
	v := s.PenAnimalLifecycle(i)[0]
	if !v.NearExpiry || v.MinutesToRetire != Day {
		t.Fatal(v)
	}
	s = lifecycleAdvance(t, s, Day)
	s.Objects[i].Herd[0].Goods = 0
	ref, _ := s.PenRefAt(i)
	ticket, err := s.BeginPenRetire(ref, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	s.Objects[i].Feed++
	before := penActionBytes(t, s)
	if _, err = s.CommitPenRetire(ticket); !errors.Is(err, ErrPenActionStale) || !bytes.Equal(before, penActionBytes(t, s)) {
		t.Fatal(err)
	}
}
