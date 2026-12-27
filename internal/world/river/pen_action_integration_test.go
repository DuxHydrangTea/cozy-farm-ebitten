package river

import (
	"bytes"
	"errors"
	"reflect"
	"slices"
	"testing"
)

// Use the same large pasture footprint audited by L1, but allocate the new
// house through gameplay Place at tier one. All levels and animal purchases
// in these tests use L2's real one-shot transactions rather than fixture edits.
func penActionLargePasture(t *testing.T, kind Kind) (*State, Cell, Cell) {
	t.Helper()
	s := cleanPastureFixture(t)
	foot, gate := At(76, 122), At(87, 122)
	s.Stock[kind], s.Stock[Fence], s.Stock[Gate] = 1, 100, 10
	o, ok := s.NewCustomPenObject(kind, foot)
	if !ok || o.Pen.ID != 1 || s.NextPenID != 0 {
		t.Fatal("new pen proposal did not remain read-only")
	}
	if e := s.Place(o, -1, true); e != "" {
		t.Fatal(e)
	}
	if s.NextPenID != 1 || s.Stock[kind] != 0 || s.Version != PenSaveVersion {
		t.Fatal("placement did not commit exactly one stock item and stable ID")
	}
	if e := s.Place(Object{Kind: Gate, Foot: gate}, -1, true); e != "" {
		t.Fatal(e)
	}
	for r := 72; r <= 87; r++ {
		for c := 112; c <= 132; c++ {
			p := At(r, c)
			if (r == 72 || r == 87 || c == 112 || c == 132) && p != gate {
				if e := s.Place(Object{Kind: Fence, Foot: p}, -1, true); e != "" {
					t.Fatalf("fence %v: %s", p, e)
				}
			}
		}
	}
	s.Coins, s.Wood = 10000, 1000
	s.Economy.Bag[StoneItem] = 1000
	s.Economy.Bag[RationItem] = 100
	return s, foot, At(72, 118)
}

func assertPenActionNoop(t *testing.T, s *State, index int, action PenAction, reason PenActionReason) {
	t.Helper()
	ref, ok := s.PenRefAt(index)
	if !ok {
		t.Fatal("missing pen ref")
	}
	before := penActionBytes(t, s)
	q := s.QuotePenAction(ref, action)
	if q.Enabled || q.Reason != reason {
		t.Fatalf("wrong disabled quote %+v want reason %v", q, reason)
	}
	if ticket, err := s.BeginPenAction(ref, action); ticket != nil || !errors.Is(err, ErrPenActionUnavailable) {
		t.Fatalf("disabled intent accepted: %v/%v", ticket, err)
	}
	if !bytes.Equal(before, penActionBytes(t, s)) {
		t.Fatal("disabled action mutated durable state")
	}
}

