package river

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"testing"
)

func ledgerV12Fixture(t *testing.T) *State {
	t.Helper()
	s := New()
	s.Version = UnitEconomySaveVersion
	s.UnitEconomy = true
	if !s.UnitEconomyActive() {
		t.Fatal("unit economy marker missing")
	}
	s.Economy.Bag = map[FarmItem]int{}
	s.Coins = 10000
	return s
}
func ledgerBytes(t *testing.T, s *State) []byte {
	t.Helper()
	b, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func ledgerTxn(t *testing.T, s *State, tx EconomyTransaction) EconomyQuote {
	t.Helper()
	before := ledgerBytes(t, s)
	ticket, err := s.PreviewEconomyTransaction(tx)
	if err != nil {
		t.Fatal(err)
	}
	q := ticket.Quote()
	if !bytes.Equal(before, ledgerBytes(t, s)) {
		t.Fatal("preview mutates")
	}
	if _, err = s.CommitEconomyTransaction(ticket); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitEconomyTransaction(ticket); !errors.Is(err, ErrEconomyStale) {
		t.Fatal("replay", err)
	}
	return q
}
func TestUnitEconomyLedgerStackParityAndTransaction(t *testing.T) {
	s := ledgerV12Fixture(t)
	raw := ProduceItem(CropWheat)
	yield := s.ItemYield(raw)
	limit := s.ItemStackLimit(raw)
	if yield <= 1 || limit != 99*yield || s.ItemStackLimit(SeedItem(CropWheat)) != 99 || s.ItemStackLimit(RationItem) != 99 {
		t.Fatal("stack rules", yield, limit)
	}
	s.Economy.Bag[StoneItem] = 35 * 99
	s.Economy.Bag[raw] = limit - 1
	if s.UsedBagSlots() != 36 || s.ItemRoom(raw) != 1 || !s.CanCarry(raw, 1) || s.CanCarry(raw, 2) || s.ItemRoom(RationItem) != 0 {
		t.Fatal("stack room")
	}
	q := ledgerTxn(t, s, EconomyTransaction{Outputs: []ItemAmount{{raw, 1}}, EventKind: EventItemObtained, SourceID: "unit-room"})
	if q.SlotsBefore != 36 || q.SlotsAfter != 36 || s.BagQty(raw) != limit {
		t.Fatal(q)
	}
	before := ledgerBytes(t, s)
	for _, tx := range []EconomyTransaction{
		{Outputs: []ItemAmount{{raw, 1}}, EventKind: EventItemObtained, SourceID: "full"},
		{Outputs: []ItemAmount{{RationItem, 1}}, EventKind: EventItemObtained, SourceID: "full"},
		{Outputs: []ItemAmount{{raw, math.MaxInt}, {raw, 1}}, EventKind: EventItemObtained, SourceID: "overflow"},
	} {
		if _, err := s.PreviewEconomyTransaction(tx); err == nil || !bytes.Equal(before, ledgerBytes(t, s)) {
			t.Fatalf("bad transaction %+v err=%v", tx, err)
		}
	}
	// Same-slot replacement with actual units; never multiply transaction quantities.
	q = ledgerTxn(t, s, EconomyTransaction{Inputs: []ItemAmount{{raw, limit}}, Outputs: []ItemAmount{{RationItem, 99}}, CoinDelta: 17, EventKind: EventTransaction, SourceID: "replace-stack"})
	if q.SlotsAfter != 36 || s.BagQty(raw) != 0 || s.BagQty(RationItem) != 99 || s.Coins != 10017 {
		t.Fatal(q)
	}
	s.Economy.Bag = map[FarmItem]int{}
	// More than 3564 raw units can occupy 36 stacks, in the same physical bag.
	q = ledgerTxn(t, s, EconomyTransaction{Outputs: []ItemAmount{{raw, limit * 36 / 2}, {raw, limit * 36 / 2}}, EventKind: EventItemObtained, SourceID: "bulk-raw"})
	if q.SlotsAfter != 36 || s.BagQty(raw) != limit*36 || s.ItemRoom(raw) != 0 {
		t.Fatal(q)
	}
	if err := s.ValidateEconomy(); err != nil {
		t.Fatal("valid scaled bag rejected", err)
	}
	s.Economy.Bag[raw]++
	if err := s.ValidateEconomy(); err == nil {
		t.Fatal("oversized bag accepted")
	}
}

func TestUnitEconomyLedgerShippingWithdrawalAndWalletOverflow(t *testing.T) {
	s := ledgerV12Fixture(t)
	item := EggItem
	price := s.ItemPrice(item)
	limit := s.ItemStackLimit(item)
	s.Economy.Bag[StoneItem] = 35 * 99
	s.Economy.Bag[item] = limit
	if s.MaxShip(item) != limit || !s.Ship(item, limit) || s.ShipmentValue() != limit*price || s.UsedBagSlots() != 35 {
		t.Fatal("shipping units or price")
	}
	// Full bag: one matching unit slot left, no implicit new stack.
	s.Economy.Bag[item] = limit - 1
	if s.MaxWithdrawShip(item) != 1 {
		t.Fatal(s.MaxWithdrawShip(item))
	}
	before := ledgerBytes(t, s)
	if s.WithdrawShip(item, 2) || !bytes.Equal(before, ledgerBytes(t, s)) {
		t.Fatal("partial withdrawal")
	}
	if !s.WithdrawShip(item, 1) || s.ShipQty(item) != limit-1 || s.BagQty(item) != limit || s.MaxWithdrawShip(item) != 0 {
		t.Fatal("withdraw actual units")
	}
	// At dawn, overflow retains entire queued shipment, including no receipt.
	payout := s.ShipmentValue()
	s.Coins = s.CoinBalanceLimit() - 1
	s.Minutes += Day
	s.settleFarm()
	if s.Coins != s.CoinBalanceLimit()-1 || s.ShipQty(item) != limit-1 || s.Economy.LastPayment != 0 || s.Economy.LatestReceipt != nil {
		t.Fatal("overflow lost escrow")
	}
	s.Coins -= payout
	s.Minutes += Day
	s.settleFarm()
	if s.Coins != s.CoinBalanceLimit()-1 || s.ShipQty(item) != 0 || s.Economy.LastPayment != payout || s.Economy.LatestReceipt == nil {
		t.Fatal("deferred payout")
	}
	r := s.Economy.LatestReceipt
	if len(r.Lines) != 1 || r.Lines[0].UnitPrice != price || r.Lines[0].Quantity != limit-1 || r.Total != payout {
		t.Fatal(r)
	}
	// V12 wallet limit checked before any state mutation.
	before = ledgerBytes(t, s)
	if _, err := s.PreviewEconomyTransaction(EconomyTransaction{CoinDelta: 2, EventKind: EventTransaction, SourceID: "wallet"}); !errors.Is(err, ErrEconomyFunds) || !bytes.Equal(before, ledgerBytes(t, s)) {
		t.Fatal("wallet overflow", err)
	}
	ledgerTxn(t, s, EconomyTransaction{CoinDelta: 1, EventKind: EventTransaction, SourceID: "wallet"})
	if s.Coins != math.MaxInt32 {
		t.Fatal(s.Coins)
	}
	if _, err := s.PreviewEconomyTransaction(EconomyTransaction{CoinDelta: math.MinInt, EventKind: EventTransaction, SourceID: "wallet"}); !errors.Is(err, ErrEconomyFunds) {
		t.Fatal("wallet underflow", err)
	}
}

func TestUnitEconomyLedgerAuthoredPurchasesAndLegacyParity(t *testing.T) {
	s := ledgerV12Fixture(t)
	c := CropWheat
	coin := s.Coins
	if !s.BuySeeds(c, 2) || !s.BuyFeed(4) || s.BagQty(SeedItem(c)) != 2 || s.BagQty(RationItem) != 4 || s.Coins != coin-2*s.SeedUnitPrice(c)-4*s.CoinScale(FeedUnitPrice) {
		t.Fatal("authored purchase exactly once")
	}
	if s.ItemLedgerLimit(EggItem) != ledgerLimit*s.ItemYield(EggItem) || s.ItemLedgerLimit(RationItem) != ledgerLimit {
		t.Fatal("ledger limits")
	}
	legacy := New()
	legacy.Economy.Bag = map[FarmItem]int{EggItem: 98, StoneItem: 35 * 99}
	if legacy.UsedBagSlots() != usedSlots(legacy.Economy.Bag) || legacy.ItemRoom(EggItem) != farmStackRoom(98, 0) || legacy.ItemStackLimit(EggItem) != 99 || legacy.ItemPrice(EggItem) != EggItem.Price() {
		t.Fatal("legacy parity")
	}
}
