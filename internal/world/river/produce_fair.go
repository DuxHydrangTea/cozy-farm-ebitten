package river

import (
	"errors"
	"fmt"
)

// Fair days use the existing visible calendar (dawn index + 1). The template
// uses the existing Bench build stock for the decoration milestone.
const FairPeriodDays = 7
const FairEntryLimit = 3
const fairSmallReward = 10
const fairOrderReward = 20

type FairPhase uint8

const (
	FairUpcoming FairPhase = iota + 1
	FairOpen
	FairClosed
	FairSettled
)

func IsFairDay(calendarDay int) bool { return calendarDay > 0 && calendarDay%FairPeriodDays == 0 }
func FairCalendarDay(minute int) int { return careDay(minute) + 1 }
func FairNextDay(minute int) int {
	day := FairCalendarDay(minute)
	if day < 1 {
		return FairPeriodDays
	}
	if IsFairDay(day) && minute%Day >= MarketStart && minute%Day < MarketEnd {
		return day
	}
	if IsFairDay(day) && minute%Day < MarketStart && minute%Day >= 360 {
		return day
	}
	return (day/FairPeriodDays + 1) * FairPeriodDays
}
func FairPhaseAt(calendarDay, minute int) FairPhase {
	if !IsFairDay(calendarDay) {
		return 0
	}
	d := FairCalendarDay(minute)
	if d < calendarDay {
		return FairUpcoming
	}
	if d > calendarDay {
		return FairClosed
	}
	tod := minute % Day
	// Before 06:00 the previous visible day is still in force, but its fair
	// has closed at 17:00, not magically reopened before dawn.
	if tod < 360 || tod >= MarketEnd {
		return FairClosed
	}
	if tod < MarketStart {
		return FairUpcoming
	}
	return FairOpen
}
func FairSpecialOrder() []ItemAmount { return []ItemAmount{{ProduceItem(CropWheat), 2}, {EggItem, 1}} }
func (s *State) FairSpecialOrder() []ItemAmount {
	a := FairSpecialOrder()
	for i := range a {
		a[i] = s.AmountUnits(a[i])
	}
	return a
}
func FairEntryCategory(item FarmItem) (ItemCategory, bool) {
	i, ok := FarmItemInfo(item)
	if item == HoneyItem || !ok || !i.Sellable {
		return "", false
	}
	switch i.Category {
	case CategoryProduce, CategoryAnimal, CategoryProcessed:
		return i.Category, true
	}
	return "", false
}

// Entries are retained as historical references with a Returned bit, so
// score never changes because a reservation was reclaimed after closing.
type FairEntry struct {
	Item     FarmItem
	Returned bool
}
type FairInstance struct {
	Day                int
	LegacyClosed       bool `json:"legacyClosed,omitempty"`
	Entries            []FairEntry
	SubmittedOrder     bool
	Claimed2, Claimed4 bool
}

func (f FairInstance) ID() string { return fmt.Sprintf("fair/%d", f.Day) }
func (f FairInstance) Score() int {
	n := len(f.Entries)
	if f.SubmittedOrder {
		n += 2
	}
	return n
}
func (f FairInstance) calendarPhase(minute int) FairPhase {
	if f.LegacyClosed {
		return FairClosed
	}
	return FairPhaseAt(f.Day, minute)
}
func (f FairInstance) Phase(minute int) FairPhase {
	p := f.calendarPhase(minute)
	if p != FairClosed {
		return p
	}
	for _, x := range f.Entries {
		if !x.Returned {
			return p
		}
	}
	if f.Score() >= 2 && !f.Claimed2 || f.Score() >= 4 && !f.Claimed4 {
		return p
	}
	return FairSettled
}
func (f FairInstance) valid() bool {
	if !IsFairDay(f.Day) || len(f.Entries) > FairEntryLimit || f.Claimed2 && f.Score() < 2 || f.Claimed4 && f.Score() < 4 {
		return false
	}
	groups := map[ItemCategory]bool{}
	for _, x := range f.Entries {
		g, ok := FairEntryCategory(x.Item)
		if !ok || groups[g] {
			return false
		}
		groups[g] = true
	}
	return true
}

