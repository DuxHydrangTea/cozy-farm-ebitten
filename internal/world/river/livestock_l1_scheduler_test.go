package river

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func enableLivestockScheduler(s *State) {
	rules := DefaultRealtimeProductionRules()
	s.RealtimeRules = &rules
	s.Version = LivestockSaveVersion
}

func TestLivestockL1JuvenileMealsRetirement(t *testing.T) {
	s, si := siloFixture(t, 2)
	enableLivestockScheduler(s)
	s.Minutes = 360
	hi := siloPenFixture(s, Coop, At(90, 106), 4) // coverage <=24
	ci := siloPenFixture(s, Barn, At(92, 131), 4) // overlapping coverage
	// Keep a mixed herd with one full adult, one retiring adult, and juveniles.
	hen, cow := s.realtimePenCycle(Coop), s.realtimePenCycle(Barn)
	required, life := animalGrowthRequired(Coop), animalLifespanMinutes(Coop)
	event := s.Minutes + hen
	h := &s.Objects[hi]
	for j := range h.Herd {
		h.Herd[j].LifeStage = AnimalJuvenile
		h.Herd[j].NextReadyMinute = event
	}
	h.Herd[0].GrowthMeals = required - 1
	// A mature time very early in the save is not required for the fixture;
	// shift the whole timeline enough to construct an expiring adult.
	s.Minutes += life
	event += life
	for j := range h.Herd {
		h.Herd[j].NextReadyMinute += life
	}
	h.Herd[2].LifeStage = AnimalAdult
	h.Herd[2].GrowthMeals = required
	h.Herd[2].MatureMinute = s.Minutes
	h.Herd[2].RetireMinute = s.Minutes + life
	h.Herd[2].Goods = 3
	h.Herd[3].LifeStage = AnimalAdult
	h.Herd[3].GrowthMeals = required
	h.Herd[3].MatureMinute = event - life
	h.Herd[3].RetireMinute = event
	h.Herd[3].Goods = 2
	c := &s.Objects[ci]
	for j := range c.Herd {
		c.Herd[j].LifeStage = AnimalJuvenile
		c.Herd[j].NextReadyMinute = s.Minutes + cow
	}
	h.Feed = 1
	s.Silo = &SiloReserve{Auto: true, Rations: 1}
	if err := s.ValidateRealtimePenTimers(); err != nil {
		t.Fatal(err)
	}
	before := siloBytes(t, s)
	f := s.NextPenDawn(hi)
	if f.Minute != event || f.Due != 4 || f.Fed != 2 || f.Growing != 2 || f.Maturing != 1 || f.Producing != 0 || f.Full != 1 || f.Retiring != 1 || f.NeedsFeed != 0 {
		t.Fatal(f)
	}
	if f.Status[0] != PenWillMature || f.Status[1] != PenWillGrow || f.Status[2] != PenStorageFull || f.Status[3] != PenWillRetire {
		t.Fatal(f.Status)
	}
	if q := s.PenSiloForecast(hi); q.Need != 1 || q.Delivery != 1 || q.Unmet != 0 {
		t.Fatal(q)
	}
	if !bytes.Equal(before, siloBytes(t, s)) {
		t.Fatal("forecast writes")
	}
	s.Advance(hen - 1)
	if h.Herd[0].LifeStage != AnimalJuvenile || h.Feed != 1 || s.Silo.Rations != 1 {
		t.Fatal("early growth")
	}
	s.Advance(1)
	if h.Feed != 0 || s.Silo.Rations != 0 {
		t.Fatal("meals wrong")
	}
	a, b, full, ret := h.Herd[0], h.Herd[1], h.Herd[2], h.Herd[3]
	if a.LifeStage != AnimalAdult || a.GrowthMeals != required || a.MatureMinute != event || a.RetireMinute != event+life || a.NextReadyMinute != event+hen || a.Goods != 0 {
		t.Fatalf("maturity %+v", a)
	}
	if b.LifeStage != AnimalJuvenile || b.GrowthMeals != 1 || b.Goods != 0 || full.Goods != 3 || ret.LifeStage != AnimalRetired || ret.NextReadyMinute != 0 || ret.Goods != 2 {
		t.Fatal(h.Herd)
	}
	// No ration: the next cow cycle advances timer but never growth.
	s.Advance(cow - hen)
	for _, a := range c.Herd {
		if a.GrowthMeals != 0 || a.NextReadyMinute != s.Minutes+cow || a.Goods != 0 {
			t.Fatal(a)
		}
	}
	h.Feed = 1
	s.Advance(hen - (cow - hen))
	// Exactly one hungry eligible meal succeeds; no backfill.
	if h.Feed != 0 || h.Herd[3].Goods != 2 || h.Herd[3].LifeStage != AnimalRetired {
		t.Fatal(h.Herd)
	}
	// Test expiry at a minute NOT coincident with cycle due.
	h.Herd[0].NextReadyMinute = s.Minutes + hen
	h.Herd[0].MatureMinute = s.Minutes + 1 - life
	h.Herd[0].RetireMinute = s.Minutes + 1
	h.Herd[0].Goods = 1
	h.Feed = 1
	if due := s.NextPenProductionMinute(hi); due != s.Minutes+1 {
		t.Fatal(due)
	}
	q := s.NextPenDawn(hi)
	if q.Retiring != 1 || q.Fed != 0 || q.Producing != 0 || q.Status[0] != PenWillRetire || q.Status[3] != PenRetired {
		t.Fatal(q)
	}
	s.Advance(1)
	if h.Feed != 1 || h.Herd[0].LifeStage != AnimalRetired || h.Herd[0].Goods != 1 || h.Herd[0].NextReadyMinute != 0 {
		t.Fatal(h.Herd[0])
	}
	if err := s.ValidateRealtimePenTimers(); err != nil {
		t.Fatal(err)
	}
	if v := s.SiloView(si); v.Reserve < 0 {
		t.Fatal(v)
	}
}

