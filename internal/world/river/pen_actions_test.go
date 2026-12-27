package river

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func penActionBytes(t *testing.T, s *State) []byte {
	t.Helper()
	b, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func TestPenActionLegacyPreviewAndPurchase(t *testing.T) {
	s := New()
	i := penIndex(t, s, Coop)
	ref, ok := s.PenRefAt(i)
	if !ok || ref.ID != 0 {
		t.Fatal("legacy ref")
	}
	before := penActionBytes(t, s)
	for range 4 {
		q := s.QuotePenAction(ref, PenBuyAnimal)
		if !q.Enabled || q.Cost.Coins != 36 || q.Capacity != 4 || q.HerdCount != 2 || q.Level != 1 || q.NewLevel != 1 {
			t.Fatalf("quote %+v", q)
		}
	}
	cancel, err := s.BeginPenAction(ref, PenBuyAnimal)
	if err != nil {
		t.Fatal(err)
	}
	cancel.Cancel()
	if _, err = s.CommitPenAction(cancel); !errors.Is(err, ErrPenActionStale) {
		t.Fatal("cancel", err)
	}
	if !bytes.Equal(before, penActionBytes(t, s)) || s.NextPenID != 0 || s.Version != 1 {
		t.Fatal("preview/cancel mutated durable state")
	}
	ticket, err := s.BeginPenAction(ref, PenBuyAnimal)
	if err != nil {
		t.Fatal(err)
	}
	twin := *ticket
	q, err := s.CommitPenAction(ticket)
	if err != nil || q.Cost.Coins != 36 || s.Coins != 64 || s.NextPenID != 1 || s.Version != PenSaveVersion || len(s.Objects[i].Herd) != 3 || s.Objects[i].Pen == nil || s.Objects[i].Pen.ID != 1 {
		t.Fatalf("buy %+v %v", q, err)
	}
	after := penActionBytes(t, s)
	if _, err = s.CommitPenAction(&twin); !errors.Is(err, ErrPenActionStale) || !bytes.Equal(after, penActionBytes(t, s)) {
		t.Fatal("duplicate")
	}
	newRef, ok := s.PenRefAt(i)
	if !ok || newRef.ID != 1 {
		t.Fatal("durable ref")
	}
	if !s.BuyAnimal(i) || s.BuyAnimal(i) || s.NextPenID != 1 || s.Coins != 28 || len(s.Objects[i].Herd) != 4 || s.Economy.TransactionSeq != 2 {
		t.Fatal("four cap or ID reuse")
	}
}
func TestPenActionResourceChangeAndReload(t *testing.T) {
	for _, name := range []string{"wallet", "wood", "bag", "animal-counter", "target", "reload"} {
		t.Run(name, func(t *testing.T) {
			s := New()
			i := penIndex(t, s, Coop)
			ref, ok := s.PenRefAt(i)
			if !ok {
				t.Fatal("ref")
			}
			ticket, err := s.BeginPenAction(ref, PenBuyAnimal)
			if err != nil {
				t.Fatal(err)
			}
			target := s
			switch name {
			case "wallet":
				s.Coins++
			case "wood":
				s.Wood++
			case "bag":
				s.Economy.Bag[StoneItem]++
			case "animal-counter":
				s.NextAnimal++
			case "target":
				s.InvalidatePenLayout()
			case "reload":
				var next State
				if err = json.Unmarshal(penActionBytes(t, s), &next); err != nil {
					t.Fatal(err)
				}
				if err = next.ValidateLoaded(); err != nil {
					t.Fatal(err)
				}
				target = &next
			}
			before := penActionBytes(t, target)
			if _, err = target.CommitPenAction(ticket); !errors.Is(err, ErrPenActionStale) || !bytes.Equal(before, penActionBytes(t, target)) {
				t.Fatalf("stale commit err=%v", err)
			}
		})
	}
}
func TestPenActionRejectedAndHighWater(t *testing.T) {
	s := New()
	i := penIndex(t, s, Coop)
	ref, _ := s.PenRefAt(i)
	s.Coins = 35
	before := penActionBytes(t, s)
	q := s.QuotePenAction(ref, PenBuyAnimal)
	if q.Enabled || q.Reason != PenActionFunds || s.BuyAnimal(i) || !bytes.Equal(before, penActionBytes(t, s)) {
		t.Fatalf("insufficient funds %+v", q)
	}
	q = s.QuotePenAction(ref, PenUpgrade)
	if q.Enabled || q.Reason != PenActionNeedCustom {
		t.Fatalf("legacy tier unchanged %+v", q)
	}
	s.Coins = 100
	s.NextPenID = ^uint64(0)
	before = penActionBytes(t, s)
	if q = s.QuotePenAction(ref, PenBuyAnimal); q.Enabled || q.Reason != PenActionCounterLimit || s.BuyAnimal(i) || !bytes.Equal(before, penActionBytes(t, s)) {
		t.Fatal("counter overflow")
	}
}

func TestPenUpgradeMustUnlockAtLeastOneSlotBeyondCurrentTier(t *testing.T) {
	for _, tc := range []struct {
		level, area, anchors, next int
		allowed                    bool
	}{
		{1, 3, 12, 3, false}, {1, 4, 12, 4, false}, {1, 12, 4, 4, false}, {1, 5, 12, 5, true},
		{1, 12, 12, 8, true}, {2, 6, 12, 6, false}, {2, 8, 12, 8, false}, {2, 12, 8, 8, false},
		{2, 9, 9, 9, true}, {2, 12, 12, 12, true},
	} {
		p := PenStatus{Mode: PenCustom, Level: tc.level, AreaCapacity: tc.area, AnchorCapacity: tc.anchors, Capacity: min(tc.area, tc.anchors, PenLevelCapacity(PenCustom, tc.level))}
		if got := penNextTierCapacity(p); got != tc.next || penUpgradeAddsCapacity(p) != tc.allowed {
			t.Fatalf("level%d area%d anchors%d next%d allowed%v", tc.level, tc.area, tc.anchors, got, penUpgradeAddsCapacity(p))
		}
	}
}

// A caller may restore a decoded save into an existing *State; owner pointer
// identity and even wallet/sequence alone are insufficient to invalidate a
// pre-load ticket. The L1 session token must reject it too.
func TestPenActionSamePointerReloadRejectsOldTicket(t *testing.T) {
	s := New()
	i := penIndex(t, s, Coop)
	ref, ok := s.PenRefAt(i)
	if !ok {
		t.Fatal("pen ref")
	}
	ticket, err := s.BeginPenAction(ref, PenBuyAnimal)
	if err != nil {
		t.Fatal(err)
	}
	raw := penActionBytes(t, s)
	if err = json.Unmarshal(raw, s); err != nil {
		t.Fatal(err)
	}
	if err = s.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	before := penActionBytes(t, s)
	if _, ok = s.ResolvePenRef(ref); ok {
		t.Fatal("pre-load reference survived")
	}
	if _, err = s.CommitPenAction(ticket); !errors.Is(err, ErrPenActionStale) || !bytes.Equal(before, penActionBytes(t, s)) {
		t.Fatalf("pre-load ticket wrote: %v", err)
	}
	if s.Coins != 100 || s.NextPenID != 0 || s.Version != 1 {
		t.Fatal("stale quote wrote migration")
	}
	if !s.BuyAnimal(i) || s.Coins != 64 || s.NextPenID != 1 || s.Version != PenSaveVersion {
		t.Fatal("fresh transaction rejected")
	}
}
