package river

import (
	"encoding/json"
	"errors"
	"maps"
	"math"
	"reflect"
	"testing"
)

func TestToolUpgradeAtomicPurchaseAndReplayAfterReload(t *testing.T) {
	type snapshot struct {
		State    *State       `json:"world"`
		Progress ToolProgress `json:"toolProgress,omitempty"`
	}
	s := New()
	s.Coins, s.Wood = 150, 15
	s.Level, s.Can = 4, 72
	s.Economy.Bag = map[FarmItem]int{OreItem: 4, StoneItem: 35 * StackLimit}
	before := maps.Clone(s.Economy.Bag)
	p, c := ToolProgress{}, DefaultToolUpgradeCatalog()
	ticket, err := s.PreviewToolUpgrade(&p, c, UpgradeAxe, true)
	if err != nil || ticket.Offer() != (ToolUpgradeOffer{UpgradeAxe, 1, ToolUpgradePrice{120, 10, 4}}) {
		t.Fatalf("preview: %v %v", ticket, err)
	}
	if p != (ToolProgress{}) || s.Coins != 150 || s.Wood != 15 || s.Economy.TransactionSeq != 0 || !maps.Equal(s.Economy.Bag, before) {
		t.Fatal("preview mutated")
	}
	alias := *ticket
	event, err := s.CommitToolUpgrade(&p, c, ticket, true)
	if err != nil || p != (ToolProgress{Axe: 1}) || s.Coins != 30 || s.Wood != 5 ||
		s.BagQty(OreItem) != 0 || s.BagQty(StoneItem) != 35*StackLimit || s.Level != 4 || s.Can != 72 ||
		event.Sequence != 1 || event.Transaction.EventKind != EventUpgrade || event.Transaction.SourceID != "tool:axe/tier:1" {
		t.Fatalf("commit: %+v %+v %v", p, event, err)
	}
	if e, err := s.CommitToolUpgrade(&p, c, &alias, true); !errors.Is(err, ErrToolUpgradeStale) || !reflect.DeepEqual(e, EconomyEvent{}) {
		t.Fatalf("replay: %+v %v", e, err)
	}
	encoded, err := json.Marshal(snapshot{s, p})
	if err != nil {
		t.Fatal(err)
	}
	var loaded snapshot
	if err := json.Unmarshal(encoded, &loaded); err != nil {
		t.Fatal(err)
	}
	if loaded.Progress != p || loaded.State.Economy.TransactionSeq != 1 || loaded.State.Coins != 30 || loaded.State.Wood != 5 || loaded.State.BagQty(OreItem) != 0 {
		t.Fatal("round trip changed progress or economy")
	}
	loaded.State.Coins, loaded.State.Wood = 150, 15
	loaded.State.Economy.Bag[OreItem] = 4
	if _, err := loaded.State.PreviewToolUpgrade(&loaded.Progress, c, UpgradeAxe, true); !errors.Is(err, ErrToolUpgradeMaxed) {
		t.Fatalf("fresh purchase after reload: %v", err)
	}
	if loaded.State.Economy.TransactionSeq != 1 || loaded.State.Coins != 150 || loaded.State.Wood != 15 || loaded.State.BagQty(OreItem) != 4 {
		t.Fatal("replay attempt changed balances")
	}
	var old snapshot
	if err := json.Unmarshal([]byte(`{"world":{}}`), &old); err != nil || old.Progress != (ToolProgress{}) || !old.Progress.Valid() {
		t.Fatalf("legacy omitted tiers: %+v %v", old.Progress, err)
	}
}

func TestToolUpgradeRejectsUnaffordableAndInvalidPrices(t *testing.T) {
	for _, tc := range []struct {
		name   string
		adjust func(*State, *ToolUpgradeCatalog, *ToolProgress)
		want   error
	}{
		{"coins", func(s *State, _ *ToolUpgradeCatalog, _ *ToolProgress) { s.Coins = 119 }, ErrEconomyFunds},
		{"wood", func(s *State, _ *ToolUpgradeCatalog, _ *ToolProgress) { s.Wood = 9 }, ErrEconomyFunds},
		{"ore", func(s *State, _ *ToolUpgradeCatalog, _ *ToolProgress) { s.Economy.Bag[OreItem] = 3 }, ErrEconomyInput},
		{"sequence overflow", func(s *State, _ *ToolUpgradeCatalog, _ *ToolProgress) { s.Economy.TransactionSeq = math.MaxUint64 }, ErrEconomyInvalid},
		{"negative cost overflow", func(_ *State, c *ToolUpgradeCatalog, _ *ToolProgress) { c.Hoe.Coins = math.MinInt }, ErrToolUpgradeInvalid},
		{"oversized ore", func(_ *State, c *ToolUpgradeCatalog, _ *ToolProgress) { c.Hoe.Ore = math.MaxInt }, ErrToolUpgradeInvalid},
		{"empty price", func(_ *State, c *ToolUpgradeCatalog, _ *ToolProgress) { c.Hoe = ToolUpgradePrice{} }, ErrToolUpgradeInvalid},
		{"bad saved tier", func(_ *State, _ *ToolUpgradeCatalog, p *ToolProgress) { p.Axe = 2 }, ErrToolUpgradeInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c, p := fundedToolUpgrade(), DefaultToolUpgradeCatalog(), ToolProgress{}
			tc.adjust(s, &c, &p)
			before, _ := json.Marshal(s)
			initial := p
			if ticket, err := s.PreviewToolUpgrade(&p, c, UpgradeHoe, true); !errors.Is(err, tc.want) || ticket != nil {
				t.Fatalf("got %v %v, want %v", ticket, err, tc.want)
			}
			after, _ := json.Marshal(s)
			if string(before) != string(after) || p != initial {
				t.Fatal("failed purchase changed state")
			}
		})
	}
	c := DefaultToolUpgradeCatalog()
	if _, err := c.Offer(ToolProgress{}, "watering"); !errors.Is(err, ErrToolUpgradeInvalid) {
		t.Fatalf("watering must not get a competing upgrade: %v", err)
	}
}

