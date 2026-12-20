package planner

import (
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

// References: Odin d496b90 src/cozy_farm/calendar.odin,
// field_draft.odin, field_prep_test.odin and R22 4a5830a pickup fixtures.
func TestCalendarSourceDuskSeasonAndTerminalExamples(t *testing.T) {
	s := farm.New()
	v := Calendar(&s)
	if !v.Valid || v.Season != 0 || v.SeasonDay != 1 || v.DaysToNextSeason != 7 || v.Free != 6 ||
		v.Rows[farm.CropWheat].Harvest != (Date{1, 84}) || v.Rows[farm.CropSnowTurnip].Status != Locked ||
		v.Rows[farm.CropSnowTurnip].DaysUntilSeason != 21 || v.Rows[farm.CropSunflower].DaysUntilSeason != 7 ||
		v.Rows[farm.CropMoonPlum].DaysUntilSeason != 14 {
		t.Fatalf("source spring opening: %+v", v)
	}
	s.Day, s.Clock = 7, 470
	s.Inv[farm.MelonSeed], s.Inv[farm.Fertilizer] = 1, 1
	old := s
	v = Calendar(&s)
	w, m := v.Rows[farm.CropWheat], v.Rows[farm.CropMelon]
	if w.Harvest != (Date{8, 74}) || w.AmendedHarvest != (Date{8, 48}) || w.FertilizerSaved != 26 ||
		m.Status != OutOfSeason || m.SowDay != 8 || m.DaysUntilSeason != 1 || m.Harvest != (Date{8, 114}) || s != old {
		t.Fatalf("only unfinished daylight carries: wheat %+v, melon %+v", w, m)
	}
	if d := Maturity(7, 396, 84); d != (Date{7, 480}) {
		t.Fatal("exact dusk must stay today", d)
	}
	if d := Maturity(7, 500, 102); d != (Date{8, 102}) {
		t.Fatal("night must not grow plants", d)
	}
	if d := Maturity(7, 470, 970); d != (Date{9, 480}) {
		t.Fatal("multiple exact dusk boundaries", d)
	}
	if d := Maturity(farm.LastDay, 421, 84); d.Day != -1 {
		t.Fatal("no morning after the terminal day", d)
	}
	s.Day, s.Clock = farm.LastDay, 421
	last := Calendar(&s)
	if last.DaysToNextSeason != -1 || last.Rows[farm.CropWheat].Harvest.Day != -1 ||
		last.Rows[farm.CropWheat].AmendedHarvest != (Date{farm.LastDay, 479}) ||
		last.Rows[farm.CropBerry].Status != NoFutureSeason {
		t.Fatalf("terminal split: %+v", last)
	}
}

func TestDraftSourceBudgetsAndNoAllocation(t *testing.T) {
	s := farm.New()
	d := Draft{Plan: Plan{Focus: farm.CropWheat}}
	d.Plots[farm.CropWheat], d.Plots[farm.CropBerry] = 4, 4
	d.Amended[farm.CropWheat], d.Amended[farm.CropBerry] = 2, 2
	s.Inv[farm.WheatSeed], s.Stash[farm.WheatSeed] = 1, 2
	s.Inv[farm.BerrySeed], s.Stash[farm.BerrySeed] = 1, 9
	s.Coins, s.Inv[farm.Wheat], s.Inv[farm.Fertilizer], s.Clock = 2, 998, 3, 470
	before, plan := s, d
	v := d.Forecast(&s)
	w, b := v.Rows[farm.CropWheat], v.Rows[farm.CropBerry]
	if v.Free != 6 || v.Requested != 8 || v.Over != 2 || v.Legal != 8 || v.Invalid != 0 ||
		w.Bag != 1 || w.Fetch != 2 || w.Missing != 1 || b.Fetch != 3 || b.Missing != 0 ||
		v.Cost != 5 || v.CanBuyNow != 5 || v.CoinGap != 3 || v.Fertilizer != 4 || v.FertilizerOver != 1 ||
		w.Early != (Date{2, 48}) || w.Late != (Date{2, 74}) || w.BagOver != 3 || b.BagOver != 0 || s != before || d != plan {
		t.Fatalf("mixed plan uses actual room, no state mutations: %+v", v)
	}
	s.Day = 7
	s.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	d.Plots[farm.CropMelon], d.Plots[farm.CropSunflower], d.Tomorrow = 3, 2, true
	v = d.Forecast(&s)
	m := v.Rows[farm.CropMelon]
	if v.Day != 8 || v.Free != 5 || v.SeedDeferred != 3 || m.Early != (Date{8, 114}) || m.BuyLater != 3 ||
		v.Rows[farm.CropSunflower].Status != Locked || v.Rows[farm.CropBerry].Status != OutOfSeason {
		t.Fatalf("tomorrow uses next season but does not free today's occupied plot: %+v", v)
	}
	d = Draft{Plan: Plan{Tomorrow: true}}
	s = farm.New()
	d.Starter(&s)
	if !d.Tomorrow || d.Plots[farm.CropWheat] != 6 || d.Amended[farm.CropWheat] != 0 {
		t.Fatal(d)
	}
}

func prepFixture() (farm.State, Draft) {
	s := farm.New()
	s.Level, s.Day, s.Coins = 1, 7, 7
	s.Inv[farm.WheatSeed], s.Stash[farm.WheatSeed] = 1, 2
	s.Inv[farm.Fertilizer], s.Stash[farm.Fertilizer] = 1, 2
	d := Draft{Plan: Plan{Focus: farm.CropMelon, Tomorrow: true}}
	d.Plots[farm.CropWheat], d.Plots[farm.CropMelon] = 4, 3
	d.Amended[farm.CropWheat], d.Amended[farm.CropMelon] = 2, 2
	return s, d
}

func TestKeptPrepUsesAbsoluteDaySharedPurseAndSessionChecklist(t *testing.T) {
	s, d := prepFixture()
	old, before := s, d
	var p Prep
	if !p.Keep(&s, d) || p.Day != 8 || s != old || d != before {
		t.Fatal("keep must be a dated copy")
	}
	v := p.View(&s)
	w, m := v.Rows[farm.CropWheat], v.Rows[farm.CropMelon]
	if v.Phase != Future || w.Fetch != 2 || w.Buy != 1 || m.Buy != 3 || m.BuyDay != 8 ||
		v.TodayCost != 5 || v.LaterCost != 36 || v.TodayGap != 0 || v.BasketUnits != 1 ||
		v.Fertilizer != 4 || v.FertBag != 1 || v.FertFetch != 2 || v.FertShort != 1 || s != old {
		t.Fatalf("future stocking fixture: %+v", v)
	}
	if p.Mark(&s, farm.CropWheat, true, 1) {
		t.Fatal("cannot check off future plans")
	}
	s.Day, s.Coins = 8, 13
	old = s
	v = p.View(&s)
	if v.Phase != Today || v.BasketUnits != 1 || v.BasketCost != 12 || v.Rows[farm.CropMelon].Basket != 1 ||
		v.Rows[farm.CropWheat].Basket != 0 || s != old {
		t.Fatalf("focus first shared purse: %+v", v)
	}
	if !p.Mark(&s, farm.CropWheat, true, 1) || !p.Mark(&s, farm.CropWheat, false, 1) || s != old {
		t.Fatal("only the session checklist can change")
	}
	v = p.View(&s)
	if v.Rows[farm.CropWheat].Left != 2 || v.Done != 2 || v.Fertilizer != 3 || v.Rows[farm.CropWheat].Fetch != 1 {
		t.Fatalf("completed quantities must reduce forecast: %+v", v)
	}
	if empty := (Draft{}); p.Keep(&s, empty) {
		t.Fatal("empty draft cannot accidentally erase kept list")
	}
	s.Day = 9
	v = p.View(&s)
	if v.Phase != Past || v.Day != 8 || !v.Blocked || v.BasketUnits != 0 || v.Done != 2 || p.Mark(&s, farm.CropWheat, true, -1) {
		t.Fatal("dated historical checklist must be read-only", v)
	}
	fresh := Draft{Plan: Plan{Focus: farm.CropBerry, Tomorrow: true}}
	if !p.NewDraft(&s, &fresh) || fresh.Tomorrow || fresh.Plots[farm.CropWheat] != 4 ||
		fresh.Amended[farm.CropWheat] != 2 || !fresh.Undo() || fresh.Focus != farm.CropBerry || !fresh.Tomorrow {
		t.Fatal("past list can make a new unmarked template and undo replacement", fresh)
	}
}

func pickupFixture(t *testing.T) (farm.State, Prep, PickupContext) {
	t.Helper()
	s := farm.New()
	s.Player = world.ChestPos
	s.Inv[farm.WheatSeed], s.Stash[farm.WheatSeed] = 1, 2
	s.Inv[farm.BerrySeed], s.Stash[farm.BerrySeed] = 0, 1
	s.Inv[farm.Fertilizer], s.Stash[farm.Fertilizer] = 0, 2
	d := Draft{Plan: Plan{Focus: farm.CropBerry}}
	// One of two planned Berry seeds is not in the chest. The quote
	// includes exactly the accessible one, never automatically buys it.
	d.Plots[farm.CropWheat], d.Plots[farm.CropBerry] = 3, 2
	d.Amended[farm.CropWheat] = 2
	var p Prep
	if !p.Keep(&s, d) {
		t.Fatal("fixture")
	}
	return s, p, PickupContext{FromChest: true, ProfileRevision: 1}
}

func TestR22ChestReviewReleaseProvenanceAndSingleAtomicCommit(t *testing.T) {
	s, p, c := pickupFixture(t)
	old, before := s, p
	if q := PickupQuote(&s, p, PickupContext{}); q.Status != PickupUnavailable {
		t.Fatal("calendar cannot withdraw", q)
	}
	if q := PickupQuote(&s, p, PickupContext{FromChest: true, ChestBusy: true}); q.Status != PickupUnavailable {
		t.Fatal("chest review must not overlap", q)
	}
	remote := s
	remote.Area = farm.Town
	if q := PickupQuote(&remote, p, c); q.Status != PickupRemote {
		t.Fatal("Town cannot withdraw", q)
	}
	future := p
	future.Day++
	if q := PickupQuote(&s, future, c); q.Status != PickupUnavailable || q.Phase != Future {
		t.Fatal("tomorrow must not withdraw", q)
	}
	q := PickupQuote(&s, p, c)
	if q.Status != PickupReady || q.Total != 5 || q.Kinds != 3 || q.Amounts[farm.WheatSeed] != 2 ||
		q.Amounts[farm.BerrySeed] != 1 || q.Amounts[farm.Fertilizer] != 2 || s != old || p != before {
		t.Fatalf("explicit review must quote only available needed supplies: %+v", q)
	}
	var r PickupReview
	if r.Begin(&s, p, c) != PickupReviewed || r.Quote() != q || r.Confirm(&s, p, c) != PickupReviewed ||
		r.Begin(&s, p, c) != PickupReviewed || s != old {
		t.Fatal("a held/duplicate action cannot transfer")
	}
	r.ObserveNeutral()
	if r.Confirm(&s, p, c) != PickupDone {
		t.Fatal("explicit release then separate confirmation must transfer")
	}
	want := old
	for item, n := range q.Amounts {
		want.Inv[item] += n
		want.Stash[item] -= n
	}
	if s != want || p != before || r.Confirm(&s, p, c) != PickupUnavailable ||
		PickupQuote(&s, p, c).Status != PickupNothing {
		t.Fatal("only all exact arrays change once; plan is untouched")
	}
}

func TestR22StaleStockChecklistProfileAndLastDayLeaveEverythingUntouched(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*farm.State, *Prep, *PickupContext)
	}{
		{"different stock with unchanged transfer", func(s *farm.State, _ *Prep, _ *PickupContext) { s.Stash[farm.Fertilizer]++ }},
		{"one line shortage", func(s *farm.State, _ *Prep, _ *PickupContext) { s.Stash[farm.Fertilizer] = 0 }},
		{"checklist", func(s *farm.State, p *Prep, _ *PickupContext) { p.Mark(s, farm.CropWheat, true, 1) }},
		{"profile reload", func(_ *farm.State, _ *Prep, c *PickupContext) { c.ProfileRevision++ }},
		{"leave chest", func(s *farm.State, _ *Prep, _ *PickupContext) { s.Player = farm.FarmStart }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p, c := pickupFixture(t)
			var r PickupReview
			if r.Begin(&s, p, c) != PickupReviewed {
				t.Fatal("fixture")
			}
			r.ObserveNeutral()
			tc.change(&s, &p, &c)
			old := s
			if r.Confirm(&s, p, c) != PickupStale || s != old || r.Quote().Status != PickupUnavailable {
				t.Fatal("any stale witness must clear review and abort every line")
			}
		})
	}
	s, p, c := pickupFixture(t)
	var r PickupReview
	if r.Begin(&s, p, c) != PickupReviewed {
		t.Fatal("fixture")
	}
	s.Inv[farm.Honey]++
	r.ObserveNeutral()
	if r.Confirm(&s, p, c) != PickupDone || s.Inv[farm.Honey] != 1 {
		t.Fatal("unrelated stock is not a witness and must be preserved")
	}
	s, p, c = pickupFixture(t)
	s.Day, s.Clock = farm.LastDay, 420
	p.Day = s.Day
	v := p.View(&s)
	if v.Rows[farm.CropWheat].Harvest != 2 || v.Invalid != 2 || v.Unreachable != 1 || !v.Blocked ||
		PickupQuote(&s, p, c).Status != PickupBlocked {
		t.Fatalf("don't move stock for a terminal all-infeasible request: %+v", v)
	}
}