func TestPenActionRealPastureThreeTiers(t *testing.T) {
	for _, kind := range []Kind{Coop, Barn} {
		t.Run(Catalog[kind].Name, func(t *testing.T) {
			s, foot, gap := penActionLargePasture(t, kind)
			item := EggItem
			if kind == Barn {
				item = MilkItem
			}
			penID := s.NextPenID
			stock := s.Stock
			nextAnimal := s.NextAnimal
			for level := 1; level <= 3; level++ {
				i := s.Index(foot)
				capacity := 4 * level
				p, ok := s.PenStatusAt(i)
				if !ok || p.Mode != PenCustom || p.Level != level || p.Capacity != capacity || p.Ref.ID != penID || p.Reason != PenReady {
					t.Fatalf("tier %d status=%+v", level, p)
				}
				for len(s.Objects[i].Herd) < capacity {
					before := s.Coins
					seq := s.Economy.TransactionSeq
					ref, _ := s.PenRefAt(i)
					ticket, err := s.BeginPenAction(ref, PenBuyAnimal)
					if err != nil || ticket.Quote().Cost.Coins != PenAnimalPrice(kind) {
						t.Fatalf("buy quote %+v err=%v", ticket, err)
					}
					q, err := s.CommitPenAction(ticket)
					nextAnimal++
					o := s.Objects[i]
					if err != nil || q.Cost.Coins != PenAnimalPrice(kind) || s.Coins != before-q.Cost.Coins || s.Economy.TransactionSeq != seq+1 || s.NextAnimal != nextAnimal || o.Herd[len(o.Herd)-1].ID != nextAnimal || o.Pen.ID != penID || s.NextPenID != penID {
						t.Fatalf("purchase did not apply one debit/ID: %+v err=%v", q, err)
					}
				}
				assertPenActionNoop(t, s, i, PenBuyAnimal, PenActionFull)
				before := penActionBytes(t, s)
				if s.BuyAnimal(i) || !bytes.Equal(before, penActionBytes(t, s)) {
					t.Fatal("legacy buy endpoint bypassed cap")
				}
				if level == 3 {
					assertPenActionNoop(t, s, i, PenUpgrade, PenActionMaxLevel)
					break
				}
				// A real layout change invalidates not only the current
				// preview but also the old ticket after identical repair.
				ref, _ := s.PenRefAt(i)
				stale, err := s.BeginPenAction(ref, PenUpgrade)
				if err != nil {
					t.Fatal(err)
				}
				if !s.Remove(s.Index(gap)) {
					t.Fatal("remove rail")
				}
				i = s.Index(foot)
				p, _ = s.PenStatusAt(i)
				if p.Reason != PenOpenBoundary || p.Capacity != 0 || p.HerdCount != capacity {
					t.Fatalf("broken pasture %+v", p)
				}
				assertPenActionNoop(t, s, i, PenUpgrade, PenActionLayoutBlocked)
				assertPenActionNoop(t, s, i, PenBuyAnimal, PenActionLayoutBlocked)
				if e := s.Place(Object{Kind: Fence, Foot: gap}, -1, true); e != "" {
					t.Fatal(e)
				}
				i = s.Index(foot)
				before = penActionBytes(t, s)
				if _, err := s.CommitPenAction(stale); !errors.Is(err, ErrPenActionStale) || !bytes.Equal(before, penActionBytes(t, s)) {
					t.Fatalf("old ticket survived actual break/repair: %v", err)
				}
				// Every resource is quoted/debited atomically. No partial
				// payment or metadata change when any one input is missing.
				cost, ok := PenUpgradePrice(kind, level+1)
				if !ok {
					t.Fatal("cost unavailable")
				}
				coins, wood, stone := s.Coins, s.Wood, s.BagQty(StoneItem)
				s.Coins = cost.Coins - 1
				assertPenActionNoop(t, s, i, PenUpgrade, PenActionFunds)
				s.Coins = coins
				s.Wood = cost.Wood - 1
				assertPenActionNoop(t, s, i, PenUpgrade, PenActionMaterials)
				s.Wood = wood
				s.Economy.Bag[StoneItem] = cost.Stone - 1
				assertPenActionNoop(t, s, i, PenUpgrade, PenActionMaterials)
				s.Economy.Bag[StoneItem] = stone
				ref, _ = s.PenRefAt(i)
				ticket, err := s.BeginPenAction(ref, PenUpgrade)
				if err != nil {
					t.Fatal(err)
				}
				q := ticket.Quote()
				if q.Cost != cost || q.Capacity != capacity || q.NewCapacity != capacity+4 || q.NewLevel != level+1 {
					t.Fatalf("upgrade quote %+v", q)
				}
				prev := slices.Clone(s.Objects[i].Herd)
				seq := s.Economy.TransactionSeq
				if _, err := s.CommitPenAction(ticket); err != nil {
					t.Fatal(err)
				}
				o := s.Objects[i]
				if s.Coins != coins-cost.Coins || s.Wood != wood-cost.Wood || s.BagQty(StoneItem) != stone-cost.Stone || s.Economy.TransactionSeq != seq+1 || s.NextPenID != penID || s.NextAnimal != nextAnimal || o.Pen.ID != penID || o.Pen.Level != level+1 || !slices.Equal(o.Herd, prev) {
					t.Fatal("upgrade payment/tier/herd not preserved")
				}
			}
			i := s.Index(foot)
			herdBefore := slices.Clone(s.Objects[i].Herd)
			if s.Objects[i].Feed != 0 || s.FeedPen(i) != 36 {
				t.Fatal("12-herd trough did not fill")
			}
			if !s.Remove(s.Index(gap)) {
				t.Fatal("remove rail for 12-herd care")
			}
			i = s.Index(foot)
			status, _ := s.PenStatusAt(i)
			if status.Capacity != 0 || status.HerdCount != 12 || status.Reason != PenOpenBoundary {
				t.Fatalf("broken final tier %+v", status)
			}
			assertPenActionNoop(t, s, i, PenBuyAnimal, PenActionLayoutBlocked)
			if q := s.NextPenDawn(i); q.Producing != 12 || q.Full != 0 || q.NeedsFeed != 0 {
				t.Fatalf("broken enclosure cut care: %+v", q)
			}
			s.Advance(s.NextDawnDay()*Day + 360 - s.Minutes)
			if s.Objects[i].Feed != 24 {
				t.Fatal("not all 12 animals fed while enclosure invalid")
			}
			if got := s.CollectPenYield(i); got.ProductToBag != 12 || got.Item != item {
				t.Fatalf("broken pen collect %+v", got)
			}
			if s.BagQty(item) != 12 || !slices.Equal(s.Objects[i].Herd, herdBefore) {
				t.Fatal("herd or products lost after broken pen dawn")
			}
			if err := s.Validate(); err != nil {
				t.Fatalf("valid save rejected with open enclosure: %v", err)
			}
			if e := s.Place(Object{Kind: Fence, Foot: gap}, -1, true); e != "" {
				t.Fatal(e)
			}
			i = s.Index(foot)
			status, _ = s.PenStatusAt(i)
			if status.Capacity != 12 || status.HerdCount != 12 || status.Ref.ID != penID || !slices.Equal(s.Objects[i].Herd, herdBefore) || s.NextPenID != penID || !reflect.DeepEqual(s.Stock, stock) {
				t.Fatal("restore did not preserve herd, identity or stock")
			}
		})
	}
}