func fundedToolUpgrade() *State {
	s := New()
	s.Coins, s.Wood = 200, 15
	s.Economy.Bag = map[FarmItem]int{OreItem: 5}
	return s
}

func TestToolUpgradeStaleCancelAndLocation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		adjust func(*State, *ToolUpgradeCatalog, *ToolProgress, *ToolUpgradeTicket) bool
		want   error
	}{
		{"price", func(_ *State, c *ToolUpgradeCatalog, _ *ToolProgress, _ *ToolUpgradeTicket) bool {
			c.Hoe.Coins--
			return true
		}, ErrToolUpgradeStale},
		{"tier", func(_ *State, _ *ToolUpgradeCatalog, p *ToolProgress, _ *ToolUpgradeTicket) bool {
			p.Hoe = 1
			return true
		}, ErrToolUpgradeStale},
		{"left blacksmith", func(_ *State, _ *ToolUpgradeCatalog, _ *ToolProgress, _ *ToolUpgradeTicket) bool {
			return false
		}, ErrToolUpgradeUnavailable},
		{"cancel through copy", func(_ *State, _ *ToolUpgradeCatalog, _ *ToolProgress, t *ToolUpgradeTicket) bool {
			copy := *t
			copy.Cancel()
			return true
		}, ErrEconomyStale},
		{"spent ore in another action", func(s *State, _ *ToolUpgradeCatalog, _ *ToolProgress, _ *ToolUpgradeTicket) bool {
			s.Economy.Bag[OreItem]--
			return true
		}, ErrEconomyStale},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c, p := fundedToolUpgrade(), DefaultToolUpgradeCatalog(), ToolProgress{}
			ticket, err := s.PreviewToolUpgrade(&p, c, UpgradeHoe, true)
			if err != nil {
				t.Fatal(err)
			}
			near := tc.adjust(s, &c, &p, ticket)
			before, _ := json.Marshal(s)
			initial := p
			e, err := s.CommitToolUpgrade(&p, c, ticket, near)
			after, _ := json.Marshal(s)
			if !errors.Is(err, tc.want) || !reflect.DeepEqual(e, EconomyEvent{}) || string(before) != string(after) || p != initial {
				t.Fatalf("commit returned %+v %v or mutated", e, err)
			}
			defaultCatalog := DefaultToolUpgradeCatalog()
			p = ToolProgress{}
			if e, err := s.CommitToolUpgrade(&p, defaultCatalog, ticket, true); err == nil || e.Sequence != 0 {
				t.Fatal("invalidated confirmation could replay")
			}
		})
	}

	s, c, p := fundedToolUpgrade(), DefaultToolUpgradeCatalog(), ToolProgress{}
	if _, err := s.PreviewToolUpgrade(&p, c, UpgradeHoe, false); !errors.Is(err, ErrToolUpgradeUnavailable) {
		t.Fatalf("preview outside shop: %v", err)
	}
	c.Hoe = ToolUpgradePrice{Coins: 45, Wood: 2, Ore: 1}
	ticket, err := s.PreviewToolUpgrade(&p, c, UpgradeHoe, true)
	if err != nil {
		t.Fatal(err)
	}
	other, otherProgress := fundedToolUpgrade(), ToolProgress{}
	if _, err := other.CommitToolUpgrade(&p, c, ticket, true); !errors.Is(err, ErrToolUpgradeStale) {
		t.Fatalf("foreign economy: %v", err)
	}
	if _, err := s.CommitToolUpgrade(&otherProgress, c, ticket, true); !errors.Is(err, ErrToolUpgradeStale) {
		t.Fatalf("foreign progress: %v", err)
	}
	if e, err := s.CommitToolUpgrade(&p, c, ticket, true); err != nil || e.Sequence != 1 || p != (ToolProgress{Hoe: 1}) || s.Coins != 155 || s.Wood != 13 || s.BagQty(OreItem) != 4 {
		t.Fatalf("configured hoe price: %v %+v", err, e)
	}
}

