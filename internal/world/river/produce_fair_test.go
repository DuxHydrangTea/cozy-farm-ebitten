package river

import (
	"errors"
	"testing"
)

func fairTime(day, tod int) int { return (day-1)*Day + tod }
func fairAdvance(t *testing.T, s *State, f *ProduceFair, minute int) []EconomyEvent {
	t.Helper()
	s.Minutes = minute
	ev, err := f.Advance(s)
	if err != nil || !f.Valid() {
		t.Fatal(ev, err)
	}
	return ev
}
func fairEnterItem(t *testing.T, s *State, f *ProduceFair, item FarmItem) {
	t.Helper()
	q, err := f.QuoteEntry(s, item)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := f.Commit(s, q)
	if err != nil || ev.Transaction.EventKind != EventEscrow {
		t.Fatal(ev, err)
	}
}
func TestProduceFairScheduleAndSkippedEvents(t *testing.T) {
	for _, c := range []struct {
		at    int
		phase FairPhase
		next  int
	}{{fairTime(6, 360), FairUpcoming, 7}, {fairTime(7, 359), FairUpcoming, 7}, {fairTime(7, 360), FairUpcoming, 7}, {fairTime(7, 539), FairUpcoming, 7}, {fairTime(7, 540), FairOpen, 7}, {fairTime(7, 1019), FairOpen, 7}, {fairTime(7, 1020), FairClosed, 14}, {fairTime(8, 0), FairClosed, 14}, {fairTime(8, 360), FairClosed, 14}} {
		if got := FairPhaseAt(7, c.at); got != c.phase || FairNextDay(c.at) != c.next {
			t.Fatal(c, got, FairNextDay(c.at))
		}
	}
	for i := 1; i < 60; i++ {
		if IsFairDay(i) != (i%7 == 0) {
			t.Fatal(i)
		}
	}
	s := marketFixture(360)
	f := NewProduceFair(s.Minutes)
	fairAdvance(t, s, f, fairTime(28, 1021))
	if len(f.Instances) != 0 || f.Instance(7).Score() != 0 {
		t.Fatal("auto created missed fair")
	}
	if _, err := f.QuoteEntry(s, EggItem); !errors.Is(err, ErrMarketUnavailable) {
		t.Fatal(err)
	}
}
func TestProduceFairEscrowOrderRewardAndReturn(t *testing.T) {
	s := marketFixture(fairTime(7, 539))
	f := NewProduceFair(s.Minutes)
	w := ProduceItem(CropWheat)
	s.Economy.Bag[ProduceItem(CropApple)] = 2
	if _, err := f.QuoteEntry(s, w); !errors.Is(err, ErrMarketUnavailable) {
		t.Fatal(err)
	}
	fairAdvance(t, s, f, fairTime(7, 540))
	a, err := f.QuoteEntry(s, w)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := f.QuoteEntry(s, EggItem)
	if _, err = f.Commit(s, a); err != nil {
		t.Fatal(err)
	}
	if _, err = f.Commit(s, other); !errors.Is(err, ErrMarketStale) {
		t.Fatal(err)
	}
	if _, err = f.QuoteEntry(s, ProduceItem(CropApple)); !errors.Is(err, ErrMarketSlot) {
		t.Fatal("duplicate category", err)
	}
	if _, err = f.QuoteEntry(s, StoneItem); !errors.Is(err, ErrMarketSlot) {
		t.Fatal(err)
	}
	fairEnterItem(t, s, f, EggItem)
	fairEnterItem(t, s, f, FlourItem)
	if s.BagQty(w) != 29 || s.BagQty(EggItem) != 9 || s.BagQty(FlourItem) != 9 || f.Instance(7).Score() != 3 {
		t.Fatal("entry not reserved")
	}
	x := f.Instance(7)
	x.Entries[0].Returned = true
	if f.Instance(7).Entries[0].Returned {
		t.Fatal("UI alias")
	}
	if _, err = f.QuoteEntry(s, CheeseItem); !errors.Is(err, ErrMarketSlot) {
		t.Fatal(err)
	}
	if _, err = f.QuoteReturn(s, 7, 0); !errors.Is(err, ErrMarketUnavailable) {
		t.Fatal(err)
	}
	q, err := f.QuoteSpecialOrder(s)
	if err != nil {
		t.Fatal(err)
	}
	q.Cancel()
	if _, err = f.Commit(s, q); !errors.Is(err, ErrEconomyStale) {
		t.Fatal(err)
	}
	q, err = f.QuoteSpecialOrder(s)
	if err != nil {
		t.Fatal(err)
	}
	if event, err := f.Commit(s, q); err != nil || event.Transaction.EventKind != EventOrderFulfilled || event.Transaction.SourceID != "fair/7/special" {
		t.Fatal(event, err)
	}
	if f.Instance(7).Score() != 5 || s.Coins != 120 || s.BagQty(w) != 27 || s.BagQty(EggItem) != 8 {
		t.Fatal("order state")
	}
	if _, err = f.QuoteSpecialOrder(s); !errors.Is(err, ErrMarketUnavailable) {
		t.Fatal(err)
	}
	q, err = f.QuoteReward(s, 7, 2)
	if err != nil {
		t.Fatal(err)
	}
	if event, err := f.Commit(s, q); err != nil || event.Transaction.EventKind != EventFairClaimed || s.Coins != 130 {
		t.Fatal(event, err)
	}
	if _, err = f.QuoteReward(s, 7, 4); !errors.Is(err, ErrFairRewardPending) || f.Instance(7).Claimed4 {
		t.Fatal("unverified decor reward minted")
	}
	for i := 0; i < 10; i++ {
		f = marketClone(t, f)
		if len(fairAdvance(t, s, f, s.Minutes)) != 0 {
			t.Fatal("replayed event")
		}
		if _, err = f.QuoteReward(s, 7, 2); !errors.Is(err, ErrMarketUnavailable) {
			t.Fatal("replayed reward")
		}
	}
	evs := fairAdvance(t, s, f, fairTime(7, 1020))
	if len(evs) != 3 || s.BagQty(w) != 28 || s.BagQty(EggItem) != 9 || s.BagQty(FlourItem) != 10 || f.Instance(7).Score() != 5 {
		t.Fatal("return failed", evs)
	}
	for _, entry := range f.Instance(7).Entries {
		if !entry.Returned {
			t.Fatal("return bit")
		}
	}
	if f.Instance(7).Phase(s.Minutes) != FairClosed {
		t.Fatal("pending verified decor milestone kept")
	}
	if _, err = f.QuoteReturn(s, 7, 0); !errors.Is(err, ErrMarketSlot) {
		t.Fatal("return replay", err)
	}
}
func TestProduceFairFullBagAndNewFair(t *testing.T) {
	s := marketFixture(fairTime(7, 540))
	f := NewProduceFair(s.Minutes)
	w := ProduceItem(CropWheat)
	fairEnterItem(t, s, f, w)
	fairEnterItem(t, s, f, EggItem)
	s.Economy.Bag = map[FarmItem]int{StoneItem: 36 * StackLimit}
	ev := fairAdvance(t, s, f, fairTime(7, 1020))
	if len(ev) != 0 || f.Instance(7).Entries[0].Returned || f.Instance(7).Entries[1].Returned {
		t.Fatal("full bag lost reserve")
	}
	f = marketClone(t, f)
	fairAdvance(t, s, f, fairTime(14, 540))
	s.Economy.Bag = map[FarmItem]int{EggItem: 2, w: 2}
	fairEnterItem(t, s, f, EggItem)
	if f.Instance(14).Score() != 1 || f.Instance(7).Score() != 2 {
		t.Fatal("events mixed")
	}
	// Old pending reserves cannot satisfy a new order, and remain recoverable.
	if _, err := f.QuoteSpecialOrder(s); err != nil {
		t.Fatal(err)
	} // actual bag has enough
	s.Economy.Bag[EggItem] = 0
	if _, err := f.QuoteSpecialOrder(s); !errors.Is(err, ErrEconomyInput) {
		t.Fatal("old escrow counted as bag", err)
	}
	s.Economy.Bag = map[FarmItem]int{}
	for slot := 0; slot < 2; slot++ {
		q, err := f.QuoteReturn(s, 7, slot)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Commit(s, q); err != nil {
			t.Fatal(err)
		}
	}
	if f.Instance(7).Phase(s.Minutes) != FairClosed || s.BagQty(w) != 1 || s.BagQty(EggItem) != 1 {
		t.Fatal("old event reserve")
	}
	s.Coins = marketMaxInt
	if _, err := f.QuoteReward(s, 7, 2); !errors.Is(err, ErrEconomyFunds) {
		t.Fatal(err)
	}
	s.Coins = 0
	q, err := f.QuoteReward(s, 7, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Commit(s, q); err != nil {
		t.Fatal(err)
	}
	if f.Instance(7).Phase(s.Minutes) != FairSettled || s.Coins != 10 {
		t.Fatal("late claim")
	}
}
func TestMarketSharedBagAndTickets(t *testing.T) {
	s := marketFixture(fairTime(7, 540))
	w := ProduceItem(CropWheat)
	s.Economy.Bag = map[FarmItem]int{w: 2, EggItem: 1}
	m := NewPlayerStall(s.Minutes, s.Seed)
	f := NewProduceFair(s.Minutes)
	q, err := f.QuoteSpecialOrder(s)
	if err != nil {
		t.Fatal(err)
	}
	stallDeposit(t, s, m, 0, w, 2, 110)
	if _, err = f.Commit(s, q); !errors.Is(err, ErrEconomyStale) {
		t.Fatal("shared bag transaction did not expire", err)
	}
	if _, err = f.QuoteSpecialOrder(s); !errors.Is(err, ErrEconomyInput) {
		t.Fatal(err)
	}
	if _, err = f.QuoteEntry(s, w); !errors.Is(err, ErrEconomyInput) {
		t.Fatal(err)
	}
	fairEnterItem(t, s, f, EggItem)
	if _, err = m.QuoteDeposit(s, 1, EggItem, 1, 110); !errors.Is(err, ErrEconomyInput) {
		t.Fatal(err)
	}
	// Fair state validation rejects forged duplicate category entries.
	corrupt := marketClone(t, f)
	x := corrupt.Instances[7]
	x.Entries = append(x.Entries, FairEntry{Item: MilkItem})
	corrupt.Instances[7] = x
	if corrupt.Valid() {
		t.Fatal("duplicate category save")
	}
}

func TestProduceFairPartialAutoReturnAndStaleBoundary(t *testing.T) {
	s := marketFixture(fairTime(7, 1019))
	f := NewProduceFair(s.Minutes)
	w := ProduceItem(CropWheat)
	fairEnterItem(t, s, f, w)
	fairEnterItem(t, s, f, EggItem)
	canceledByClock, err := f.QuoteSpecialOrder(s)
	if err != nil {
		t.Fatal(err)
	}
	s.Economy.Bag = map[FarmItem]int{StoneItem: 35 * StackLimit, w: 98}
	events := fairAdvance(t, s, f, fairTime(7, 1020))
	if len(events) != 1 || s.BagQty(w) != 99 || !f.Instance(7).Entries[0].Returned || f.Instance(7).Entries[1].Returned {
		t.Fatal("partial refund", events)
	}
	if _, err := f.Commit(s, canceledByClock); !errors.Is(err, ErrMarketStale) {
		t.Fatal("order at closing boundary", err)
	}
	if len(fairAdvance(t, s, f, s.Minutes)) != 0 {
		t.Fatal("duplicate close settlement")
	}
	s.Economy.Bag = map[FarmItem]int{}
	q, err := f.QuoteReturn(s, 7, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Commit(s, q); err != nil || s.BagQty(EggItem) != 1 || f.Instance(7).Score() != 2 {
		t.Fatal(err)
	}
}