// No instance is created by advancing an empty calendar. Old unsettled
// instances survive later fairs, including reservations when the bag is full.
type ProduceFair struct {
	Version    int
	LastMinute int
	Revision   uint64
	Instances  map[int]FairInstance
}

func NewProduceFair(minute int) *ProduceFair {
	return &ProduceFair{Version: marketDomainVersion, LastMinute: minute, Instances: map[int]FairInstance{}}
}
func (f *ProduceFair) Valid() bool {
	if f == nil || f.Version != marketDomainVersion || f.LastMinute < 0 || f.Revision == ^uint64(0) || f.Instances == nil {
		return false
	}
	for day, x := range f.Instances {
		if day != x.Day || !x.valid() || x.LegacyClosed && day > FairCalendarDay(f.LastMinute) || x.calendarPhase(f.LastMinute) == FairUpcoming {
			return false
		}
		if x.calendarPhase(f.LastMinute) == FairOpen {
			for _, entry := range x.Entries {
				if entry.Returned {
					return false
				}
			}
		}
	}
	return true
}

// Advance runs after the canonical game clock advances. On the transition
// past 17:00 it automatically returns as many reservations as fit via B0.
// Any remainder is held for manual QuoteReturn, even across later fairs.
// Always dispatch all returned events even when a later return fails.
func (f *ProduceFair) Advance(s *State) ([]EconomyEvent, error) {
	if s == nil || !f.Valid() || s.Minutes < f.LastMinute {
		return nil, ErrMarketUnavailable
	}
	if s.Minutes == f.LastMinute {
		return nil, nil
	}
	day := FairCalendarDay(f.LastMinute)
	closing := f.Instance(day).calendarPhase(f.LastMinute) == FairOpen && f.Instance(day).calendarPhase(s.Minutes) == FairClosed
	f.LastMinute = s.Minutes
	bumpMarketRevision(&f.Revision)
	if !closing {
		return nil, nil
	}
	var events []EconomyEvent
	for slot, entry := range f.Instance(day).Entries {
		if entry.Returned {
			continue
		}
		ticket, err := f.QuoteReturn(s, day, slot)
		if errors.Is(err, ErrEconomyCapacity) {
			continue
		}
		if err != nil {
			return events, err
		}
		event, err := f.Commit(s, ticket)
		if err != nil {
			return events, err
		}
		events = append(events, event)
	}
	return events, nil
}
func (f *ProduceFair) synchronized(s *State) bool {
	return s != nil && f.Valid() && s.Minutes == f.LastMinute
}
func (f ProduceFair) Instance(day int) FairInstance {
	// Defensive copy for UI so it cannot mutate escrow by editing a slice.
	x, ok := f.Instances[day]
	if !ok {
		return FairInstance{Day: day}
	}
	x.Entries = append([]FairEntry(nil), x.Entries...)
	return x
}
func (f *ProduceFair) QuoteEntry(s *State, item FarmItem) (*MarketTicket, error) {
	if !f.synchronized(s) {
		return nil, ErrMarketUnavailable
	}
	day := FairCalendarDay(s.Minutes)
	if f.Instance(day).calendarPhase(s.Minutes) != FairOpen {
		return nil, ErrMarketUnavailable
	}
	x := f.Instance(day)
	g, ok := FairEntryCategory(item)
	if !ok || len(x.Entries) >= FairEntryLimit {
		return nil, ErrMarketSlot
	}
	for _, entry := range x.Entries {
		other, _ := FairEntryCategory(entry.Item)
		if other == g {
			return nil, ErrMarketSlot
		}
	}
	return marketTicket(s, f, f.Revision, EconomyTransaction{Inputs: []ItemAmount{{item, s.ItemYield(item)}}, EventKind: EventEscrow, SourceID: x.ID() + fmt.Sprintf("/entry/%d", len(x.Entries))}, fairEnter, len(x.Entries), s.ItemYield(item), 0, day, item)
}
func (f *ProduceFair) QuoteReturn(s *State, day, slot int) (*MarketTicket, error) {
	if !f.synchronized(s) || f.Instance(day).calendarPhase(s.Minutes) != FairClosed {
		return nil, ErrMarketUnavailable
	}
	x := f.Instance(day)
	if slot < 0 || slot >= len(x.Entries) || x.Entries[slot].Returned {
		return nil, ErrMarketSlot
	}
	item := x.Entries[slot].Item
	return marketTicket(s, f, f.Revision, EconomyTransaction{Outputs: []ItemAmount{{item, s.ItemYield(item)}}, EventKind: EventEscrow, SourceID: x.ID() + fmt.Sprintf("/return/%d", slot)}, fairReturn, slot, s.ItemYield(item), 0, day, item)
}
func (f *ProduceFair) QuoteSpecialOrder(s *State) (*MarketTicket, error) {
	if !f.synchronized(s) {
		return nil, ErrMarketUnavailable
	}
	day := FairCalendarDay(s.Minutes)
	x := f.Instance(day)
	if f.Instance(day).calendarPhase(s.Minutes) != FairOpen || x.SubmittedOrder {
		return nil, ErrMarketUnavailable
	}
	return marketTicket(s, f, f.Revision, EconomyTransaction{Inputs: s.FairSpecialOrder(), CoinDelta: s.CoinScale(fairOrderReward), EventKind: EventOrderFulfilled, SourceID: x.ID() + "/special"}, fairDeliver, 0, 0, 0, day, 0)
}