func TestAxeStrikeBudgetKeepsProgressAndYoungTrees(t *testing.T) {
	for _, tc := range []struct{ hits, damage, base, improved int }{
		{0, 0, 0, 0}, {1, 0, 1, 1}, {3, 0, 3, 2}, {3, 1, 2, 1}, {3, 2, 1, 1}, {16, 9, 7, 6},
	} {
		if (ToolProgress{}).AxeStrikesRemaining(tc.hits, tc.damage) != tc.base ||
			(ToolProgress{Axe: 1}).AxeStrikesRemaining(tc.hits, tc.damage) != tc.improved {
			t.Fatalf("base/tier1 strike budget for %+v", tc)
		}
	}
}

func TestHoeStripLegacyPreviewAndImpact(t *testing.T) {
	s := &State{Fields: map[int]Plot{}}
	p, dir := At(60, 88), At(0, 1)
	q := p.Add(dir.Row, dir.Col)
	legacy, tier1 := ToolProgress{}, ToolProgress{Hoe: 1}
	if !reflect.DeepEqual(legacy.HoeTargets(s, p, dir), s.Targets(Hoe, p, dir, 0)) ||
		legacy.UseHoe(s, p, dir) != 1 || len(s.Fields) != 1 {
		t.Fatal("tier 0 no longer behaves like a single-cell hoe")
	}
	for _, facing := range []Cell{At(0, 1), At(0, -1), At(1, 0), At(-1, 0)} {
		s.Fields = map[int]Plot{}
		want := []Target{{p, Ready}, {p.Add(facing.Row, facing.Col), Ready}}
		if got := tier1.HoeTargets(s, p, facing); !reflect.DeepEqual(got, want) {
			t.Fatalf("facing %v: got %v want %v", facing, got, want)
		}
	}
	if tier1.UseHoe(s, p, dir) != 2 || len(s.Fields) != 2 || s.Fields[p.ID()].Bare || s.Fields[q.ID()].Bare {
		t.Fatal("expected both new plots")
	}
	// A crop growing on the first tile stays untouched but isn't a wall.
	crop := Plot{Planted: true, Crop: CropApple, Growth: .5, Moist: 37}
	s.Fields = map[int]Plot{p.ID(): crop}
	want := []Target{{p, Invalid}, {q, Ready}}
	if !reflect.DeepEqual(tier1.HoeTargets(s, p, dir), want) || tier1.UseHoe(s, p, dir) != 1 || s.Fields[p.ID()] != crop {
		t.Fatal("skip a planted first tile without erasing it")
	}
	// Planting/occupancy may change between preview and impact.
	s.Fields = map[int]Plot{}
	if got := tier1.HoeTargets(s, p, dir); got[1].Status != Ready {
		t.Fatal("fixture second tile must start clear")
	}
	s.Fields[q.ID()] = crop
	if tier1.UseHoe(s, p, dir) != 1 || s.Fields[q.ID()] != crop {
		t.Fatal("impact didn't recheck the newly occupied tile")
	}
}

func TestHoeStripBlockedGeometryBadDirectionAndTown(t *testing.T) {
	s := &State{Fields: map[int]Plot{}}
	tier := ToolProgress{Hoe: 1}
	dir, p := At(0, 1), At(60, 88)
	s.Objects = []Object{{Foot: p, Kind: Fence}}
	s.mark(0)
	if got := tier.HoeTargets(s, p, dir); len(got) != 2 || got[0].Status != Invalid || got[1].Status != Invalid || tier.UseHoe(s, p, dir) != 0 {
		t.Fatalf("cannot hoe through a fence: %v", got)
	}
	s = &State{Fields: map[int]Plot{}}
	shore := At(-1, -1)
	for row := 1; row < Rows-1 && !shore.Valid(); row++ {
		for col := 1; col < Cols-1; col++ {
			first := At(row, col)
			if Land(first) == Grass && Land(first.Add(0, 1)) == Water {
				shore = first
				break
			}
		}
	}
	if !shore.Valid() {
		t.Fatal("fixture needs an adjacent grass/water edge")
	}
	if got := tier.HoeTargets(s, shore, dir); len(got) != 2 || got[1].Status != Invalid {
		t.Fatalf("water cannot be tilled: %v", got)
	}
	for _, bad := range []Cell{At(0, 0), At(1, 1), At(0, -2), At(1, math.MaxInt)} {
		if tier.HoeTargets(s, p, bad) != nil || tier.UseHoe(s, p, bad) != 0 {
			t.Fatalf("invalid facing %v", bad)
		}
	}
	if tier.HoeTargets(s, At(-1, 93), At(1, 0)) != nil {
		t.Fatal("out-of-bounds anchor cannot till inward")
	}
	s.TownVisit = &TownVisit{}
	if tier.HoeTargets(s, p, dir) != nil || tier.UseHoe(s, p, dir) != 0 || len(s.Fields) != 0 {
		t.Fatal("hoe cannot target the farm from town")
	}
}
