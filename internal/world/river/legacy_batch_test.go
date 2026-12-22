package river

import (
	"encoding/json"
	"testing"
)

func TestLegacyBatchSeparateCommandsAndExactHourTicks(t *testing.T) {
	for _, kind := range []Kind{Mill, Windmill, Glass} {
		t.Run(Catalog[kind].Name, func(t *testing.T) {
			s, i := legacyBatchTestStation(t, kind)
			o := &s.Objects[i]
			s.Minutes = Day + 359
			p := s.PlanLegacyBatch(i)
			wood, coins := s.Wood, s.Coins
			if !p.Near || !p.CanStart || p.CanSell || p.State != LegacyBatchIdle || p.Cost != 2 || s.SellLegacyBatch(i) != 0 {
				t.Fatalf("idle plan or sale: %+v", p)
			}
			if !s.StartLegacyBatch(i) || s.StartLegacyBatch(i) || s.SellLegacyBatch(i) != 0 || s.Wood != wood-2 || o.Work != 6 {
				t.Fatal("start spent twice, sold a running batch, or used wrong cost")
			}
			p = s.PlanLegacyBatch(i)
			if p.State != LegacyBatchRunning || p.MinutesLeft != 301 || p.FinishMinute != 660 || p.FinishDaysAhead != 0 || p.CanStart || p.CanSell {
				t.Fatalf("05:59 clock forecast: %+v", p)
			}
			s.Advance(300)
			p = s.PlanLegacyBatch(i)
			if o.Work != 1 || o.Stored != 0 || p.MinutesLeft != 1 || p.CanSell {
				t.Fatalf("sold before last hour crossing: %+v", p)
			}
			s.Advance(1)
			p = s.PlanLegacyBatch(i)
			if p.State != LegacyBatchReady || p.Stored != 3 || p.Value != 12 || p.CanStart || !p.CanSell || s.Minutes%Day != 660 {
				t.Fatalf("11:00 ready stock: %+v", p)
			}
			if s.StartLegacyBatch(i) || s.SellLegacyBatch(i) != 12 || s.SellLegacyBatch(i) != 0 || s.Coins != coins+12 || s.Wood != wood-2 || o.Work != 0 || o.Stored != 0 {
				t.Fatal("cannot start over ready goods; repeated sell must never begin or repay")
			}
		})
	}
}

func TestLegacyBatchMidnightMigrationPreservesWorkAndGoods(t *testing.T) {
	s, i := legacyBatchTestStation(t, Glass)
	s.Minutes = Day - 1
	if !s.StartLegacyBatch(i) {
		t.Fatal("could not start")
	}
	s.Objects[i].Stored = 2 // Existing valid legacy saves can have a ready batch while work is pending.
	s.Economy = nil         // Serialize the pre-farm-economy form without modifying production counters.
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var reopened State
	if err = json.Unmarshal(b, &reopened); err != nil {
		t.Fatal(err)
	}
	reopened.MigrateFarm()
	if err := reopened.Validate(); err != nil {
		t.Fatal(err)
	}
	p := reopened.PlanLegacyBatch(i)
	if !reopened.LegacyEconomyLoaded || p.State != LegacyBatchReady || !p.CanSell || p.MinutesLeft != 301 || p.FinishDaysAhead != 1 || p.FinishMinute != 300 || p.Stored != 2 {
		t.Fatalf("migration and midnight plan: %+v", p)
	}
	if got := reopened.SellLegacyBatch(i); got != 8 || reopened.Objects[i].Work != 6 {
		t.Fatalf("selling old goods changed background work: %d", got)
	}
	p = reopened.PlanLegacyBatch(i)
	if p.State != LegacyBatchRunning || p.MinutesLeft != 301 {
		t.Fatalf("running plan after sale: %+v", p)
	}
	reopened.Advance(301)
	if reopened.Minutes%Day != 300 || reopened.SellLegacyBatch(i) != 12 || reopened.Coins != 120 {
		t.Fatal("next-day batch/legacy credit changed")
	}
}

func TestLegacyBatchRequiresItsExactNearbyStation(t *testing.T) {
	s, i := legacyBatchTestStation(t, Windmill)
	door := s.Player
	s.Player = At(60, 105).Center()
	if s.PlanLegacyBatch(i).Near || s.StartLegacyBatch(i) || s.SellLegacyBatch(i) != 0 {
		t.Fatal("remote station authorized")
	}
	s.Player = door
	for _, idx := range []int{-1, 0, len(s.Objects)} {
		if s.PlanLegacyBatch(idx).State != LegacyBatchUnavailable || s.StartLegacyBatch(idx) || s.SellLegacyBatch(idx) != 0 {
			t.Fatal("non-station authorized")
		}
	}
	s.Wood = 1
	if s.StartLegacyBatch(i) || s.PlanLegacyBatch(i).CanStart {
		t.Fatal("insufficient material")
	}
}

func legacyBatchTestStation(t *testing.T, kind Kind) (*State, int) {
	t.Helper()
	s := New()
	s.Stock[kind] = 1
	for row := 53; row <= 76; row++ {
		for col := 72; col <= 121; col++ {
			o := Object{Kind: kind, Foot: At(row, col)}
			if !s.Fits(o.Door().Center()) || s.Place(o, -1, false) != "" || s.Place(o, -1, true) != "" {
				continue
			}
			i := s.Index(o.Foot)
			s.Player = o.Door().Center()
			return s, i
		}
	}
	t.Fatalf("no legal station of kind %v", kind)
	return nil, -1
}