func TestPenActionRealSmallConvertedPastureRejectsUpgrade(t *testing.T) {
	for _, kind := range []Kind{Coop, Barn} {
		t.Run(Catalog[kind].Name, func(t *testing.T) {
			s, i := conversionFixture(t, kind)
			ref, _ := s.PenRefAt(i)
			q := s.QuotePenAction(ref, PenConvertCustom)
			s.Stock[Fence], s.Stock[Gate] = q.RequiredFence, q.RequiredGate
			ticket, err := s.BeginPenAction(ref, PenConvertCustom)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.CommitPenAction(ticket); err != nil {
				t.Fatal(err)
			}
			foot := s.Objects[i].Foot
			i = s.Index(foot)
			p, _ := s.PenStatusAt(i)
			t.Logf("converted small %v level %d cap %d area %d anchors %d", kind, p.Level, p.Capacity, p.AreaCapacity, p.AnchorCapacity)
			if p.Capacity != 4 || p.HerdCount != 4 || p.Mode != PenCustom {
				t.Fatalf("small conversion %+v", p)
			}
			expectedUpgradeCap := min(8, p.AreaCapacity, p.AnchorCapacity)
			if expectedUpgradeCap <= 4 {
				t.Fatal("fixture has no usable expansion")
			}
			// Reclaim usable space with actual tilling rather than a synthetic
			// capacity override. Stop at the four-animal tier boundary.
			var tilled []Cell
			for p.AreaCapacity > 4 && len(tilled) < 100 {
				var found bool
				for _, tile := range p.Usable {
					if s.CanCultivate(tile) && s.Use(Hoe, tile, At(1, 0), 0) == 1 {
						tilled = append(tilled, tile)
						found = true
						break
					}
				}
				if !found {
					t.Fatal("no usable cultivable tile")
				}
				p, _ = s.PenStatusAt(i)
			}
			t.Logf("after %d tilled cells: cap %d area %d anchors %d reason %v", len(tilled), p.Capacity, p.AreaCapacity, p.AnchorCapacity, p.Reason)
			if len(tilled) == 0 || p.AreaCapacity != 4 || p.Capacity != 4 || p.Reason != PenReady || p.HerdCount != 4 {
				t.Fatalf("failed to reach real small pasture %+v", p)
			}
			s.Coins, s.Wood = 10000, 1000
			s.Economy.Bag[StoneItem] = 1000
			assertPenActionNoop(t, s, i, PenUpgrade, PenActionNeedsSpace)
			// Clearing the same tiles unlocks actual space, without spending
			// anything on the rejected upgrade in the meantime.
			for _, tile := range tilled {
				if s.Use(Clear, tile, At(1, 0), 0) != 1 {
					t.Fatalf("clear %v", tile)
				}
			}
			ref, _ = s.PenRefAt(i)
			if q := s.QuotePenAction(ref, PenUpgrade); !q.Enabled || q.NewCapacity != expectedUpgradeCap {
				t.Fatalf("space restoration failed %+v", q)
			}
		})
	}
}
