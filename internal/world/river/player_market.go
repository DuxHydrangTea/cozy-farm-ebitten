package river

import (
	"errors"
	"fmt"
)

// P2 deterministic domain. State integration calls Advance at game clock edges;
// TownMarketTicket enforces reach and commits before dispatch/save. No art hooks.
const (
	MarketStart         = 9 * 60
	MarketEnd           = 17 * 60
	StallSlotCount      = 4
	StallSlotLimit      = 10
	StallDefaultPercent = 110
	stallAttempts       = 8
)

var (
	ErrMarketUnavailable = errors.New("market action unavailable at this time")
	ErrMarketSlot        = errors.New("invalid market slot, item or quantity")
	ErrMarketStale       = errors.New("market preview expired")
)

const marketMaxInt = int(^uint(0) >> 1)
const marketDomainVersion = 1

func bumpMarketRevision(rev *uint64) {
	if *rev < ^uint64(0)-1 {
		*rev++
	}
}

const maxStallBasePrice = 1000000

// MarketTicket is one-shot and cannot be forged or transferred across feature
// states. EconomyQuote is a detached copy suitable for preview UI.
type MarketTicket struct {
	owner                      any
	revision                   uint64
	minute                     int
	economy                    *EconomyTicket
	action                     marketAction
	slot, quantity, price, day int
	item                       FarmItem
	basePrice, percent         int
}
type marketAction uint8

const (
	marketDeposit marketAction = iota + 1
	marketWithdraw
	marketCollect
	fairEnter
	fairReturn
	fairDeliver
	fairClaim
)

func (t *MarketTicket) Quote() EconomyQuote {
	if t == nil {
		return EconomyQuote{}
	}
	return t.economy.Quote()
}

// UnitPrice and Quantity describe the sealed stall lot in the quote.
// Fair order/reward UI uses the canonical item/coin lines in Quote instead.
func (t *MarketTicket) UnitPrice() int {
	if t == nil {
		return 0
	}
	return t.price
}
func (t *MarketTicket) Quantity() int {
	if t == nil {
		return 0
	}
	return t.quantity
}
func (t *MarketTicket) Cancel() {
	if t != nil {
		t.economy.Cancel()
	}
}
func marketTicket(s *State, owner any, rev uint64, tx EconomyTransaction, action marketAction, slot, qty, price, day int, item FarmItem) (*MarketTicket, error) {
	if s == nil || rev >= ^uint64(0)-1 {
		return nil, ErrMarketUnavailable
	}
	et, err := s.PreviewEconomyTransaction(tx)
	if err != nil {
		return nil, err
	}
	return &MarketTicket{owner: owner, revision: rev, minute: s.Minutes, economy: et, action: action, slot: slot, quantity: qty, price: price, day: day, item: item}, nil
}
func marketCommit(s *State, owner any, revision uint64, t *MarketTicket) (EconomyEvent, error) {
	if s == nil || t == nil || t.owner != owner || t.revision != revision || t.minute != s.Minutes || revision >= ^uint64(0)-1 {
		return EconomyEvent{}, ErrMarketStale
	}
	return s.CommitEconomyTransaction(t.economy)
}

// StallSlot stock is escrow, not a second bag. Sold tracks the currently
// displayed lot; daily sale records retain the previous lot's actual price.
type StallSlot struct {
	Item                      FarmItem
	Quantity, UnitPrice, Sold int
	BasePrice, Percent        int // immutable quote snapshot until closed-lot repricing
}
type StallSale struct {
	ID                  string
	Minute, Slot        int
	Item                FarmItem
	Quantity, UnitPrice int
	BasePrice, Percent  int
	LegacyLot           bool `json:"legacyLot,omitempty"`
}

// checkedCommerceProduct validates before multiplication, even if both
// inputs came from untrusted saved integer fields.
func checkedCommerceProduct(qty, price, limit int) (int, bool) {
	if qty < 0 || price < 0 || limit < 0 || (qty != 0 && int64(price) > int64(limit)/int64(qty)) {
		return 0, false
	}
	return int(int64(qty) * int64(price)), true
}
func (x StallSale) Total() int {
	total, _ := checkedCommerceProduct(x.Quantity, x.UnitPrice, marketMaxInt)
	return total
}