func TestLivestockL1NoDebtAllRetiredAndValidation(t *testing.T) {
	s, _ := siloFixture(t, 1)
	enableLivestockScheduler(s)
	s.Minutes = 30 * Day
	i := siloPenFixture(s, Barn, At(90, 130), 1)
	a := &s.Objects[i].Herd[0]
	cycle := s.realtimePenCycle(Barn)
	life := animalLifespanMinutes(Barn)
	required := animalGrowthRequired(Barn)
	a.LifeStage = AnimalJuvenile
	a.NextReadyMinute = s.Minutes + 1
	for step := 0; step < 2; step++ {
		s.Advance(a.NextReadyMinute - s.Minutes)
		if a.GrowthMeals != 0 || a.Goods != 0 || a.NextReadyMinute != s.Minutes+cycle {
			t.Fatal(*a)
		}
	}
	for j := 1; j <= required; j++ {
		s.Objects[i].Feed = 1
		s.Advance(cycle)
		if a.GrowthMeals != j || a.Goods != 0 || s.Objects[i].Feed != 0 {
			t.Fatal(*a)
		}
	}
	if a.LifeStage != AnimalAdult || a.MatureMinute != s.Minutes || a.RetireMinute != s.Minutes+life {
		t.Fatal(*a)
	}
	s.Objects[i].Feed = 3
	s.Advance(cycle)
	if a.Goods != 1 || s.Objects[i].Feed != 2 {
		t.Fatal(*a)
	}
	s.Advance(2 * cycle)
	if a.Goods != 3 || s.Objects[i].Feed != 0 {
		t.Fatal(*a)
	}
	s.Objects[i].Feed = 1
	s.Advance(cycle)
	if a.Goods != 3 || s.Objects[i].Feed != 1 {
		t.Fatal("full adult consumed feed")
	}
	s.Advance(a.RetireMinute - s.Minutes)
	if a.LifeStage != AnimalRetired || a.Goods != 3 || a.NextReadyMinute != 0 || s.Objects[i].Feed != 1 {
		t.Fatal(*a)
	}
	if s.NextPenProductionMinute(i) != 0 {
		t.Fatal("retired scheduled")
	}
	// All-retired per-animal UI must never advertise missing feed.
	if f := s.NextPenDawn(i); f.Status[0] != PenRetired || f.Minute != 0 || f.Due != 0 || f.Fed != 0 || f.NeedsFeed != 0 {
		t.Fatal(f)
	}
	if err := s.ValidateRealtimePenTimers(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Animal{
		{LifeStage: AnimalRetired, GrowthMeals: required, MatureMinute: a.MatureMinute, RetireMinute: a.RetireMinute, NextReadyMinute: s.Minutes + 1},
		{LifeStage: AnimalAdult, GrowthMeals: required, MatureMinute: a.MatureMinute, RetireMinute: a.RetireMinute, NextReadyMinute: s.Minutes + 1},
		{LifeStage: AnimalJuvenile, GrowthMeals: required, NextReadyMinute: s.Minutes + 1},
		{LifeStage: AnimalJuvenile, GrowthMeals: 0, Goods: 1, NextReadyMinute: s.Minutes + 1},
		{LifeStage: AnimalJuvenile, GrowthMeals: 0, NextReadyMinute: 0},
		{LifeStage: 0, NextReadyMinute: s.Minutes + 1},
	} {
		original := *a
		*a = bad
		if s.ValidateRealtimePenTimers() == nil {
			t.Fatalf("accepted malformed stage %+v", bad)
		}
		*a = original
	}
	s.Version = RealtimeSaveVersion
	if s.ValidateRealtimePenTimers() == nil {
		t.Fatal("legacy version silently accepted animal stage")
	}
}

func TestLivestockL1ChunkOrderOracleAndHeadroom(t *testing.T) {
	s, _ := siloFixture(t, 1)
	enableLivestockScheduler(s)
	s.Minutes = 360
	i := siloPenFixture(s, Coop, At(88, 128), 12)
	j := siloPenFixture(s, Barn, At(88, 134), 12)
	for _, idx := range []int{i, j} {
		o := &s.Objects[idx]
		for k := range o.Herd {
			o.Herd[k].LifeStage = AnimalJuvenile
			o.Herd[k].NextReadyMinute = s.Minutes + 1 + (k % 3)
		}
		o.Feed = 36
	}
	s.Silo = &SiloReserve{Auto: true, Rations: 120}
	raw := siloBytes(t, s)
	var x, y State
	if json.Unmarshal(raw, &x) != nil || json.Unmarshal(raw, &y) != nil {
		t.Fatal("decode")
	}
	slices.Reverse(y.Objects)
	x.Advance(22 * Day)
	for range 22 * Day {
		y.Advance(1)
	}
	animals := func(s *State) map[int]Animal {
		m := map[int]Animal{}
		for _, o := range s.Objects {
			for _, a := range o.Herd {
				m[a.ID] = a
			}
		}
		return m
	}
	feed := func(s *State) map[Cell]int {
		m := map[Cell]int{}
		for _, o := range s.Objects {
			if o.Kind.Pen() {
				m[o.Foot] = o.Feed
			}
		}
		return m
	}
	if !reflect.DeepEqual(animals(&x), animals(&y)) || !reflect.DeepEqual(feed(&x), feed(&y)) || x.Silo.Rations != y.Silo.Rations || x.ValidateRealtimePenTimers() != nil || y.ValidateRealtimePenTimers() != nil {
		t.Fatal("chunk/order divergence")
	}
	rules := DefaultRealtimeProductionRules()
	for _, k := range []Kind{Coop, Barn} {
		if _, ok := realtimePenDue(rules.MaxLogicalMinute(), animalLifespanMinutes(k)); !ok {
			t.Fatal("maturity overflow headroom")
		}
	}
}
