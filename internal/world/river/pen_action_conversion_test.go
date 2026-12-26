package river

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"testing"
)

// Exercise L2's real L1 conversion, not a mocked spatial quote. This creates
// fresh farms, and never touches a player's save/profile/assets.
func TestPenActionConversionAtomicRealLayout(t *testing.T) {
	for _, kind := range []Kind{Coop, Barn} {
		for _, identified := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/identified=%t", Catalog[kind].Name, identified), func(t *testing.T) {
				s, i := conversionFixture(t, kind)
				s.Coins, s.Wood = 1000, 101
				if identified {
					// Make one purchase through the compatibility entry point;
					// then convert the very same, already-identified full pen.
					s.Objects[i].Herd = s.Objects[i].Herd[:3]
					if !s.BuyAnimal(i) {
						t.Fatal("legacy purchase failed")
					}
				}
				old := s.Objects[i]
				oldHerd := slices.Clone(old.Herd)
				oldID := s.NextPenID
				seq := s.Economy.TransactionSeq
				ref, ok := s.PenRefAt(i)
				if !ok {
					t.Fatal("pen ref")
				}
				s.Stock[Fence], s.Stock[Gate] = 0, 0
				before := penActionBytes(t, s)
				q := s.QuotePenAction(ref, PenConvertCustom)
				if q.Enabled || q.Reason != PenActionStock || q.LayoutReason != PenInsufficientMaterials || q.RequiredFence <= 0 || q.RequiredGate != 1 || q.NewCapacity != 4 || q.Cost != (PenActionCost{}) {
					t.Fatalf("wrong stock quote: %+v", q)
				}
				if ticket, err := s.BeginPenAction(ref, PenConvertCustom); ticket != nil || !errors.Is(err, ErrPenActionUnavailable) || !bytes.Equal(before, penActionBytes(t, s)) {
					t.Fatal("failed preview mutated save")
				}
				s.Stock[Fence], s.Stock[Gate] = q.RequiredFence, q.RequiredGate
				ticket, err := s.BeginPenAction(ref, PenConvertCustom)
				if err != nil {
					t.Fatal(err)
				}
				s.Stock[Fence]--
				before = penActionBytes(t, s)
				if _, err = s.CommitPenAction(ticket); !errors.Is(err, ErrPenActionStale) || !bytes.Equal(before, penActionBytes(t, s)) {
					t.Fatalf("stale materials commit %v", err)
				}
				s.Stock[Fence]++
				q = s.QuotePenAction(ref, PenConvertCustom)
				if !q.Enabled || q.RequiredFence <= 0 || q.RequiredGate != 1 {
					t.Fatalf("ready quote %+v", q)
				}
				coins, wood, stone := s.Coins, s.Wood, s.BagQty(StoneItem)
				ticket, err = s.BeginPenAction(ref, PenConvertCustom)
				if err != nil {
					t.Fatal(err)
				}
				duplicate := *ticket
				quote, err := s.CommitPenAction(ticket)
				if err != nil || quote != q {
					t.Fatalf("conversion failed %+v %v", quote, err)
				}
				j := s.Index(old.Foot.Add(-4, 0))
				if j < 0 {
					t.Fatal("no compact pen")
				}
				wantID := oldID
				if !identified {
					wantID++
				}
				got := s.Objects[j]
				if got.Pen == nil || got.Pen.ID != wantID || got.Pen.Mode != PenCustom || got.Pen.Level != 1 ||
					s.NextPenID != wantID || s.Version != PenSaveVersion || s.Economy.TransactionSeq != seq+1 ||
					!slices.Equal(got.Herd, oldHerd) || got.Feed != old.Feed || got.LegacyGoods != old.LegacyGoods ||
					s.Coins != coins || s.Wood != wood || s.BagQty(StoneItem) != stone || s.Stock[Fence] != 0 || s.Stock[Gate] != 0 {
					t.Fatalf("conversion diff beyond consent: id=%d want=%d version=%d stock=%d/%d", s.NextPenID, wantID, s.Version, s.Stock[Fence], s.Stock[Gate])
				}
				before = penActionBytes(t, s)
				if _, err = s.CommitPenAction(&duplicate); !errors.Is(err, ErrPenActionStale) || !bytes.Equal(before, penActionBytes(t, s)) {
					t.Fatal("duplicate conversion")
				}
				if _, ok = s.ResolvePenRef(ref); ok {
					t.Fatal("old ref survived")
				}
				p, ok := s.PenStatusAt(j)
				if !ok || p.Capacity != 4 || p.HerdCount != 4 || s.BuyAnimal(j) || !bytes.Equal(before, penActionBytes(t, s)) {
					t.Fatalf("full conversion cap %+v", p)
				}
				if err = s.Validate(); err != nil {
					t.Fatal("converted state invalid", err)
				}
				t.Logf("verified exact fence=%d gate=%d id=%d seq=%d", q.RequiredFence, q.RequiredGate, wantID, s.Economy.TransactionSeq)
			})
		}
	}
}