type PlayerStall struct {
	Version                                      int
	UnitEconomy                                  bool   `json:"unitEconomy,omitempty"`
	Seed                                         uint32 // fixed at initialization, not River weather RNG
	Slots                                        [StallSlotCount]StallSlot
	IsOpen                                       bool
	OpenDay, OpenMinute                          int // zero-based dawn day, absolute opening minute
	LastSimulatedMinute                          int
	MigrationSalesThrough                        int `json:"migrationSalesThrough,omitempty"` // V10 immutable history high-water until care-day changes
	SaleDay                                      int
	NextSaleIndex                                int
	Sales                                        []StallSale // at most 8 records for SaleDay
	TodayRevenue, TodayCollected, UnclaimedCoins int
	Revision                                     uint64
}

func NewPlayerStall(minute int, seed uint32) *PlayerStall {
	return &PlayerStall{Version: marketDomainVersion, Seed: seed, OpenDay: -1, SaleDay: careDay(minute), LastSimulatedMinute: minute}
}
func stallPrice(base, percent int) (int, bool) {
	if base <= 0 || base > maxStallBasePrice || (percent != 90 && percent != 100 && percent != 110) {
		return 0, false
	}
	return max(1, int((int64(base)*int64(percent)+50)/100)), true
}
func StallUnitPrice(item FarmItem, percent int) (int, bool) {
	info, ok := FarmItemInfo(item)
	if item == HoneyItem || !ok || !info.Sellable {
		return 0, false
	}
	return stallPrice(info.BasePrice, percent)
}
func (s *State) StallUnitPrice(item FarmItem, percent int) (int, bool) {
	if _, ok := StallUnitPrice(item, percent); !ok {
		return 0, false
	}
	return stallPrice(s.ItemPrice(item), percent)
}
func (s *State) StallSlotLimit(item FarmItem) int { return StallSlotLimit * s.ItemYield(item) }
func (m *PlayerStall) balanceLimit() int {
	if !m.UnitEconomy {
		return marketMaxInt
	}
	s := State{Version: UnitEconomySaveVersion, UnitEconomy: true}
	return s.CoinBalanceLimit()
}
func (m *PlayerStall) lotFactor(item FarmItem) int {
	if !m.UnitEconomy {
		return 1
	}
	s := State{Version: UnitEconomySaveVersion, UnitEconomy: true}
	return s.ItemYield(item)
}
func (m *PlayerStall) salePriceValid(x StallSale) bool {
	if x.LegacyLot {
		return m.UnitEconomy && x.BasePrice%100 == 0 && x.UnitPrice%100 == 0 && stallPriceValid(x.Item, x.BasePrice/100, x.Percent, x.UnitPrice/100)
	}
	return stallPriceValid(x.Item, x.BasePrice, x.Percent, x.UnitPrice)
}
func stallPriceValid(item FarmItem, base, percent, price int) bool {
	// The historical base/percent determines price; the canonical catalog
	// determines eligibility. Never treat a valid non-sellable ID as stock.
	info, known := FarmItemInfo(item)
	p, ok := stallPrice(base, percent)
	return item != HoneyItem && known && info.Sellable && ok && p == price
}
func (m *PlayerStall) Valid() bool {
	if m == nil || m.Version != marketDomainVersion || m.LastSimulatedMinute < 0 || m.SaleDay != careDay(m.LastSimulatedMinute) || m.NextSaleIndex < 0 || m.NextSaleIndex > stallAttempts || m.TodayRevenue < 0 || m.TodayCollected < 0 || m.UnclaimedCoins < 0 || m.Revision == ^uint64(0) || len(m.Sales) > m.NextSaleIndex {
		return false
	}
	limit := m.balanceLimit()
	if m.TodayRevenue > limit || m.TodayCollected > limit || m.UnclaimedCoins > limit {
		return false
	}
	if m.MigrationSalesThrough != 0 && (m.MigrationSalesThrough < m.LastSimulatedMinute || careDay(m.MigrationSalesThrough) != m.SaleDay) {
		return false
	}
	if m.IsOpen && (m.OpenDay != m.SaleDay || m.OpenMinute < 0 || careDay(m.OpenMinute) != m.OpenDay || m.OpenMinute%Day < MarketStart || m.OpenMinute%Day >= MarketEnd || m.OpenMinute > m.LastSimulatedMinute || m.LastSimulatedMinute%Day >= MarketEnd) {
		return false
	}
	for _, slot := range m.Slots {
		if !slot.Item.valid() {
			return false
		}
		if slot.Quantity < 0 || slot.Quantity > StallSlotLimit*m.lotFactor(slot.Item) || slot.Sold < 0 || slot.Sold > StallSlotLimit*m.lotFactor(slot.Item) || slot.Quantity+slot.Sold > StallSlotLimit*m.lotFactor(slot.Item) {
			return false
		}
		// Only a fully zero slot is absent; a withdrawn lot may retain its
		// quote metadata, but that metadata still must describe sellable stock.
		if slot != (StallSlot{}) && !stallPriceValid(slot.Item, slot.BasePrice, slot.Percent, slot.UnitPrice) {
			return false
		}
	}
	total := 0
	prev := -1
	for _, x := range m.Sales {
		if x.Slot < 0 || x.Slot >= StallSlotCount || !x.Item.valid() || x.Quantity < 1 || x.Quantity > m.saleLimit(x) || !m.salePriceValid(x) || careDay(x.Minute) != m.SaleDay || x.Minute%Day < MarketStart || x.Minute%Day >= MarketEnd || x.Minute%60 != 0 || x.Minute <= prev || x.Minute > max(m.LastSimulatedMinute, m.MigrationSalesThrough) || x.ID != stallSaleID(x.Minute) {
			return false
		}
		prev = x.Minute
		amount, ok := checkedCommerceProduct(x.Quantity, x.UnitPrice, limit-total)
		if !ok {
			return false
		}
		total += amount
	}
	return total == m.TodayRevenue
}
func (m *PlayerStall) saleLimit(x StallSale) int {
	if x.LegacyLot {
		return 2
	}
	return 2 * m.lotFactor(x.Item)
}
func stallSaleID(minute int) string { return fmt.Sprintf("stall/sale/%d", minute) }

