package river

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

func TestPenLifecycleScheduleSeparateEventsAndStaggeredActual(t *testing.T) {
	s, _ := siloFixture(t, 1)
	enableLivestockScheduler(s)
	s.Minutes = 30 * Day
	now := s.Minutes
	hi := siloPenFixture(s, Coop, At(90, 106), 4)
	ci := siloPenFixture(s, Barn, At(92, 131), 2)
	h, c := &s.Objects[hi], &s.Objects[ci]
	mature := func(a *Animal, k Kind, due, expiry, goods int) {
		a.LifeStage = AnimalAdult
		a.GrowthMeals = animalGrowthRequired(k)
		a.MatureMinute = expiry - animalLifespanMinutes(k)
		a.RetireMinute = expiry
		a.NextReadyMinute = due
		a.Goods = goods
	}
	mature(&h.Herd[0], Coop, now+30, now+20, 1)
	h.Herd[1].LifeStage = AnimalJuvenile
	h.Herd[1].GrowthMeals = 1
	h.Herd[1].NextReadyMinute = now + 20
	mature(&h.Herd[2], Coop, now+20, now+Day, 3)
	mature(&h.Herd[3], Coop, now+30, now+Day, 0)
	mature(&c.Herd[0], Barn, now+10, now+Day, 0)
	c.Herd[1].LifeStage = AnimalJuvenile
	c.Herd[1].NextReadyMinute = now + 11
	h.Feed = 1
	s.Silo = &SiloReserve{Auto: true, Rations: 1}
	raw := siloBytes(t, s)
	f := s.PenLifecycleSchedule(hi)
	if f.Count != 4 || f.Juvenile != 1 || f.Adult != 3 || f.Retired != 0 || f.NextEventMinute != now+20 || f.NextGrowthMinute != now+20 || f.NextExpiryMinute != now+20 || f.NextProductAttemptMinute != now+20 {
		t.Fatal(f)
	}
	a := f.Animals
	if a[0].NextEventKind != PenEventExpiry || a[0].NextProductAttemptMinute != 0 || a[0].NextExpiryMinute != now+20 {
		t.Fatal("expiry advertised product", a[0])
	}
	if a[1].NextEventKind != PenEventGrowth || a[1].NextProductAttemptMinute != 0 || a[1].NextGrowthMinute != now+20 {
		t.Fatal("juvenile advertised product", a[1])
	}
	if a[2].NextEventKind != PenEventProductionAttempt || a[3].NextProductAttemptMinute != now+30 {
		t.Fatal(a)
	}
	if f.Forecast.Minute != now+20 || f.Forecast.Retiring != 1 || f.Forecast.Maturing != 1 || f.Forecast.Full != 1 || f.Forecast.Producing != 0 || f.Forecast.Fed != 1 || f.Silo.Delivery != 0 {
		t.Fatal("forecast ignored prior cow ration", f)
	}
	if f.Forecast.Status[0] != PenWillRetire || f.Forecast.Status[1] != PenWillMature || f.Forecast.Status[2] != PenStorageFull || f.Forecast.Status[3] != PenNotDue {
		t.Fatal(f.Forecast.Status)
	}
	if s.PenLifecycleSchedule(ci).Silo.Delivery != 1 {
		t.Fatal("first cow should receive scarce ration")
	}
	if !bytes.Equal(raw, siloBytes(t, s)) {
		t.Fatal("forecast mutated state")
	}
	// Advance actual intervening cow events, then the forecasted hen event.
	s.Advance(20)
	if s.Silo.Rations != 0 || c.Herd[0].Goods != 1 || c.Herd[1].GrowthMeals != 0 || h.Feed != 0 {
		t.Fatal("intervening care mismatch")
	}
	if h.Herd[0].LifeStage != AnimalRetired || h.Herd[0].Goods != 1 || h.Herd[0].NextReadyMinute != 0 || h.Herd[1].LifeStage != AnimalAdult || h.Herd[1].Goods != 0 || h.Herd[1].NextReadyMinute != now+20+s.realtimePenCycle(Coop) || h.Herd[2].Goods != 3 {
		t.Fatal("forecast disagrees with actual event", h.Herd)
	}
	next := s.PenLifecycleSchedule(hi)
	if next.Retired != 1 || next.Juvenile != 0 || next.NextEventMinute != now+30 || next.Forecast.Status[3] != PenNeedsFeed || next.Forecast.Status[0] != PenRetired {
		t.Fatal(next)
	}
	s.Advance(10)
	if h.Herd[3].Goods != 0 || h.Herd[3].NextReadyMinute != now+30+s.realtimePenCycle(Coop) {
		t.Fatal("hunger accrued debt")
	}
}

