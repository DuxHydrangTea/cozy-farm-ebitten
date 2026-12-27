package river

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func enableRealtimePens(t *testing.T, s *State, old int) {
	t.Helper()
	s.RealtimeRules = &RealtimeProductionRules{HenCycleMinutes: 360, CowCycleMinutes: 480}
	if err := s.InitializeRealtimePenTimers(old); err != nil {
		t.Fatal(err)
	}
	if err := s.ValidateRealtimePenTimers(); err != nil {
		t.Fatal(err)
	}
}

func TestRealtimePenMigrationAndPurchase(t *testing.T) {
	s := cleanPastureFixture(t)
	// Legacy byte compatibility and old-format read (no duration marker).
	a := Animal{ID: 7, Goods: 2}
	b, _ := json.Marshal(a)
	if string(b) != "{\"ID\":7,\"Goods\":2}" {
		t.Fatalf("legacy bytes %s", b)
	}
	for i := range s.Objects {
		if s.Objects[i].Kind.Pen() {
			s.Objects[i].Feed = 2
			for j := range s.Objects[i].Herd {
				s.Objects[i].Herd[j].Goods = 1
			}
		}
	}
	s.Minutes = 2000
	base := s.NextAnimal
	enableRealtimePens(t, s, 1080)
	for _, o := range s.Objects {
		for _, a := range o.Herd {
			if a.NextReadyMinute != 2000+s.realtimePenCycle(o.Kind)/2+1 || a.Goods != 1 || o.Feed != 2 {
				t.Fatalf("migration %+v", o)
			}
		}
	}
	before := siloBytes(t, s)
	if s.InitializeRealtimePenTimers(1080) == nil || !bytes.Equal(before, siloBytes(t, s)) {
		t.Fatal("duplicate migration changed state")
	}
	s.RealtimeRules = nil
	if s.ValidateRealtimePenTimers() == nil {
		t.Fatal("legacy reader accepts timer")
	}
	s.RealtimeRules = &RealtimeProductionRules{HenCycleMinutes: 360, CowCycleMinutes: 480}
	for i, o := range s.Objects {
		if o.Kind == Coop {
			s.Coins = 1000
			if !s.BuyAnimal(i) {
				t.Fatal("real purchase failed")
			}
			h := s.Objects[i].Herd
			if h[len(h)-1] != (Animal{ID: base + 1, NextReadyMinute: 2361}) {
				t.Fatal(h)
			}
			return
		}
	}
	t.Fatal("no starter coop")
}

func TestRealtimePenDueFeedSiloAndPreview(t *testing.T) {
	s, si := siloFixture(t, 2)
	a := siloPenFixture(s, Coop, At(90, 106), 4)  // inclusive 24
	b := siloPenFixture(s, Coop, At(90, 105), 2)  // 25, not covered
	c := siloPenFixture(s, Barn, At(92, 131), 12) // overlap, one coverage
	s.Objects[a].Feed = 1
	s.Objects[a].Herd[0].Goods = 3
	s.Objects[b].Feed = 1
	s.Objects[c].Feed = 2
	s.Silo = &SiloReserve{Rations: 5, Auto: true}
	s.Minutes = 360
	enableRealtimePens(t, s, 360)
	for i := range s.Objects {
		for j := range s.Objects[i].Herd {
			s.Objects[i].Herd[j].NextReadyMinute--
		}
	}
	s.Minutes = 719
	// No due before full configured cycle; forecast is exact and read-only.
	before := siloBytes(t, s)
	f := s.NextPenDawn(a)
	if f.Minute != 720 || f.Due != 4 || f.Full != 1 || f.Producing != 3 || f.NeedsFeed != 0 {
		t.Fatal(f)
	}
	if q := s.PenSiloForecast(a); !q.Covered || q.Need != 2 || q.Delivery != 2 || q.Unmet != 0 {
		t.Fatal(q)
	}
	if q := s.PenSiloForecast(b); q.Covered || q.Delivery != 0 || q.Unmet != 1 {
		t.Fatal(q)
	}
	if v := s.SiloView(si); v.Minute != 720 || v.CoveredPens != 2 || v.CoveredHerd != 16 || v.NextDelivery != 2 {
		t.Fatal(v)
	}
	fc := s.NextPenDawn(c)
	if fc.Minute != 840 || fc.Due != 12 || fc.Producing != 5 || fc.NeedsFeed != 7 {
		t.Fatal(fc)
	}
	if !bytes.Equal(before, siloBytes(t, s)) {
		t.Fatal("preview mutation")
	}
	s.Advance(1)
	if s.Silo.Rations != 3 || s.Objects[a].Feed != 0 || s.Objects[b].Feed != 0 || s.Objects[c].Feed != 2 || s.Objects[a].Herd[0].Goods != 3 {
		t.Fatal("720 settlement")
	}
	if s.ValidateRealtimePenTimers() != nil {
		t.Fatal("timers invalid")
	}
	s.Advance(120)
	if s.Silo.Rations != 0 || s.Objects[c].Feed != 0 {
		t.Fatal("840 settlement")
	}
	for _, a := range s.Objects[c].Herd {
		if a.NextReadyMinute != 1320 {
			t.Fatal(a)
		}
	}
	goods := 0
	for _, a := range s.Objects[c].Herd {
		goods += a.Goods
	}
	if goods != 5 {
		t.Fatal(goods)
	}
	// No debt/backfill: adding feed later cannot immediately create output.
	s.Objects[c].Feed = 12
	s.Advance(1)
	for _, a := range s.Objects[c].Herd {
		goods -= a.Goods
	}
	if goods != 0 {
		t.Fatal("late feed produced immediately")
	}
}