// Stable unsigned arithmetic; independent from visual NPCs and process RNG.
func stallRoll(seed uint32, minute int, salt uint64) uint64 {
	x := uint64(seed) ^ uint64(minute)*0x9e3779b97f4a7c15 ^ salt*0xbf58476d1ce4e5b9
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}
func (m *PlayerStall) settleTick(tick int) {
	slots := make([]int, 0, StallSlotCount)
	for i, x := range m.Slots {
		if x.Quantity > 0 && x.Item.Price() > 0 {
			slots = append(slots, i)
		}
	}
	if len(slots) == 0 {
		return
	}
	i := slots[stallRoll(m.Seed, tick, 1)%uint64(len(slots))]
	x := &m.Slots[i]
	// Ties from integer rounding use the normal-price chance.
	chance := 65
	base := x.BasePrice
	if x.UnitPrice < base {
		chance = 75
	} else if x.UnitPrice > base {
		chance = 55
	}
	info, _ := FarmItemInfo(x.Item)
	switch info.Category {
	case CategoryAnimal:
		chance += 5
	case CategoryProcessed:
		chance -= 5
	}
	if stallRoll(m.Seed, tick, uint64(2+i))%100 >= uint64(chance) {
		return
	}
	n := min(x.Quantity, (1+int(stallRoll(m.Seed, tick, 6)%2))*m.lotFactor(x.Item))
	limit := m.balanceLimit()
	amount, ok := checkedCommerceProduct(n, x.UnitPrice, min(limit-m.UnclaimedCoins, limit-m.TodayRevenue))
	if !ok {
		return
	} // wallet/ledger saturation never removes stock
	x.Quantity -= n
	x.Sold += n
	m.UnclaimedCoins += amount
	m.TodayRevenue += amount
	m.Sales = append(m.Sales, StallSale{ID: stallSaleID(tick), Minute: tick, Slot: i, Item: x.Item, Quantity: n, UnitPrice: x.UnitPrice, BasePrice: x.BasePrice, Percent: x.Percent})
}

