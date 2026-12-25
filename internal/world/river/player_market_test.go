package river

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func marketFixture(minute int) *State {
	s := New()
	s.Minutes = minute
	s.Economy.Bag = map[FarmItem]int{ProduceItem(CropWheat): 30, EggItem: 10, MilkItem: 10, FlourItem: 10}
	return s
}
func marketClone[T any](t *testing.T, x *T) *T {
	t.Helper()
	b, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	y := new(T)
	if err := json.Unmarshal(b, y); err != nil {
		t.Fatal(err)
	}
	return y
}
func stallDeposit(t *testing.T, s *State, m *PlayerStall, slot int, item FarmItem, n, percent int) {
	t.Helper()
	q, err := m.QuoteDeposit(s, slot, item, n, percent)
	if err != nil {
		t.Fatal(err)
	}
	event, err := m.Commit(s, q)
	if err != nil || event.Transaction.EventKind != EventEscrow {
		t.Fatal(event, err)
	}
}
func stallAdvance(t *testing.T, s *State, m *PlayerStall, minute int) {
	t.Helper()
	s.Minutes = minute
	if _, err := m.Advance(minute); err != nil {
		t.Fatal(err)
	}
	if !m.Valid() {
		t.Fatal("invalid stall after advancing", m)
	}
}
func TestPlayerStallEscrowAndStale(t *testing.T) {
	s := marketFixture(360)
	m := NewPlayerStall(s.Minutes, s.Seed)
	w := ProduceItem(CropWheat)
	s.Economy.Shipping[w] = 100
	for _, c := range []struct {
		slot       int
		item       FarmItem
		qty, price int
	}{{-1, w, 1, 110}, {4, w, 1, 110}, {0, w, 0, 110}, {0, w, -1, 110}, {0, w, marketMaxInt, 110}, {0, w, 11, 110}, {0, w, 1, 111}, {0, SeedItem(CropWheat), 1, 110}, {0, StoneItem, 1, 110}, {0, 31, 1, 110}} {
		if q, err := m.QuoteDeposit(s, c.slot, c.item, c.qty, c.price); q != nil || !errors.Is(err, ErrMarketSlot) {
			t.Fatalf("invalid input %+v: %v", c, err)
		}
	}
	a, err := m.QuoteDeposit(s, 0, w, 10, 110)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := m.QuoteDeposit(s, 1, w, 10, 100)
	preview := a.Quote()
	preview.Transaction.Inputs[0].Quantity = 99
	if s.BagQty(w) != 30 || m.Slots[0].Quantity != 0 {
		t.Fatal("preview mutated")
	}
	copyTicket := *a
	if _, err := m.Commit(s, a); err != nil {
		t.Fatal(err)
	}
	for _, q := range []*MarketTicket{&copyTicket, b} {
		if _, err := m.Commit(s, q); !errors.Is(err, ErrMarketStale) {
			t.Fatal("duplicate or parallel quote", err)
		}
	}
	stallDeposit(t, s, m, 1, w, 10, 100)
	stallDeposit(t, s, m, 2, w, 10, 90)
	if s.BagQty(w) != 0 || s.ShipQty(w) != 100 {
		t.Fatal("escrow came from shipping")
	}
	if _, err := m.QuoteDeposit(s, 3, w, 1, 110); !errors.Is(err, ErrEconomyInput) {
		t.Fatal(err)
	}
	if _, err := m.QuoteDeposit(s, 0, EggItem, 1, 110); !errors.Is(err, ErrMarketSlot) {
		t.Fatal(err)
	}
	q, _ := m.QuoteDeposit(s, 3, EggItem, 1, 110)
	q.Cancel()
	if _, err := m.Commit(s, q); !errors.Is(err, ErrEconomyStale) {
		t.Fatal(err)
	}
	q, _ = m.QuoteDeposit(s, 3, EggItem, 1, 110)
	other := marketClone(t, m)
	if _, err := other.Commit(s, q); !errors.Is(err, ErrMarketStale) {
		t.Fatal("reload reused ticket")
	}
	q, _ = m.QuoteDeposit(s, 3, EggItem, 1, 110)
	s.Minutes++
	if _, err := m.Commit(s, q); !errors.Is(err, ErrMarketStale) {
		t.Fatal("expired clock")
	}
	stallAdvance(t, s, m, s.Minutes)
	if _, err := m.QuoteDeposit(s, 3, EggItem, 1, 110); err != nil {
		t.Fatal(err)
	}
	if !m.Valid() {
		t.Fatal("invalid state")
	}
}
func TestPlayerStallDeterminismAndReload(t *testing.T) {
	s := marketFixture(360)
	m := NewPlayerStall(s.Minutes, s.Seed)
	w := ProduceItem(CropWheat)
	stallDeposit(t, s, m, 0, w, 10, 110)
	stallDeposit(t, s, m, 1, w, 10, 100)
	stallDeposit(t, s, m, 2, EggItem, 10, 90)
	stallDeposit(t, s, m, 3, MilkItem, 10, 110)
	for _, minute := range []int{539, 1020} {
		s.Minutes = minute
		if _, err := m.Open(s); !errors.Is(err, ErrMarketUnavailable) {
			t.Fatal(minute, err)
		}
	}
	s.Minutes = 540
	if _, err := m.Open(s); err != nil {
		t.Fatal(err)
	}
	if m.NextSaleIndex != 1 || !m.IsOpen {
		t.Fatal("opening boundary", m)
	}
	uninterrupted := marketClone(t, m)
	for minute := 541; minute <= 1020; minute++ {
		stallAdvance(t, s, m, minute)
		s.Seed++ // weather RNG changes, stall seed does not
		if minute%60 == 0 {
			for i := 0; i < 10; i++ {
				m = marketClone(t, m)
				stallAdvance(t, s, m, minute)
			}
		}
	}
	if _, err := uninterrupted.Advance(1020); err != nil {
		t.Fatal(err)
	}
	if m.IsOpen || m.NextSaleIndex != 8 || len(m.Sales) > 8 || len(m.Sales) == 0 || !reflect.DeepEqual(m.Sales, uninterrupted.Sales) || m.Slots != uninterrupted.Slots || m.UnclaimedCoins != uninterrupted.UnclaimedCoins {
		t.Fatal("chunk/reload changed sale settlement", m, uninterrupted)
	}
	sold, earned := 0, 0
	for _, sale := range m.Sales {
		sold += sale.Quantity
		earned += sale.Total()
	}
	remaining := 0
	for _, x := range m.Slots {
		remaining += x.Quantity
	}
	if sold+remaining != 40 || m.UnclaimedCoins != earned || s.Coins != 100 {
		t.Fatal("stock/coins not conserved")
	}
	historical := append([]StallSale(nil), m.Sales...)
	for i, x := range m.Slots {
		if x.Quantity > 0 {
			if err := m.SetPrice(s, i, 90); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !reflect.DeepEqual(historical, m.Sales) {
		t.Fatal("repricing changed receipt")
	}
	stallAdvance(t, s, m, Day+359)
	if m.SaleDay != 0 || m.TodayRevenue != earned {
		t.Fatal("pre-dawn reset")
	}
	stallAdvance(t, s, m, Day+360)
	if m.SaleDay != 1 || m.TodayRevenue != 0 || len(m.Sales) != 0 || m.UnclaimedCoins != earned {
		t.Fatal("dawn lost escrow")
	}
	stallAdvance(t, s, m, 20*Day+360)
	if m.IsOpen || m.UnclaimedCoins != earned || m.NextSaleIndex != 0 {
		t.Fatal("infinite sales on skip")
	}
	s.Coins = marketMaxInt - 1
	q, err := m.QuoteCollect(s)
	if err != nil || q.Quote().Transaction.CoinDelta != 1 {
		t.Fatal(q, err)
	}
	event, err := m.Commit(s, q)
	if err != nil || event.Transaction.EventKind != EventItemSold || s.Coins != marketMaxInt || m.UnclaimedCoins != earned-1 {
		t.Fatal(event, err)
	}
	if _, err := m.QuoteCollect(s); err == nil && m.UnclaimedCoins > 0 {
		t.Fatal("coin cap")
	}
	s.Coins = 0
	if m.UnclaimedCoins > 0 {
		q, err = m.QuoteCollect(s)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = m.Commit(s, q); err != nil {
			t.Fatal(err)
		}
	}
	if s.Coins != earned-1 || m.UnclaimedCoins != 0 {
		t.Fatal("claim balance")
	}
	if _, err := m.Commit(s, q); !errors.Is(err, ErrMarketStale) {
		t.Fatal("claim replay", err)
	}
}
func TestPlayerStallCloseReopenPartialReturn(t *testing.T) {
	s := marketFixture(360)
	m := NewPlayerStall(s.Minutes, s.Seed)
	w := ProduceItem(CropWheat)
	stallDeposit(t, s, m, 0, w, 10, 110)
	s.Minutes = 10*60 + 30
	if _, err := m.Open(s); err != nil {
		t.Fatal(err)
	}
	if m.NextSaleIndex != 2 || len(m.Sales) != 0 {
		t.Fatal("retroactive sales")
	}
	if _, err := m.QuoteWithdraw(s, 0, 1); !errors.Is(err, ErrMarketUnavailable) {
		t.Fatal(err)
	}
	if err := m.SetPrice(s, 0, 90); !errors.Is(err, ErrMarketUnavailable) {
		t.Fatal(err)
	}
	stallAdvance(t, s, m, 11*60)
	if m.NextSaleIndex != 3 {
		t.Fatal(m.NextSaleIndex)
	}
	sales := len(m.Sales)
	if _, err := m.Close(s); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Open(s); err != nil {
		t.Fatal(err)
	}
	if len(m.Sales) != sales || m.NextSaleIndex != 3 {
		t.Fatal("reopened same tick")
	}
	if _, err := m.Close(s); err != nil {
		t.Fatal(err)
	}
	remaining := m.Slots[0].Quantity
	s.Economy.Bag = map[FarmItem]int{StoneItem: 36 * StackLimit}
	if _, err := m.QuoteWithdraw(s, 0, remaining); !errors.Is(err, ErrEconomyCapacity) {
		t.Fatal(err)
	}
	if m.Slots[0].Quantity != remaining {
		t.Fatal("full bag lost stock")
	}
	s.Economy.Bag = map[FarmItem]int{StoneItem: 35 * StackLimit, w: 98}
	q, err := m.QuoteWithdraw(s, 0, marketMaxInt)
	if err != nil || q.Quote().Transaction.Outputs[0].Quantity != 1 {
		t.Fatal(q, err)
	}
	if _, err := m.Commit(s, q); err != nil || m.Slots[0].Quantity != remaining-1 || s.BagQty(w) != 99 {
		t.Fatal(err)
	}
	s.Economy.Bag = map[FarmItem]int{w: 20}
	if m.Slots[0].Quantity > 0 {
		stallDeposit(t, s, m, 0, w, 1, 100)
	}
	if !m.Valid() {
		t.Fatal("restock should reset lot")
	}
}
func TestPlayerStallRejectCorruptionAndSaturatedReceipts(t *testing.T) {
	s := marketFixture(360)
	m := NewPlayerStall(s.Minutes, s.Seed)
	stallDeposit(t, s, m, 0, ProduceItem(CropWheat), 10, 110)
	m.UnclaimedCoins = marketMaxInt
	s.Minutes = 540
	if _, err := m.Open(s); err != nil {
		t.Fatal(err)
	}
	stallAdvance(t, s, m, 1020)
	if m.Slots[0].Quantity != 10 || len(m.Sales) != 0 || m.UnclaimedCoins != marketMaxInt {
		t.Fatal("saturation lost stock")
	}
	if _, err := m.Advance(1); !errors.Is(err, ErrMarketUnavailable) {
		t.Fatal("clock rollback", err)
	}
	corrupt := marketClone(t, m)
	corrupt.Slots[0].Quantity = 11
	if corrupt.Valid() {
		t.Fatal("invalid slot")
	}
	if _, err := corrupt.QuoteCollect(s); !errors.Is(err, ErrMarketUnavailable) {
		t.Fatal(err)
	}
	corrupt = marketClone(t, m)
	corrupt.NextSaleIndex = 9
	if corrupt.Valid() {
		t.Fatal("invalid index")
	}
}

func TestPlayerStallReceiptsSurviveTimeSkip(seedTest *testing.T) {
	for seed := uint32(1); seed <= 32; seed++ {
		s := marketFixture(360)
		m := NewPlayerStall(s.Minutes, seed)
		w := ProduceItem(CropWheat)
		stallDeposit(seedTest, s, m, 0, w, 10, 110)
		stallDeposit(seedTest, s, m, 1, w, 10, 100)
		s.Minutes = 540
		first, err := m.Open(s)
		if err != nil {
			seedTest.Fatal(err)
		}
		s.Minutes = 9*Day + 360
		rest, err := m.Advance(s.Minutes)
		if err != nil {
			seedTest.Fatal(err)
		}
		all := append(first, rest...)
		sold, coins := 0, 0
		seen := map[string]bool{}
		for _, sale := range all {
			if seen[sale.ID] || sale.Minute < 540 || sale.Minute >= 1020 {
				seedTest.Fatal("invalid receipt", sale)
			}
			seen[sale.ID] = true
			sold += sale.Quantity
			coins += sale.Total()
		}
		if len(all) > 8 || m.UnclaimedCoins != coins || m.Slots[0].Quantity+m.Slots[1].Quantity+sold != 20 || len(m.Sales) != 0 || m.IsOpen {
			seedTest.Fatal(seed, m, all)
		}
		replay, err := m.Advance(s.Minutes)
		if err != nil || len(replay) != 0 {
			seedTest.Fatal("duplicate receipt")
		}
	}
}

func TestPlayerStallPriceSnapshotValidation(t *testing.T) {
	s := marketFixture(360)
	m := NewPlayerStall(s.Minutes, s.Seed)
	w := ProduceItem(CropWheat)
	stallDeposit(t, s, m, 0, w, 10, 110)
	old := marketClone(t, m)
	old.Slots[0].BasePrice = 20
	old.Slots[0].UnitPrice = 22 // valid old quote after future catalog rebalance
	if !old.Valid() {
		t.Fatal("old slot should retain fixed quote")
	}
	old.Slots[0].UnitPrice = 21
	if old.Valid() {
		t.Fatal("mismatched snapshot price")
	}
	old.Slots[0].UnitPrice = 22
	old.Version++
	if old.Valid() {
		t.Fatal("unknown version accepted")
	}
	for _, c := range []struct{ base, percent, want int }{{5, 90, 5}, {5, 100, 5}, {5, 110, 6}, {12, 90, 11}, {12, 100, 12}, {12, 110, 13}} {
		p, ok := stallPrice(c.base, c.percent)
		if !ok || p != c.want {
			t.Fatal(c, p)
		}
	}
}

func TestPlayerStallSnapshotRejectsUnsellableStockAndReceipts(t *testing.T) {
	minute := 540
	item := ProduceItem(CropWheat)
	m := NewPlayerStall(minute, 1)
	// An older legitimate quote is intentionally different from today's price.
	m.Slots[0] = StallSlot{Item: item, Quantity: 9, Sold: 1, BasePrice: 20, Percent: 110, UnitPrice: 22}
	m.NextSaleIndex = 1
	m.Sales = []StallSale{{ID: stallSaleID(minute), Minute: minute, Slot: 0, Item: item, Quantity: 1, BasePrice: 20, Percent: 110, UnitPrice: 22}}
	m.TodayRevenue = 22
	m.UnclaimedCoins = 22
	if !marketClone(t, m).Valid() {
		t.Fatal("sellable historical price must remain valid")
	}
	for _, id := range []FarmItem{SeedItem(CropWheat), RationItem, StoneItem, OreItem, 31, -1, FarmItemCount} {
		t.Run(id.Name()+"/"+fmt.Sprint(id), func(t *testing.T) {
			x := marketClone(t, m)
			x.Slots[0].Item = id
			x = marketClone(t, x)
			if x.Valid() {
				t.Fatal("accepted unsellable stock", id)
			}
			x.Slots[0].Quantity, x.Slots[0].Sold = 0, 0
			if x.Valid() {
				t.Fatal("nonzero quote metadata hid unsellable stock", id)
			}
			s := marketFixture(minute)
			if _, err := x.QuoteCollect(s); !errors.Is(err, ErrMarketUnavailable) {
				t.Fatal("allowed transaction against invalid stock", err)
			}
			x = marketClone(t, m)
			x.Sales[0].Item = id
			x = marketClone(t, x)
			if x.Valid() {
				t.Fatal("accepted unsellable historical receipt", id)
			}
			if _, err := x.QuoteCollect(s); !errors.Is(err, ErrMarketUnavailable) {
				t.Fatal("allowed transaction against invalid receipt", err)
			}
		})
	}
}
