package river

import (
	"reflect"
	"testing"
)

// Earn exactly four points from actual P2 domain handlers. This fixture does
// not grant the not-yet-integrated Bench reward or write canonical save.
func p2BenchFourPointFixture(t *testing.T) (*State, *ProduceFair) {
	t.Helper()
	s := marketFixture(fairTime(7, MarketStart))
	f := NewProduceFair(s.Minutes)
	fairEnterItem(t, s, f, ProduceItem(CropWheat))
	fairEnterItem(t, s, f, EggItem)
	q, err := f.QuoteSpecialOrder(s)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := f.Commit(s, q)
	if err != nil || ev.Sequence != 3 || ev.Transaction.SourceID != "fair/7/special" {
		t.Fatal(ev, err)
	}
	return s, f
}

func TestP2BenchFourPointEarnedFixture(t *testing.T) {
	s, f := p2BenchFourPointFixture(t)
	x := f.Instance(7)
	if x.Score() != 4 || x.Claimed2 || x.Claimed4 || !x.SubmittedOrder ||
		x.Entries[0].Returned || x.Entries[1].Returned ||
		s.Coins != 120 || s.Economy.TransactionSeq != 3 ||
		s.BagQty(ProduceItem(CropWheat)) != 27 || s.BagQty(EggItem) != 8 ||
		s.BagQty(MilkItem) != 10 || s.BagQty(FlourItem) != 10 ||
		s.Stock[Bench] != 0 || !Bench.Decor() {
		t.Fatal("fixture must earn four points without granting reward", x, s.Stock[Bench])
	}
	// Domain snapshot only, not a claim or real River save integration.
	before := f.Instance(7)
	reload := marketClone(t, f)
	if !reload.Valid() || !reflect.DeepEqual(before, reload.Instance(7)) {
		t.Fatal("earned fixture not round-trippable")
	}
}

func TestP2BenchClaimAtomic(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		s, f := p2BenchFourPointFixture(t)
		s.Economy.Bag = map[FarmItem]int{StoneItem: BagSlots * StackLimit}
		coins, wood, seq := s.Coins, s.Wood, s.Economy.TransactionSeq
		s.Stock[Bench] = marketMaxInt
		if _, err := f.QuoteReward(s, 7, 4); err == nil || f.Instance(7).Claimed4 || s.Economy.TransactionSeq != seq {
			t.Fatal("overflow preview")
		}
		s.Stock[Bench] = 0
		q, err := f.QuoteReward(s, 7, 4)
		if err != nil {
			t.Fatal(err)
		}
		v := q.Quote()
		v.Transaction.BuildStockGrant.Quantity = 99
		if q.Quote().Transaction.BuildStockGrant.Quantity != 1 {
			t.Fatal("aliased quote")
		}
		s.Stock[Bench] = 1 // direct build stock mutation, no B0 sequence
		if _, err = f.Commit(s, q); err == nil || s.Stock[Bench] != 1 || s.Economy.TransactionSeq != seq || f.Instance(7).Claimed4 {
			t.Fatal("stock stale quote committed")
		}
		s.Stock[Bench] = 0
		q, err = f.QuoteReward(s, 7, 4)
		if err != nil {
			t.Fatal(err)
		}
		q.Cancel()
		if _, err = f.Commit(s, q); err == nil || s.Stock[Bench] != 0 || s.Economy.TransactionSeq != seq {
			t.Fatal("cancel mutated")
		}
		order := []int{2, 4}
		if reverse {
			order = []int{4, 2}
		}
		for _, n := range order {
			q, err = f.QuoteReward(s, 7, n)
			if err != nil {
				t.Fatal(err)
			}
			clone := *q
			ev, err := f.Commit(s, q)
			if err != nil {
				t.Fatal(err)
			}
			if n == 4 && (ev.Transaction.BuildStockGrant == nil || *ev.Transaction.BuildStockGrant != (BuildStockAmount{Bench, 1}) || ev.Transaction.SourceID != "fair/7/reward/4") {
				t.Fatal("bad stock event", ev)
			}
			if _, err = f.Commit(s, &clone); err == nil {
				t.Fatal("copied claim replay")
			}
		}
		if s.Stock[Bench] != 1 || s.Coins != coins+10 || s.Wood != wood || s.Economy.TransactionSeq != seq+2 || s.BagQty(StoneItem) != BagSlots*StackLimit || !f.Instance(7).Claimed4 || !f.Instance(7).Claimed2 {
			t.Fatal("claim result")
		}
	}
}

func TestP2BenchStockCapAndInvalidGrant(t *testing.T) {
	s, f := p2BenchFourPointFixture(t)
	s.Stock[Bench] = marketMaxInt - 1
	q, err := f.QuoteReward(s, 7, 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Commit(s, q); err != nil || s.Stock[Bench] != marketMaxInt {
		t.Fatal("could not fill last stock", err)
	}
	s, f = p2BenchFourPointFixture(t)
	s.Economy.TransactionSeq = ^uint64(0)
	if _, err = f.QuoteReward(s, 7, 4); err == nil || s.Stock[Bench] != 0 || f.Instance(7).Claimed4 {
		t.Fatal("exhausted sequence granted")
	}
	s = New()
	for _, grant := range []BuildStockAmount{{Bench, 0}, {Bench, 2}, {Fence, 1}, {Kind(-1), 1}} {
		if _, err = s.PreviewEconomyTransaction(EconomyTransaction{BuildStockGrant: &grant, EventKind: EventFairClaimed, SourceID: "invalid/test"}); err == nil {
			t.Fatal("accepted invalid stock grant", grant)
		}
	}
}