// Each milestone claims exactly once per fair; Bench uses build stock, not bag.
func (f *ProduceFair) QuoteReward(s *State, day, threshold int) (*MarketTicket, error) {
	if !f.synchronized(s) {
		return nil, ErrMarketUnavailable
	}
	x := f.Instance(day)
	phase := x.calendarPhase(s.Minutes)
	if phase != FairOpen && phase != FairClosed || x.Score() < threshold {
		return nil, ErrMarketUnavailable
	}
	if threshold == 4 && !x.Claimed4 {
		return marketTicket(s, f, f.Revision, EconomyTransaction{BuildStockGrant: &BuildStockAmount{Kind: Bench, Quantity: 1}, EventKind: EventFairClaimed, SourceID: x.ID() + "/reward/4"}, fairClaim, 0, 4, 0, day, 0)
	}
	if threshold != 2 || x.Claimed2 {
		return nil, ErrMarketUnavailable
	}
	return marketTicket(s, f, f.Revision, EconomyTransaction{CoinDelta: s.CoinScale(fairSmallReward), EventKind: EventFairClaimed, SourceID: x.ID() + "/reward/2"}, fairClaim, 0, 2, 0, day, 0)
}
func (f *ProduceFair) Commit(s *State, t *MarketTicket) (EconomyEvent, error) {
	if !f.synchronized(s) || t == nil || t.action < fairEnter || t.action > fairClaim {
		return EconomyEvent{}, ErrMarketStale
	}
	event, err := marketCommit(s, f, f.Revision, t)
	if err != nil {
		return EconomyEvent{}, err
	}
	x := f.Instance(t.day)
	switch t.action {
	case fairEnter:
		x.Entries = append(x.Entries, FairEntry{Item: t.item})
	case fairReturn:
		x.Entries[t.slot].Returned = true
	case fairDeliver:
		x.SubmittedOrder = true
	case fairClaim:
		if t.quantity == 4 {
			x.Claimed4 = true
		} else {
			x.Claimed2 = true
		}
	}
	f.Instances[t.day] = x
	bumpMarketRevision(&f.Revision)
	return event, nil
}