func TestPenLifecycleScheduleExpiryWinsExactTie(t *testing.T) {
	v := animalScheduleAt(Animal{ID: 1, LifeStage: AnimalAdult, NextReadyMinute: 101, RetireMinute: 101}, 100, true)
	if v.NextEventKind != PenEventExpiry || v.NextProductAttemptMinute != 0 || v.NextEventMinute != 101 {
		t.Fatal(v)
	}
	v = animalScheduleAt(Animal{ID: 1, LifeStage: AnimalAdult, NextReadyMinute: 100, RetireMinute: 101}, 100, true)
	if v.NextEventKind != PenEventExpiry || v.NextProductAttemptMinute != 0 {
		t.Fatal(v)
	}
	v = animalScheduleAt(Animal{ID: 1, LifeStage: AnimalRetired, RetireMinute: 100}, 100, true)
	if v.NextEventKind != PenEventNone || v.NextEventMinute != 0 || v.NextGrowthMinute != 0 || v.NextExpiryMinute != 0 || v.NextProductAttemptMinute != 0 {
		t.Fatal(v)
	}
}

func TestPenLifecycleForecastSiloFairnessAtCommonDue(t *testing.T) {
	s, _ := siloFixture(t, 1)
	enableLivestockScheduler(s)
	s.Minutes = 30 * Day
	hi := siloPenFixture(s, Coop, At(90, 106), 2)
	ci := siloPenFixture(s, Barn, At(92, 131), 2)
	for _, i := range []int{hi, ci} {
		for j := range s.Objects[i].Herd {
			a := &s.Objects[i].Herd[j]
			a.LifeStage = AnimalAdult
			a.GrowthMeals = animalGrowthRequired(s.Objects[i].Kind)
			a.MatureMinute = s.Minutes
			a.RetireMinute = s.Minutes + animalLifespanMinutes(s.Objects[i].Kind)
			a.NextReadyMinute = s.Minutes + 1
		}
	}
	s.Silo = &SiloReserve{Auto: true}
	winners := map[int]int{}
	for cycle := 0; cycle < 4; cycle++ {
		s.Silo.Rations = 1
		raw := siloBytes(t, s)
		a, b := s.PenLifecycleSchedule(hi), s.PenLifecycleSchedule(ci)
		if a.Forecast.Minute != s.Minutes+1 || b.Forecast.Minute != s.Minutes+1 || a.Forecast.Producing+b.Forecast.Producing != 1 || a.Silo.Delivery+b.Silo.Delivery != 1 || !bytes.Equal(raw, siloBytes(t, s)) {
			t.Fatal("forecast did not allocate one shared ration", a, b)
		}
		before := map[int]int{}
		for _, i := range []int{hi, ci} {
			for _, animal := range s.Objects[i].Herd {
				before[animal.ID] = animal.Goods
			}
		}
		s.Advance(1)
		for _, i := range []int{hi, ci} {
			for _, animal := range s.Objects[i].Herd {
				if animal.Goods > before[animal.ID] {
					winners[animal.ID]++
				}
			}
		}
		if s.Silo.Rations != 0 {
			t.Fatal("silo ration not consumed")
		}
		s.Advance(Day - 1)
	}
	if len(winners) != 4 {
		t.Fatal("rotating common-due service starved one animal", winners)
	}
	for id, n := range winners {
		if n != 1 {
			t.Fatal("unfair service", id, n, winners)
		}
	}
}

