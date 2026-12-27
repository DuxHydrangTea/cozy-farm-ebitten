package river

import (
	"reflect"
	"testing"
)

func TestUnitCommerceLegacyReceiptAndStallMigration(t *testing.T) {
	s := marketFixture(600)
	wheat := ProduceItem(CropWheat)
	m := NewPlayerStall(s.Minutes, 15)
	m.IsOpen = true
	m.OpenMinute = 540
	m.OpenDay = careDay(600)
	m.NextSaleIndex = 2
	m.Slots[0] = StallSlot{Item: wheat, Quantity: 8, Sold: 2, BasePrice: 6, Percent: 110, UnitPrice: 7}
	m.Sales = []StallSale{{ID: stallSaleID(540), Minute: 540, Slot: 0, Item: wheat, Quantity: 2, BasePrice: 6, Percent: 110, UnitPrice: 7}}
	m.TodayRevenue = 14
	m.UnclaimedCoins = 11
	m.TodayCollected = 3
	s.Economy.PlayerStall = m
	s.Economy.LatestReceipt = &ShipmentReceipt{PaidDay: 0, Total: 12, Lines: []ShipmentLine{{Item: wheat, Quantity: 2, UnitPrice: 6}}}
	s.Version = UnitEconomySaveVersion
	s.UnitEconomy = true
	if err := s.MigrateUnitCommerce(); err != nil {
		t.Fatal(err)
	}
	newM := s.Economy.PlayerStall
	if !newM.Valid() || newM.IsOpen || !newM.UnitEconomy || newM.Slots[0].Quantity != 800 || newM.Slots[0].Sold != 200 || newM.Slots[0].UnitPrice != 7 || newM.Sales[0].Quantity != 2 || newM.Sales[0].UnitPrice != 700 || !newM.Sales[0].LegacyLot || newM.TodayRevenue != 1400 || newM.UnclaimedCoins != 1100 || newM.TodayCollected != 300 || newM.NextSaleIndex != 2 {
		t.Fatalf("incorrect migration %+v", newM)
	}
	if receipt := s.Economy.LatestReceipt; receipt.Total != 1200 || receipt.LegacyLot || receipt.Lines[0].Quantity != 200 || receipt.Lines[0].UnitPrice != 6 || !receipt.validFor(s, 0) {
		t.Fatal(receipt)
	}
	if !m.IsOpen || m.Slots[0].Quantity != 8 || m.Sales[0].LegacyLot {
		t.Fatal("mutated old object")
	}
	if err := s.MigrateUnitCommerce(); err == nil {
		t.Fatal("replayed")
	}
	// A same-day reopened stall cannot replay either elapsed attempt.
	events, err := newM.Open(s)
	if err != nil || len(events) != 0 {
		t.Fatal(events, err)
	}
	events, err = newM.Advance(1020)
	if err != nil || !newM.Valid() {
		t.Fatal(events, err)
	}
	for _, x := range events {
		if x.LegacyLot || x.Quantity > 200 || x.UnitPrice != 7 {
			t.Fatal(x)
		}
	}
}
func TestUnitCommerceOverflowAtomic(t *testing.T) {
	s := marketFixture(600)
	s.Version = UnitEconomySaveVersion
	s.UnitEconomy = true
	m := NewPlayerStall(s.Minutes, 1)
	m.UnclaimedCoins = 1 << 30
	s.Economy.PlayerStall = m
	before := marketClone(t, m)
	if err := s.MigrateUnitCommerce(); err == nil || !reflect.DeepEqual(before, m) || s.Economy.PlayerStall != m {
		t.Fatal("overflow failed atomically")
	}
}
func TestUnitCommercePricesAndFairOrder(t *testing.T) {
	s := marketFixture(fairTime(7, 540))
	s.Version = UnitEconomySaveVersion
	s.UnitEconomy = true
	w := ProduceItem(CropWheat)
	if s.TownUnitPrice(TownSell, w) != 6 || s.TownUnitPrice(TownSell, MilkItem) != 40 || s.TownUnitPrice(TownBuy, SeedItem(CropWheat)) != 200 || s.StallMaterialUnitPrice() != 200 || s.StallSlotLimit(w) != 1000 {
		t.Fatal("wrong current prices/capacity")
	}
	if p, ok := s.StallUnitPrice(w, 110); !ok || p != 7 {
		t.Fatal(p, ok)
	}
	if a := s.FairSpecialOrder(); a[0].Quantity != 200 || a[1].Quantity != 10 {
		t.Fatal(a)
	}
	f := NewProduceFair(s.Minutes)
	s.Economy.Bag[w] = 300
	s.Economy.Bag[EggItem] = 30
	q, err := f.QuoteEntry(s, w)
	if err != nil || q.Quantity() != 100 {
		t.Fatal(q, err)
	}
	if _, err = f.Commit(s, q); err != nil {
		t.Fatal(err)
	}
	if s.BagQty(w) != 200 {
		t.Fatal("wrong reserve")
	}
	q, err = f.QuoteSpecialOrder(s)
	if err != nil || q.Quote().Transaction.CoinDelta != 2000 {
		t.Fatal(q, err)
	}
	if _, err = f.Commit(s, q); err != nil {
		t.Fatal(err)
	}
	if s.BagQty(w) != 0 || s.BagQty(EggItem) != 20 {
		t.Fatal("wrong fair order")
	}
	fairAdvance(t, s, f, fairTime(7, 1020))
	if s.BagQty(w) != 100 || !f.Instance(7).Entries[0].Returned {
		t.Fatal("wrong fair return")
	}
}

func TestUnitCommerceCheckedArithmeticAndSaturatedEscrow(t *testing.T) {
	if _, ok := checkedCommerceProduct(marketMaxInt, marketMaxInt, marketMaxInt); ok {
		t.Fatal("overflow accepted")
	}
	if n, ok := checkedCommerceProduct(200, 7, 1400); !ok || n != 1400 {
		t.Fatal(n, ok)
	}
	s := marketFixture(540)
	s.Version = UnitEconomySaveVersion
	s.UnitEconomy = true
	m := NewPlayerStall(s.Minutes, 1)
	m.UnitEconomy = true
	m.UnclaimedCoins = s.CoinBalanceLimit()
	w := ProduceItem(CropWheat)
	m.Slots[0] = StallSlot{Item: w, Quantity: 1000, UnitPrice: 7, BasePrice: 6, Percent: 110}
	for i := 0; i < 8; i++ {
		m.settleTick(540 + i*60)
	}
	if m.Slots[0].Quantity != 1000 || len(m.Sales) != 0 || m.UnclaimedCoins != s.CoinBalanceLimit() {
		t.Fatal("saturated stall lost escrow")
	}
	s.Coins = s.CoinBalanceLimit() - 1
	q, err := m.QuoteCollect(s)
	if err != nil || q.Quantity() != 1 {
		t.Fatal(q, err)
	}
	if _, err = m.Commit(s, q); err != nil || s.Coins != s.CoinBalanceLimit() || m.UnclaimedCoins != s.CoinBalanceLimit()-1 {
		t.Fatal("partial payout lost balance", err)
	}
}