func TestRealtimePenStaggeredFairnessAndChunkOracle(t *testing.T) {
	s, _ := siloFixture(t, 1)
	a := siloPenFixture(s, Coop, At(88, 128), 4)
	b := siloPenFixture(s, Coop, At(88, 134), 4)
	s.Minutes = 360
	enableRealtimePens(t, s, 360)
	for i := range s.Objects {
		for j := range s.Objects[i].Herd {
			s.Objects[i].Herd[j].NextReadyMinute--
		}
	}
	s.Objects[a].Herd[0].NextReadyMinute = 600
	s.Silo = &SiloReserve{Rations: 1, Auto: true}
	// A staggered earlier event drains only its own ration; subsequent
	// simultaneous event forecast must not promise the same reserve again.
	if f := s.NextPenDawn(b); f.Minute != 720 || f.NeedsFeed != 4 || f.Producing != 0 {
		t.Fatal(f)
	}
	s.Advance(240)
	if s.Objects[a].Herd[0].Goods != 1 || s.Silo.Rations != 0 {
		t.Fatal("earliest due")
	}
	// Restore same-phase group for independent cyclic fairness witness.
	for _, i := range []int{a, b} {
		for j := range s.Objects[i].Herd {
			s.Objects[i].Herd[j].NextReadyMinute = 720
			s.Objects[i].Herd[j].Goods = 0
		}
	}
	seen := map[int]bool{}
	for k := range 8 {
		s.Silo = &SiloReserve{Rations: 1, Auto: true}
		s.Advance(720 + 360*k - s.Minutes)
		if s.Silo.Rations != 0 {
			t.Fatal("ration not consumed")
		}
		for _, i := range []int{a, b} {
			for j := range s.Objects[i].Herd {
				v := &s.Objects[i].Herd[j]
				if v.Goods == 1 {
					seen[v.ID] = true
					v.Goods = 0
				}
			}
		}
	}
	if len(seen) != 8 {
		t.Fatal("two-pen mixed radix fairness", seen)
	}
	// For homogeneous local shortage, every stable ID gets a turn.
	s.Silo = &SiloReserve{}
	seen = map[int]bool{}
	for range 4 {
		s.Objects[a].Feed = 1
		s.Advance(360)
		for j := range s.Objects[a].Herd {
			v := &s.Objects[a].Herd[j]
			if v.Goods == 1 {
				seen[v.ID] = true
				v.Goods = 0
			}
		}
	}
	if len(seen) != 4 {
		t.Fatal("local rotation", seen)
	}
	// Multi-day actual Advance(large) vs Advance(1) and reversed object order.
	s.Silo = &SiloReserve{Rations: 120, Auto: true}
	s.Objects[a].Feed = 12
	s.Objects[b].Feed = 12
	raw := siloBytes(t, s)
	var x, y State
	if json.Unmarshal(raw, &x) != nil || json.Unmarshal(raw, &y) != nil {
		t.Fatal("decode")
	}
	slices.Reverse(y.Objects)
	x.Advance(14 * Day)
	for range 14 * Day {
		y.Advance(1)
	}
	animals := func(s *State) map[int]Animal {
		m := map[int]Animal{}
		for _, o := range s.Objects {
			for _, v := range o.Herd {
				m[v.ID] = v
			}
		}
		return m
	}
	if !reflect.DeepEqual(animals(&x), animals(&y)) || x.Silo.Rations != y.Silo.Rations || x.ValidateRealtimePenTimers() != nil || y.ValidateRealtimePenTimers() != nil {
		t.Fatal("chunk/order divergence")
	}
}