func TestPenLifecycleOfflineThirtyDaysChunkAndReplay(t *testing.T) {
	s := lifecycleFarm(t)
	hi, ci := penIndex(t, s, Coop), penIndex(t, s, Barn)
	s.Coins = 1000
	if !s.BuyAnimal(hi) || !s.BuyAnimal(ci) {
		t.Fatal("juvenile purchase")
	}
	s = lifecycleAdvance(t, s, 1)
	if !s.BuyAnimal(hi) {
		t.Fatal("staggered juvenile purchase")
	}
	s.Objects[hi].Feed = 12
	s.Objects[ci].Feed = 12
	if err := s.Validate(); err != nil {
		t.Fatal("setup validation", err)
	}
	initial := siloBytes(t, s)
	target := time.Unix(s.Realtime.AppliedUnix+30*Day*60, 0)
	whole, err := s.Realtime.Plan(target, 30*Day)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.StageRealtimeChunk(whole)
	if err != nil {
		t.Fatal("whole", err)
	}
	b := s
	for b.Realtime.AppliedUnix < target.Unix() {
		step, err := b.Realtime.Plan(target, 137)
		if err != nil {
			t.Fatal(err)
		}
		b, err = b.StageRealtimeChunk(step)
		if err != nil {
			t.Fatal("chunk", err)
		}
	}
	if !bytes.Equal(siloBytes(t, a), siloBytes(t, b)) {
		t.Fatal("30-day staged one-shot differs from 137-minute chunks")
	}
	if !bytes.Equal(initial, siloBytes(t, s)) {
		t.Fatal("staging mutated source")
	}
	before := siloBytes(t, b)
	if _, err = b.StageRealtimeChunk(whole); err == nil || !bytes.Equal(before, siloBytes(t, b)) {
		t.Fatal("old chunk replay accepted or mutated result", err)
	}
	for _, i := range []int{hi, ci} {
		p := b.PenLifecycleSchedule(i)
		if p.NextEventMinute != 0 || p.Retired != p.Count || p.Forecast.Fed != 0 || p.Forecast.Producing != 0 {
			t.Fatal("unexpired animal after 30d funded care", p)
		}
	}
	var restored State
	if err := json.Unmarshal(before, &restored); err != nil {
		t.Fatal(err)
	}
	if err := restored.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, siloBytes(t, &restored)) {
		t.Fatal("V11 reload changed durable lifecycle")
	}
}

func TestRetiredEmptyPenSurplusBlocksBuildingReturn(t *testing.T) {
	s := lifecycleFarm(t)
	s.Coins = 1000
	foot := acquirePlaceForReturn(t, s, Coop)
	i := s.Index(foot)
	if !s.BuyAnimal(i) {
		t.Fatal("buy animal")
	}
	// Fund exact juvenile care; after maturity no ration remains and
	// no adult product can accrue before expiry. Then add leftover feed
	// as the explicit fixture payload prior to retirement.
	s.Objects[i].Feed = 2
	for j := 0; j < 2; j++ {
		s = lifecycleAdvance(t, s, s.NextPenProductionMinute(i)-s.Minutes)
	}
	a := s.Objects[i].Herd[0]
	if a.LifeStage != AnimalAdult || a.Goods != 0 {
		t.Fatal(a)
	}
	s = lifecycleAdvance(t, s, a.RetireMinute-s.Minutes)
	s.Objects[i].Feed = 3
	ref, _ := s.PenRefAt(i)
	ticket, err := s.BeginPenRetire(ref, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitPenRetire(ticket); err != nil {
		t.Fatal(err)
	}
	p, _ := s.PenStatusAt(i)
	if p.HerdCount != 0 || p.Capacity != 4 || s.Objects[i].Feed != 3 {
		t.Fatal("retirement lost slot/feed", p, s.Objects[i])
	}
	raw := siloBytes(t, s)
	if _, status := s.PreviewBuildingReturn(foot); status != BuildingReturnHasPayload || s.ReclaimBuilt(foot, true) != ReclaimBuilding || s.Remove(i) || !bytes.Equal(raw, siloBytes(t, s)) {
		t.Fatal("empty herd with surplus can discard feed")
	}
	if err = s.Validate(); err != nil {
		t.Fatal("surplus invalid after retirement", err)
	}
}
