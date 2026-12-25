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
	if q, err = f.QuoteReward(s, 7, 4); err != nil || f.Instance(7).Claimed4 || q.Quote().Transaction.BuildStockGrant == nil {
		t.Fatal("bench preview invalid", err)
	}
	q.Cancel()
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

// This is an isolated aggregate JSON round-trip, not the River save adapter.
// Exercise the future ordering contract across close/dawn before integration.
func TestMarketSharedReloadAcrossCloseDawnAndNextFair(t *testing.T) {
	type snapshot struct {
		Farm  *State
		Stall *PlayerStall
		Fair  *ProduceFair
	}
	s := marketFixture(fairTime(7, 539))
	w := ProduceItem(CropWheat)
	m := NewPlayerStall(s.Minutes, s.Seed)
	f := NewProduceFair(s.Minutes)
	stallDeposit(t, s, m, 0, w, 10, 110)
	stallDeposit(t, s, m, 1, EggItem, 8, 90)
	stallDeposit(t, s, m, 2, MilkItem, 10, 100)
	x := &snapshot{s, m, f}
	reload := func() {
		t.Helper()
		x = marketClone(t, x)
		if !x.Stall.Valid() || !x.Fair.Valid() {
			t.Fatal("invalid reload")
		}
		s, m, f = x.Farm, x.Stall, x.Fair
	}
	// An isolated future P4 consumer must derive sold counts from receipts,
	// then persist its cursor alongside the domain. Coin collection is payment.
	seen := map[string]bool{}
	sold, earned := 0, 0
	count := func(rs []StallSale) {
		t.Helper()
		for _, r := range rs {
			if seen[r.ID] {
				t.Fatal("replayed sale receipt", r)
			}
			seen[r.ID] = true
			sold += r.Quantity
			earned += r.Total()
		}
	}
	advance := func(minute int) ([]StallSale, []EconomyEvent) {
		t.Helper()
		s.Minutes = minute
		rs, err := m.Advance(minute)
		if err != nil {
			t.Fatal(err)
		}
		ev, err := f.Advance(s)
		if err != nil {
			t.Fatal(err)
		}
		count(rs)
		return rs, ev
	}
	advance(fairTime(7, 540))
	rs, err := m.Open(s)
	if err != nil {
		t.Fatal(err)
	}
	count(rs)
	fairEnterItem(t, s, f, w)
	fairEnterItem(t, s, f, EggItem)
	fairEnterItem(t, s, f, FlourItem)
	q, err := f.QuoteSpecialOrder(s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Commit(s, q); err != nil {
		t.Fatal(err)
	}
	if f.Instance(7).Score() != 5 {
		t.Fatal("wrong points")
	}
	advance(fairTime(7, 1019))
	if sold <= 0 || len(seen) > 8 {
		t.Fatal("fixture needs real receipts", sold, seen)
	}
	s.Economy.Bag = map[FarmItem]int{StoneItem: 36 * StackLimit} // fill bag while goods are reserved
	reload()
	before := m.Slots
	seq := s.Economy.TransactionSeq
	advance(fairTime(7, 1020))
	if m.IsOpen || m.Slots != before || m.UnclaimedCoins != earned || f.Instance(7).Phase(s.Minutes) != FairClosed || s.Economy.TransactionSeq != seq {
		t.Fatal("close with full bag changed escrow/ledger")
	}
	for _, entry := range f.Instance(7).Entries {
		if entry.Returned {
			t.Fatal("lost reservation at full bag")
		}
	}
	for _, minute := range []int{fairTime(7, 1020), fairTime(8, 359), fairTime(8, 360), fairTime(8, 360), fairTime(14, 540)} {
		reload()
		rs, ev := advance(minute)
		if len(rs) != 0 || len(ev) != 0 || m.IsOpen || m.Slots != before || m.UnclaimedCoins != earned || f.Instance(7).Score() != 5 || s.Economy.TransactionSeq != seq {
			t.Fatal("replay/escrow across close or dawn", minute, rs, ev)
		}
	}
	if m.SaleDay != 13 || m.TodayRevenue != 0 || len(m.Sales) != 0 || f.Instance(14).Score() != 0 {
		t.Fatal("old receipt/points leaked into new day")
	}
	// Both coin and item escrow survive multiple reloads and a later fair.
	q, err = m.QuoteCollect(s)
	if err != nil {
		t.Fatal(err)
	}
	coinBefore := s.Coins
	event, err := m.Commit(s, q)
	if err != nil || event.Transaction.CoinDelta != earned || len(event.Transaction.Inputs) != 0 || len(event.Transaction.Outputs) != 0 || s.Coins != coinBefore+earned || m.UnclaimedCoins != 0 {
		t.Fatal("payment must not emit sold item counts", event, err)
	}
	if _, err = m.Commit(s, q); !errors.Is(err, ErrMarketStale) {
		t.Fatal("duplicate payment", err)
	}
	reload()
	if _, err = m.QuoteCollect(s); !errors.Is(err, ErrMarketUnavailable) {
		t.Fatal("payment replay after reload", err)
	}
	s.Economy.Bag = map[FarmItem]int{}
	for slot := 0; slot < 3; slot++ {
		q, err = f.QuoteReturn(s, 7, slot)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Commit(s, q); err != nil {
			t.Fatal(err)
		}
	}
	if s.BagQty(w) != 1 || s.BagQty(EggItem) != 1 || s.BagQty(FlourItem) != 1 {
		t.Fatal("delayed return lost goods")
	}
	q, err = f.QuoteReward(s, 7, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Commit(s, q); err != nil {
		t.Fatal(err)
	}
	fairEnterItem(t, s, f, EggItem)
	reload()
	if f.Instance(14).Score() != 1 || f.Instance(7).Score() != 5 || !f.Instance(7).Claimed2 || f.Instance(7).Claimed4 {
		t.Fatal("later instance overwrote old reward state")
	}
	q, err = f.QuoteReward(s, 7, 4)
	if err != nil {
		t.Fatal("pending decor must survive", err)
	}
	if event, e := f.Commit(s, q); e != nil || event.Transaction.BuildStockGrant == nil || !f.Instance(7).Claimed4 || s.Stock[Bench] != 1 {
		t.Fatal("late claim", event, e)
	}
	if _, err = f.QuoteReward(s, 7, 2); !errors.Is(err, ErrMarketUnavailable) {
		t.Fatal("duplicate late reward", err)
	}
	for i := range m.Slots {
		if m.Slots[i].Quantity > 0 {
			q, err = m.QuoteWithdraw(s, i, m.Slots[i].Quantity)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = m.Commit(s, q); err != nil {
				t.Fatal(err)
			}
		}
	}
	if sold+s.BagQty(w)-1+s.BagQty(EggItem)+s.BagQty(MilkItem) != 28 {
		t.Fatal("stall sold + withdrawn conservation", sold, s.Economy.Bag)
	}
}
