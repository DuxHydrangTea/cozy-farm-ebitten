package collection

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"
)

var cropRewardReference = [3]int{10, 25, 50}

func crop(id string, item uint16) Entry {
	return Entry{ID: id, Category: "crops", Source: Harvest, ItemID: item, DisplayKey: id + ".name", HintKey: "crops.hint"}
}

func itemEvent(seq uint64, day int, source Source, item uint16, n int) Event {
	return Event{Sequence: seq, Minute: day * minutesPerDay, Source: source, Outputs: []Amount{{ItemID: item, Quantity: n}}}
}

func mustCatalog(t *testing.T, entries ...Entry) Catalog {
	t.Helper()
	c, err := NewCatalog(entries)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func mustApply(t *testing.T, c Catalog, s State, e Event) (State, Outcome) {
	t.Helper()
	next, result, err := c.ApplyCommitted(s, e)
	if err != nil {
		t.Fatal(err)
	}
	return next, result
}

func TestCommittedDiscoverySeparatedFromPossession(t *testing.T) {
	c := mustCatalog(t, crop("crop.wheat", 32), crop("crop.tomato", 33), crop("crop.carrot", 34), crop("crop.eggplant", 35))
	var oldSave State // A load with no journal; there is no bag input to migration.
	if p := c.Progress(oldSave, "crops"); p.Discovered != 0 || p.Total != 4 {
		t.Fatalf("old profile must start undiscovered: %+v", p)
	}
	result := itemEvent(1, 2, Harvest, 32, 1)
	next, out := mustApply(t, c, oldSave, result)
	if oldSave.Cursor != 0 || len(oldSave.Discoveries) != 0 || next.Cursor != 1 || !reflect.DeepEqual(out.NewEntries, []string{"crop.wheat"}) || !reflect.DeepEqual(out.NewMilestones, []string{"crops:25"}) {
		t.Fatalf("unexpected first apply: %+v / %+v / %+v", oldSave, next, out)
	}
	next2, out := mustApply(t, c, next, result)
	if !reflect.DeepEqual(next, next2) || !out.Duplicate || len(out.NewEntries) != 0 {
		t.Fatalf("a duplicate replay mutated progress: %+v", out)
	}
	next3, out := mustApply(t, c, next, itemEvent(2, 3, Harvest, 32, 3))
	if got := next3.Discoveries["crop.wheat"]; got != (Discovery{Category: "crops", FirstDay: 3, Quantity: 4}) || len(out.NewEntries)+len(out.NewMilestones) != 0 {
		t.Fatalf("repeat quantity first day/discovery: %+v / %+v", got, out)
	}
	if next.Discoveries["crop.wheat"].Quantity != 1 {
		t.Fatal("candidate aliases prior discovery map")
	}
}

func TestRouteRejectsUncommittedOrWrongMutations(t *testing.T) {
	egg := Entry{ID: "animal.egg", Category: "animals", Source: Animal, ItemID: 65, DisplayKey: "egg.name", HintKey: "egg.hint"}
	fish := Entry{ID: "fish.common", Category: "fish", Source: Fishing, ItemID: 74, DisplayKey: "fish.name", HintKey: "fish.hint"}
	c := mustCatalog(t, crop("crop.wheat", 32), egg, fish)
	for _, tc := range []struct {
		name string
		e    Event
	}{
		{"unknown kind (sale/purchase/shipping not an acquisition)", itemEvent(1, 0, 255, 32, 1)},
		{"zero cursor", itemEvent(0, 0, Harvest, 32, 1)},
		{"gap", itemEvent(2, 0, Harvest, 32, 1)},
		{"unknown item", itemEvent(1, 0, Gather, 70, 1)},
		{"wrong source", itemEvent(1, 0, Processing, 32, 1)},
		{"zero", itemEvent(1, 0, Harvest, 32, 0)},
		{"negative", itemEvent(1, 0, Harvest, 32, -1)},
		{"outside known day boundary", itemEvent(1, -2, Harvest, 32, 1)},
		{"ambiguous observation metadata", Event{Sequence: 1, Minute: 0, Source: Harvest, SpotID: "spot.1", Outputs: []Amount{{ItemID: 32, Quantity: 1}}}},
		{"invalid second line keeps first unapplied", Event{Sequence: 1, Minute: 0, Source: Harvest, Outputs: []Amount{{ItemID: 32, Quantity: 1}, {ItemID: 33, Quantity: 1}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var old State
			next, result, err := c.ApplyCommitted(old, tc.e)
			if err == nil || !reflect.DeepEqual(next, old) || !reflect.DeepEqual(result, Outcome{}) {
				t.Fatalf("accepted invalid event: %+v %+v %v", next, result, err)
			}
		})
	}
	s, _ := mustApply(t, c, State{}, itemEvent(1, 0, Animal, 65, 2)) // Amount actually fit, not warehouse total.
	s, _ = mustApply(t, c, s, itemEvent(2, 1, Fishing, 74, 1))
	if s.Discoveries["animal.egg"] != (Discovery{Category: "animals", FirstDay: 1, Quantity: 2}) || s.Discoveries["fish.common"].Quantity != 1 {
		t.Fatal(s)
	}
	if _, _, err := c.ApplyCommitted(s, itemEvent(3, 0, Fishing, 74, 1)); err == nil {
		t.Fatal("backward clock accepted")
	}
}

func TestMilestoneStableAcrossExpansionAndAtomicClaim(t *testing.T) {
	one, two, three, four, five := crop("crop.wheat", 32), crop("crop.tomato", 33), crop("crop.carrot", 34), crop("crop.eggplant", 35), crop("crop.corn", 36)
	var s State
	c := mustCatalog(t, one, two)
	s, out := mustApply(t, c, s, itemEvent(1, 0, Harvest, 32, 1))
	if !reflect.DeepEqual(out.NewMilestones, []string{"crops:25", "crops:50"}) {
		t.Fatal(out)
	}
	expanded := mustCatalog(t, one, two, three, four, five)
	if p := expanded.Progress(s, "crops"); p != (Progress{Discovered: 1, Total: 5}) {
		t.Fatal(p)
	}
	plan, err := expanded.PlanClaim(s, "crops:50")
	if err != nil || s.Milestones["crops:50"].Claimed || !plan.Next.Milestones["crops:50"].Claimed || plan.Reward.Coins != 25 {
		t.Fatalf("pending not preserved / plan not isolated: %+v %+v %v", s, plan, err)
	}
	// A full bag or denied durable writer means the caller discards the plan, not the pending reward.
	retry, err := expanded.PlanClaim(s, "crops:50")
	if err != nil || !reflect.DeepEqual(retry, plan) {
		t.Fatalf("failed commit changed the old snapshot: %+v %v", retry, err)
	}
	s = plan.Next
	if _, err := expanded.PlanClaim(s, "crops:50"); !errors.Is(err, ErrClaimed) {
		t.Fatalf("repeated claim: %v", err)
	}
	s, out = mustApply(t, expanded, s, itemEvent(2, 2, Harvest, 33, 1))
	if len(out.NewMilestones) > 0 {
		t.Fatalf("duplicate milestone after new threshold: %+v", out)
	}
	if _, err := expanded.PlanClaim(s, "crops:100"); !errors.Is(err, ErrNotEarned) {
		t.Fatal(err)
	}
	for i, item := range []uint16{34, 35, 36} {
		s, _ = mustApply(t, expanded, s, itemEvent(uint64(i+3), 3, Harvest, item, 1))
	}
	if _, err := expanded.PlanClaim(s, "crops:100"); err != nil {
		t.Fatal(err)
	}
}

func TestDisabledOrMissingEntriesRetainedWithoutNewCredit(t *testing.T) {
	one, two := crop("crop.wheat", 32), crop("crop.tomato", 33)
	base := mustCatalog(t, one, two)
	s, _ := mustApply(t, base, State{}, itemEvent(1, 0, Harvest, 32, 1))
	one.Disabled = true
	filtered := mustCatalog(t, one, two)
	missing := mustCatalog(t, two)
	for _, c := range []Catalog{filtered, missing} {
		if err := s.Validate(); err != nil {
			t.Fatal(err)
		}
		if p := c.Progress(s, "crops"); p != (Progress{Discovered: 0, Total: 1}) {
			t.Fatal(p)
		}
		if _, _, err := c.ApplyCommitted(s, itemEvent(2, 0, Harvest, 32, 1)); err == nil {
			t.Fatal("disabled/missing entry recorded")
		}
		if _, err := c.PlanClaim(s, "crops:25"); err != nil {
			t.Fatal("pending previously earned still claimable within visible category", err)
		}
	}
	if len(s.Discoveries) != 1 || base.Progress(s, "crops").Discovered != 1 {
		t.Fatal("progress lost on catalog re-enable")
	}
	two.Disabled = true
	hidden := mustCatalog(t, one, two)
	if _, err := hidden.PlanClaim(s, "crops:25"); !errors.Is(err, ErrDisabled) {
		t.Fatal(err)
	}
}

func TestNaturePerVerifiedSpotDayAndSaveRoundTrip(t *testing.T) {
	c := mustCatalog(t, Entry{ID: "nature.butterfly", Category: "nature", Source: Observation, ObservationID: "butterfly", Spots: []string{"town.pond1", "farm.orchard1"}, DisplayKey: "butterfly.name", HintKey: "butterfly.hint"})
	e := Event{Sequence: 1, Minute: 3*minutesPerDay + dawnMinute, Source: Observation, ObservationID: "butterfly", SpotID: "town.pond1"}
	s, out := mustApply(t, c, State{}, e)
	if len(out.NewMilestones) != 3 || s.Discoveries["nature.butterfly"].Quantity != 1 {
		t.Fatal(s, out)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded State
	if err = json.Unmarshal(raw, &reloaded); err != nil || !reflect.DeepEqual(s, reloaded) {
		t.Fatal(string(raw), err)
	}
	e.Sequence = 2
	ret, _, err := c.ApplyCommitted(reloaded, e)
	if !errors.Is(err, ErrAlreadyObserved) || !reflect.DeepEqual(ret, s) {
		t.Fatal(ret, err)
	}
	e.SpotID = "unverified.spot"
	if _, _, err := c.ApplyCommitted(s, e); err == nil {
		t.Fatal("invented route recorded")
	}
	e.SpotID, e.Minute = "town.pond1", 4*minutesPerDay
	if _, _, midnightErr := c.ApplyCommitted(s, e); !errors.Is(midnightErr, ErrAlreadyObserved) {
		t.Fatalf("midnight unexpectedly reset care-day limiter: %v", midnightErr)
	}
	e.Minute += dawnMinute
	next, _ := mustApply(t, c, s, e)
	if next.Discoveries["nature.butterfly"] != (Discovery{Category: "nature", FirstDay: 4, Quantity: 2}) || s.ObservedOn["town.pond1"] != 3 || next.ObservedOn["town.pond1"] != 4 {
		t.Fatal(s, next)
	}
}

func TestSnapshotAndCatalogValidation(t *testing.T) {
	e := crop("crop.wheat", 32)
	for _, entries := range [][]Entry{{e, e}, {{ID: "bad", Category: "crop", Source: Harvest, ItemID: 0, DisplayKey: "ok", HintKey: "ok"}}, {{ID: "wrong place", Category: "crop", Source: Harvest, ItemID: 32, DisplayKey: "ok", HintKey: "ok"}}} {
		if _, err := NewCatalog(entries); !errors.Is(err, ErrCatalog) {
			t.Fatal(entries, err)
		}
	}
	c := mustCatalog(t, e)
	invalid := []State{{Schema: UnitSchemaVersion + 1}, {Schema: 1, Cursor: 1, LastMinute: 0, Discoveries: map[string]Discovery{"ok": {FirstDay: 2, Quantity: 1}}}, {Schema: 1, Cursor: 1, LastMinute: 1, Discoveries: map[string]Discovery{"crop.wheat": {FirstDay: 0, Quantity: 0}}}}
	for _, s := range invalid {
		if err := s.Validate(); !errors.Is(err, ErrState) {
			t.Fatal(s, err)
		}
	}
	s := State{Schema: 1, Cursor: 1, LastMinute: 0, Discoveries: map[string]Discovery{"crop.wheat": {Category: "crops", FirstDay: 1, Quantity: math.MaxUint64}}}
	next, _, err := c.ApplyCommitted(s, itemEvent(2, 0, Harvest, 32, 1))
	if !errors.Is(err, ErrQuantity) || !reflect.DeepEqual(next, s) {
		t.Fatal(next, err)
	}
}

func TestV1ClaimCandidateDoesNotAliasSource(t *testing.T) {
	one := crop("crop.wheat", 32)
	c := mustCatalog(t, one)
	s, _ := mustApply(t, c, State{}, itemEvent(1, 0, Harvest, 32, 1))
	plan, err := c.PlanClaim(s, "crops:25")
	if err != nil || plan.Reward.Coins != 10 {
		t.Fatal(plan, err)
	}
	plan.Next.Discoveries["crop.wheat"] = Discovery{Category: "crops", FirstDay: 1, Quantity: 9}
	if s.Discoveries["crop.wheat"].Quantity != 1 {
		t.Fatal("claim candidate aliases source")
	}
}

func TestPresentationHidesUnknownLabelsAndCatalogCopiesAnchors(t *testing.T) {
	e := Entry{ID: "nature.butterfly", Category: "nature", Source: Observation,
		ObservationID: "butterfly", Spots: []string{"town.pond1"}, DisplayKey: "butterfly.name", HintKey: "nature.garden"}
	c := mustCatalog(t, e)
	e.Spots[0] = "elsewhere"
	rows := c.Entries(State{}, "nature")
	if len(rows) != 1 || rows[0].Discovered || rows[0].DisplayKey != "" || rows[0].HintKey != "nature.garden" {
		t.Fatalf("undiscovered presentation leaks labels or loses hint: %+v", rows)
	}
	s, _ := mustApply(t, c, State{}, Event{Sequence: 1, Minute: 420, Source: Observation, ObservationID: "butterfly", SpotID: "town.pond1"})
	if got := c.Entries(s, "nature"); len(got) != 1 || !got[0].Discovered || got[0].DisplayKey != "butterfly.name" || got[0].FirstDay != 1 || got[0].Quantity != 1 {
		t.Fatalf("discovered presentation mismatch: %+v", got)
	}
}

func TestClaimSnapshotRoundTripRefusesReplay(t *testing.T) {
	c := mustCatalog(t, crop("crop.wheat", 32))
	s, _ := mustApply(t, c, State{}, itemEvent(1, 0, Harvest, 32, 1))
	type profile struct {
		Journal State
		Coins   int
	}
	committed := profile{Journal: s, Coins: 100}
	before, _ := json.Marshal(committed)
	makeCandidate := func(source profile) profile {
		t.Helper()
		plan, err := c.PlanClaim(source.Journal, "crops:25")
		if err != nil {
			t.Fatal(err)
		}
		return profile{Journal: plan.Next, Coins: source.Coins + plan.Reward.Coins}
	}
	_ = makeCandidate(committed) // Refuse the first staged write.
	actual, _ := json.Marshal(committed)
	if string(actual) != string(before) {
		t.Fatalf("a refused write changed the source: %s != %s", actual, before)
	}
	newProfile, err := json.Marshal(makeCandidate(committed))
	if err != nil {
		t.Fatal(err)
	}
	var loaded profile
	if err := json.Unmarshal(newProfile, &loaded); err != nil || loaded.Coins != 110 {
		t.Fatalf("new snapshot: %+v %v", loaded, err)
	}
	if _, err := c.PlanClaim(loaded.Journal, "crops:25"); !errors.Is(err, ErrClaimed) {
		t.Fatalf("paid course replayed after reload: %v", err)
	}
	if _, err := c.PlanClaim(loaded.Journal, "crops:50"); err != nil {
		t.Fatalf("one claim disabled another pending milestone: %v", err)
	}
}

func TestLegacyPossessionBadgeDoesNotBecomeDiscovery(t *testing.T) {
	c := mustCatalog(t, crop("crop.wheat", 32), crop("crop.tomato", 33))
	var old struct {
		Bag      map[uint16]int
		Shipping map[uint16]int
		Journal  State
	}
	if err := json.Unmarshal([]byte(`{"Bag":{"32":9},"Shipping":{"33":4}}`), &old); err != nil {
		t.Fatal(err)
	}
	// The future adapter may use current positive holdings as a badge, not an
	// event or migration journal. This stand-alone fixture has no River writer.
	owned := map[uint16]bool{32: old.Bag[32] > 0, 33: old.Shipping[33] > 0}
	for _, row := range c.EntriesWithOwnership(old.Journal, "crops", owned) {
		if !row.CurrentlyOwned || row.Discovered || row.Quantity != 0 || row.FirstDay != 0 || row.DisplayKey != "" {
			t.Fatalf("ownership gained invented history: %+v", row)
		}
	}
	if p := c.Progress(old.Journal, "crops"); p != (Progress{Discovered: 0, Total: 2}) {
		t.Fatal(p)
	}
	if _, err := c.PlanCoinClaim(old.Journal, "crops:25", 10, 100); !errors.Is(err, ErrNotEarned) {
		t.Fatalf("owned-only save earned reward: %v", err)
	}
	s, _ := mustApply(t, c, old.Journal, itemEvent(1, 1, Harvest, 32, 1))
	// Sell all items; possession may disappear but earned history remains.
	byID := make(map[string]EntryView)
	for _, row := range c.EntriesWithOwnership(s, "crops", nil) {
		byID[row.ID] = row
	}
	if v := byID["crop.wheat"]; v.CurrentlyOwned || !v.Discovered || v.Quantity != 1 || v.FirstDay != 2 {
		t.Fatal(v)
	}
}

func TestSmallGroupsAllMilestonesPayOnceAcrossReload(t *testing.T) {
	for _, n := range []int{2, 3} {
		t.Run(string(rune('0'+n)), func(t *testing.T) {
			entries := []Entry{crop("crop.wheat", 32), crop("crop.tomato", 33), crop("crop.carrot", 34)}[:n]
			c := mustCatalog(t, entries...)
			e := Event{Sequence: 1, Source: Harvest, Minute: 360}
			for _, entry := range entries {
				e.Outputs = append(e.Outputs, Amount{ItemID: entry.ItemID, Quantity: 1})
			}
			s, out := mustApply(t, c, State{}, e)
			if !reflect.DeepEqual(out.NewMilestones, []string{"crops:25", "crops:50", "crops:100"}) {
				t.Fatal(out)
			}
			wallet, limit := 195, 200
			for i, pct := range []string{"25", "50", "100"} {
				milestone := "crops:" + pct
				// Even a large pending group does not partially pay at the cap.
				if _, err := c.PlanCoinClaim(s, milestone, wallet, limit); !errors.Is(err, ErrWalletCapacity) || s.Milestones[milestone].Claimed {
					t.Fatalf("cap consumed a pending reward: %v", err)
				}
				// Simulate ordinary expenditures before retry, not a grant.
				wallet = limit - cropRewardReference[i]
				plan, err := c.PlanCoinClaim(s, milestone, wallet, limit)
				if err != nil || plan.CoinsBefore != wallet || plan.CoinsAfter != limit || s.Milestones[milestone].Claimed {
					t.Fatalf("boundary preview: %+v %v", plan, err)
				}
				s = plan.Next
				// Simulate atomic durable profile state in the pure unit test.
				bytes, err := json.Marshal(s)
				var reload State
				if err != nil || json.Unmarshal(bytes, &reload) != nil {
					t.Fatal(err)
				}
				s = reload
				if _, err := c.PlanCoinClaim(s, milestone, 0, limit); !errors.Is(err, ErrClaimed) {
					t.Fatalf("claimed milestone paid twice after reload: %v", err)
				}
				wallet = 195
			}
			if len(s.Milestones) != 3 {
				t.Fatal(s)
			}
			for id, m := range s.Milestones {
				if !m.Claimed {
					t.Fatalf("left pending %s", id)
				}
			}
			if _, err := c.PlanCoinClaim(s, "crops:25", math.MaxInt, math.MaxInt); !errors.Is(err, ErrClaimed) {
				t.Fatal(err)
			}
		})
	}
}

func TestWalletIntegerLimitDoesNotWrapOrConsumePending(t *testing.T) {
	c := mustCatalog(t, crop("crop.wheat", 32))
	s, _ := mustApply(t, c, State{}, itemEvent(1, 0, Harvest, 32, 1))
	for _, tc := range []struct{ coins, cap int }{{math.MaxInt, math.MaxInt}, {math.MaxInt - 9, math.MaxInt}, {-1, 100}, {11, 10}} {
		if _, err := c.PlanCoinClaim(s, "crops:25", tc.coins, tc.cap); !errors.Is(err, ErrWalletCapacity) || s.Milestones["crops:25"].Claimed {
			t.Fatal(tc, err)
		}
	}
	plan, err := c.PlanCoinClaim(s, "crops:25", math.MaxInt-10, math.MaxInt)
	if err != nil || plan.CoinsAfter != math.MaxInt {
		t.Fatal(plan, err)
	}
}

func TestObservationFixtureHourWindow(t *testing.T) {
	e := Entry{ID: "nature.butterfly", Category: "nature", Source: Observation, ObservationID: "butterfly", Spots: []string{"garden-butterfly"}, DisplayKey: "butterfly.name", HintKey: "nature.garden", Hours: ObservationWindow{Start: 7 * 60, End: 18 * 60}}
	c := mustCatalog(t, e)
	for _, tc := range []struct {
		minute   int
		accepted bool
	}{{419, false}, {420, true}, {1079, true}, {1080, false}, {minutesPerDay + 419, false}, {minutesPerDay + 420, true}} {
		s, next, err := c.ApplyCommitted(State{}, Event{Source: Observation, Sequence: 1, Minute: tc.minute, ObservationID: "butterfly", SpotID: "garden-butterfly"})
		if tc.accepted {
			if err != nil || s.Discoveries["nature.butterfly"].Quantity != 1 || len(next.NewEntries) != 1 {
				t.Fatal(tc, s, next, err)
			}
		} else if !errors.Is(err, ErrObservationTime) || !reflect.DeepEqual(s, State{}) {
			t.Fatal(tc, s, next, err)
		}
	}
	e.Hours = ObservationWindow{Start: 1080, End: 420}
	if _, err := NewCatalog([]Entry{e}); !errors.Is(err, ErrCatalog) {
		t.Fatal(err)
	}
}

func TestMalformedPayoutAndEarnedEvidenceRefused(t *testing.T) {
	c := mustCatalog(t, crop("crop.wheat", 32), Entry{ID: "fish.common", Category: "fish", Source: Fishing, ItemID: 74, DisplayKey: "fish.name", HintKey: "fish.hint"})
	s, _ := mustApply(t, c, State{}, itemEvent(1, 0, Harvest, 32, 1))
	for _, tc := range []struct {
		name, target string
		mutate       func(*State)
	}{
		{"arbitrary coins", "crops:25", func(p *State) { m := p.Milestones["crops:25"]; m.Reward.Coins = 1000000; p.Milestones["crops:25"] = m }},
		{"unverified item", "crops:25", func(p *State) {
			m := p.Milestones["crops:25"]
			m.Reward = Reward{ItemID: 99, Quantity: 1}
			p.Milestones["crops:25"] = m
		}},
		{"cross-category evidence absent", "fish:25", func(p *State) { p.Milestones["fish:25"] = p.Milestones["crops:25"] }},
		{"insufficient evidence for claimed threshold", "crops:100", func(p *State) { m := p.Milestones["crops:100"]; m.TotalAtEarn = 2; p.Milestones["crops:100"] = m }},
		{"earned before discovery", "crops:25", func(p *State) { d := p.Discoveries["crop.wheat"]; d.FirstDay = 2; p.Discoveries["crop.wheat"] = d }},
		{"known entry category relabeled", "fish:25", func(p *State) {
			d := p.Discoveries["crop.wheat"]
			d.Category = "fish"
			p.Discoveries["crop.wheat"] = d
			p.Milestones["fish:25"] = p.Milestones["crops:25"]
			delete(p.Milestones, "crops:25")
			delete(p.Milestones, "crops:50")
			delete(p.Milestones, "crops:100")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := s.clone()
			tc.mutate(&bad)
			raw, err := json.Marshal(bad)
			var loaded State
			if err != nil || json.Unmarshal(raw, &loaded) != nil {
				t.Fatal(err)
			}
			if _, err := c.PlanCoinClaim(loaded, tc.target, 0, math.MaxInt); !errors.Is(err, ErrState) {
				t.Fatalf("malformed state would grant: %s (%v)", raw, err)
			}
		})
	}
}

func TestCatalogShrinkCanEarnMissingMilestoneOnlyOnNewDiscovery(t *testing.T) {
	entries := []Entry{crop("crop.wheat", 32), crop("crop.tomato", 33), crop("crop.carrot", 34), crop("crop.eggplant", 35), crop("crop.corn", 36), crop("crop.pumpkin", 37), crop("crop.white-carrot", 38), crop("crop.cabbage", 39)}
	wide := mustCatalog(t, entries...)
	s, out := mustApply(t, wide, State{}, itemEvent(1, 0, Harvest, 32, 1))
	if len(out.NewMilestones) != 0 {
		t.Fatal(out)
	}
	narrow := mustCatalog(t, entries[:4]...)
	if narrow.Progress(s, "crops") != (Progress{1, 4}) {
		t.Fatal(s)
	}
	if _, err := narrow.PlanClaim(s, "crops:25"); !errors.Is(err, ErrNotEarned) {
		t.Fatal("resize earned without mutation", err)
	}
	s, out = mustApply(t, narrow, s, itemEvent(2, 0, Harvest, 32, 1))
	if len(out.NewMilestones) != 0 {
		t.Fatal("repeat unlocked due to resize", out)
	}
	s, out = mustApply(t, narrow, s, itemEvent(3, 0, Harvest, 33, 1))
	if !reflect.DeepEqual(out.NewMilestones, []string{"crops:25", "crops:50"}) {
		t.Fatal(out)
	}
	// Catalog can retire the exact acquired rows. Claims earned with real
	// historical rows remain valid if that category stays visible.
	retired := mustCatalog(t, entries[2:4]...)
	if err := retired.ValidateState(s); err != nil || retired.Progress(s, "crops") != (Progress{0, 2}) {
		t.Fatal(s, err)
	}
	if _, err := retired.PlanCoinClaim(s, "crops:50", 0, 100); err != nil {
		t.Fatal("lost historically earned reward", err)
	}
}

func TestV1RejectsOldDraftAnimalPayoutEvenWithEvidence(t *testing.T) {
	egg := Entry{ID: "animal.egg", Category: "animals", Source: Animal, ItemID: 65, DisplayKey: "animal.egg.name", HintKey: "animals.hint"}
	c := mustCatalog(t, egg)
	s, _ := mustApply(t, c, State{}, itemEvent(1, 0, Animal, 65, 1))
	if got := s.Milestones["animals:25"].Reward.Coins; got != 5 {
		t.Fatalf("earned %d, want 5", got)
	}
	for _, claimed := range []bool{false, true} {
		old := s.clone()
		m := old.Milestones["animals:25"]
		m.Reward.Coins, m.Claimed = 10, claimed
		old.Milestones["animals:25"] = m
		if err := c.ValidateState(old); !errors.Is(err, ErrState) {
			t.Fatalf("pre-release draft reward accepted (claimed=%v): %v", claimed, err)
		}
	}
	if _, ok := MilestoneReward("animals:75"); ok {
		t.Fatal("unknown milestone accepted")
	}
}