// Advance processes only the one deliberately opened window, bounded to eight
// attempts even on very large time jumps. Missed days never auto-open.
func (m *PlayerStall) Advance(minute int) ([]StallSale, error) {
	if !m.Valid() || minute < m.LastSimulatedMinute {
		return nil, ErrMarketUnavailable
	}
	if minute == m.LastSimulatedMinute {
		return nil, nil
	}
	firstNew := len(m.Sales)
	if m.IsOpen {
		start := m.OpenMinute - m.OpenMinute%Day + MarketStart
		for j := m.NextSaleIndex; j < stallAttempts; j++ {
			if j*60 > minute-start {
				break
			}
			tick := start + j*60
			if tick >= m.OpenMinute && tick > m.LastSimulatedMinute {
				m.settleTick(tick)
			}
			m.NextSaleIndex = j + 1
		}
		if minute-start >= stallAttempts*60 {
			m.IsOpen = false
		}
	}
	// Return detached receipts before resetting today's display. A skip across
	// dawn still exposes each committed sale exactly once to Update/visuals.
	receipts := append([]StallSale(nil), m.Sales[firstNew:]...)
	if day := careDay(minute); day != m.SaleDay {
		m.IsOpen = false
		m.SaleDay = day
		m.NextSaleIndex = 0
		m.Sales = nil
		m.MigrationSalesThrough = 0
		m.TodayRevenue = 0
		m.TodayCollected = 0
	}
	m.LastSimulatedMinute = minute
	if m.MigrationSalesThrough <= minute {
		m.MigrationSalesThrough = 0
	}
	bumpMarketRevision(&m.Revision)
	return receipts, nil
}
func (m *PlayerStall) Open(s *State) ([]StallSale, error) {
	if s == nil || !m.Valid() || m.UnitEconomy != s.UnitEconomyActive() || m.Revision >= ^uint64(0)-1 || s.Minutes%Day < MarketStart || s.Minutes%Day >= MarketEnd {
		return nil, ErrMarketUnavailable
	}
	receipts, err := m.Advance(s.Minutes)
	if err != nil {
		return nil, err
	}
	if m.IsOpen {
		return receipts, ErrMarketUnavailable
	}
	m.IsOpen = true
	m.OpenDay = careDay(s.Minutes)
	m.OpenMinute = s.Minutes
	// Opening at an hourly boundary may receive today's attempt immediately;
	// reopening cannot replay it. Earlier hours while closed are skipped.
	start := s.Minutes - s.Minutes%Day + MarketStart
	firstNew := len(m.Sales)
	for m.NextSaleIndex < stallAttempts && m.NextSaleIndex*60 <= s.Minutes-start {
		tick := start + m.NextSaleIndex*60
		m.NextSaleIndex++
		if tick == s.Minutes {
			m.settleTick(tick)
		}
	}
	receipts = append(receipts, m.Sales[firstNew:]...)
	bumpMarketRevision(&m.Revision)
	return receipts, nil
}
func (m *PlayerStall) Close(s *State) ([]StallSale, error) {
	if s == nil || !m.Valid() || m.UnitEconomy != s.UnitEconomyActive() || m.Revision >= ^uint64(0)-1 {
		return nil, ErrMarketUnavailable
	}
	receipts, err := m.Advance(s.Minutes)
	if err != nil {
		return nil, err
	}
	if !m.IsOpen {
		return receipts, ErrMarketUnavailable
	}
	m.IsOpen = false
	bumpMarketRevision(&m.Revision)
	return receipts, nil
}
func (m *PlayerStall) synchronized(s *State) bool {
	return s != nil && m.Valid() && m.UnitEconomy == s.UnitEconomyActive() && m.LastSimulatedMinute == s.Minutes
}

// QuoteDeposit changes a closed slot by adding stock to its current item, or
// replacing a fully emptied lot. No phantom stock from shipping/processing.
func (m *PlayerStall) QuoteDeposit(s *State, slot int, item FarmItem, qty, percent int) (*MarketTicket, error) {
	if !m.synchronized(s) || m.IsOpen || m.Revision >= ^uint64(0)-1 {
		return nil, ErrMarketUnavailable
	}
	price, ok := s.StallUnitPrice(item, percent)
	if slot < 0 || slot >= StallSlotCount || !ok || qty < 1 || qty > s.StallSlotLimit(item) {
		return nil, ErrMarketSlot
	}
	x := m.Slots[slot]
	if x.Quantity > 0 && (x.Item != item || qty > s.StallSlotLimit(item)-x.Quantity) {
		return nil, ErrMarketSlot
	}
	t, err := marketTicket(s, m, m.Revision, EconomyTransaction{Inputs: []ItemAmount{{item, qty}}, EventKind: EventEscrow, SourceID: fmt.Sprintf("stall/deposit/%d", slot)}, marketDeposit, slot, qty, price, m.SaleDay, item)
	if err == nil {
		t.basePrice = s.ItemPrice(item)
		t.percent = percent
	}
	return t, err
}

// Repricing never mutates recorded sales. This is a non-economic closed-slot
// action; consumers must present a selection before opening.
func (m *PlayerStall) SetPrice(s *State, slot, percent int) error {
	if !m.synchronized(s) || m.IsOpen || m.Revision >= ^uint64(0)-1 {
		return ErrMarketUnavailable
	}
	if slot < 0 || slot >= StallSlotCount || m.Slots[slot].Quantity <= 0 {
		return ErrMarketSlot
	}
	x := &m.Slots[slot]
	p, ok := s.StallUnitPrice(x.Item, percent)
	if !ok {
		return ErrMarketSlot
	}
	x.UnitPrice = p
	x.BasePrice = s.ItemPrice(x.Item)
	x.Percent = percent
	bumpMarketRevision(&m.Revision)
	return nil
}
func (m *PlayerStall) QuoteWithdraw(s *State, slot, wanted int) (*MarketTicket, error) {
	if !m.synchronized(s) || m.IsOpen || m.Revision >= ^uint64(0)-1 {
		return nil, ErrMarketUnavailable
	}
	if slot < 0 || slot >= StallSlotCount || wanted <= 0 || m.Slots[slot].Quantity <= 0 {
		return nil, ErrMarketSlot
	}
	x := m.Slots[slot]
	n := min(wanted, x.Quantity, s.BagSpace(x.Item).ItemRoom)
	if n <= 0 {
		return nil, ErrEconomyCapacity
	}
	return marketTicket(s, m, m.Revision, EconomyTransaction{Outputs: []ItemAmount{{x.Item, n}}, EventKind: EventEscrow, SourceID: fmt.Sprintf("stall/withdraw/%d", slot)}, marketWithdraw, slot, n, 0, m.SaleDay, x.Item)
}
func (m *PlayerStall) QuoteCollect(s *State) (*MarketTicket, error) {
	if !m.synchronized(s) || s.Coins < 0 || s.Coins > s.CoinBalanceLimit() || m.UnclaimedCoins <= 0 {
		return nil, ErrMarketUnavailable
	}
	n := min(m.UnclaimedCoins, s.CoinBalanceLimit()-s.Coins, m.balanceLimit()-m.TodayCollected)
	if n <= 0 {
		return nil, ErrEconomyFunds
	}
	return marketTicket(s, m, m.Revision, EconomyTransaction{CoinDelta: n, EventKind: EventItemSold, SourceID: fmt.Sprintf("stall/collect/%d/%d", m.SaleDay, m.Revision)}, marketCollect, 0, n, 0, m.SaleDay, 0)
}
func (m *PlayerStall) Commit(s *State, t *MarketTicket) (EconomyEvent, error) {
	if !m.synchronized(s) || t == nil || t.action < marketDeposit || t.action > marketCollect {
		return EconomyEvent{}, ErrMarketStale
	}
	event, err := marketCommit(s, m, m.Revision, t)
	if err != nil {
		return EconomyEvent{}, err
	}
	switch t.action {
	case marketDeposit:
		x := &m.Slots[t.slot]
		if x.Quantity == 0 {
			*x = StallSlot{Item: t.item}
		}
		x.Quantity += t.quantity
		x.Sold = 0
		x.UnitPrice = t.price
		x.BasePrice = t.basePrice
		x.Percent = t.percent
	case marketWithdraw:
		m.Slots[t.slot].Quantity -= t.quantity
	case marketCollect:
		m.UnclaimedCoins -= t.quantity
		m.TodayCollected += t.quantity
	}
	bumpMarketRevision(&m.Revision)
	return event, nil
}
