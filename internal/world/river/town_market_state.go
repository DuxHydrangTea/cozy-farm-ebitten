package river

import "maps"

// Stable existing town fixtures. The content validator proves these
// approaches reachable without moving props, boundaries, sprites or routes.
const PlayerStallVenue = "quay-booth"
const ProduceFairVenue = "garden-booth"

type MarketMode uint8

const (
	MarketStallMode MarketMode = iota + 1
	MarketFairMode
)

func (s *State) NearbyMarket() MarketMode {
	if s == nil {
		return 0
	}
	switch s.NearbyVenue() {
	case PlayerStallVenue:
		return MarketStallMode
	case ProduceFairVenue:
		return MarketFairMode
	}
	return 0
}

// MarketClockEvents are transient, detached records of actual clock
// settlements. Never reconstructed on load; P4 consumers count Sales, not
// the later coin payout. Normal game Update drains before the next frame.
type MarketClockEvents struct {
	Sales   []StallSale
	Returns []EconomyEvent
}

func (s *State) DrainMarketClockEvents() MarketClockEvents {
	v := s.marketClockEvents
	s.marketClockEvents = MarketClockEvents{}
	return v
}
func (s *State) advanceTownMarkets() {
	if s.Economy == nil {
		return
	}
	if m := s.Economy.PlayerStall; m != nil {
		ev, _ := m.Advance(s.Minutes)
		s.marketClockEvents.Sales = append(s.marketClockEvents.Sales, ev...)
	}
	if f := s.Economy.ProduceFair; f != nil {
		ev, _ := f.Advance(s)
		s.marketClockEvents.Returns = append(s.marketClockEvents.Returns, ev...)
	}
}

// Only the explicitly opened venue initializes its optional save state.
// Rendering and old-save loading are read-only.
func (s *State) EnterTownMarket(mode MarketMode) bool {
	if s == nil || mode == 0 || s.NearbyMarket() != mode || s.Economy == nil {
		return false
	}
	switch mode {
	case MarketStallMode:
		if s.Economy.PlayerStall == nil {
			s.Economy.PlayerStall = NewPlayerStall(s.Minutes, s.Seed^0x795160ad)
			s.Economy.PlayerStall.UnitEconomy = s.UnitEconomyActive()
		}
		return s.Economy.PlayerStall.synchronized(s)
	case MarketFairMode:
		if s.Economy.ProduceFair == nil {
			s.Economy.ProduceFair = NewProduceFair(s.Minutes)
		}
		return s.Economy.ProduceFair.synchronized(s)
	}
	return false
}
func (s *State) PlayerMarketView() PlayerStall {
	if s == nil || s.Economy == nil || s.Economy.PlayerStall == nil {
		return PlayerStall{}
	}
	m := *s.Economy.PlayerStall
	m.Sales = append([]StallSale(nil), m.Sales...)
	return m
}
func (s *State) FairMarketView() ProduceFair {
	if s == nil || s.Economy == nil || s.Economy.ProduceFair == nil {
		return ProduceFair{}
	}
	f := *s.Economy.ProduceFair
	f.Instances = maps.Clone(f.Instances)
	for d, x := range f.Instances {
		x.Entries = append([]FairEntry(nil), x.Entries...)
		f.Instances[d] = x
	}
	return f
}

type MarketAction uint8

const (
	MarketDepositGoods MarketAction = iota + 1
	MarketWithdrawGoods
	MarketCollectCoins
	MarketOpenStall
	MarketCloseStall
	MarketRepriceStall
	MarketReserveEntry
	MarketReturnEntry
	MarketSpecialOrder
	MarketClaimReward
)

type MarketRequest struct {
	Action                                  MarketAction
	Slot, Quantity, Percent, Day, Threshold int
	Item                                    FarmItem
}

func (x MarketRequest) Mode() MarketMode {
	if x.Action >= MarketDepositGoods && x.Action <= MarketRepriceStall {
		return MarketStallMode
	}
	if x.Action >= MarketReserveEntry && x.Action <= MarketClaimReward {
		return MarketFairMode
	}
	return 0
}

type TownMarketQuote struct {
	Request             MarketRequest
	Economy             EconomyQuote
	Quantity, UnitPrice int
}
type townMarketIntent struct {
	owner         *State
	economy       *FarmEconomy
	minute        int
	revision, seq uint64
	used          bool
	quote         TownMarketQuote
	ticket        *MarketTicket
}
type TownMarketTicket struct{ intent *townMarketIntent }

func (t *TownMarketTicket) Quote() TownMarketQuote {
	if t == nil || t.intent == nil {
		return TownMarketQuote{}
	}
	q := t.intent.quote
	q.Economy.Transaction = cloneTx(q.Economy.Transaction)
	return q
}
func (t *TownMarketTicket) Cancel() {
	if t != nil && t.intent != nil {
		t.intent.used = true
		t.intent.ticket.Cancel()
	}
}
func (s *State) PreviewTownMarket(req MarketRequest) (*TownMarketTicket, error) {
	mode := req.Mode()
	if s == nil || mode == 0 || s.NearbyMarket() != mode || s.Economy == nil {
		return nil, ErrMarketUnavailable
	}
	i := &townMarketIntent{owner: s, economy: s.Economy, minute: s.Minutes, seq: s.Economy.TransactionSeq, quote: TownMarketQuote{Request: req}}
	var t *MarketTicket
	var err error
	if mode == MarketStallMode {
		m := s.Economy.PlayerStall
		if !m.synchronized(s) || m.Revision >= ^uint64(0)-1 {
			return nil, ErrMarketUnavailable
		}
		i.revision = m.Revision
		switch req.Action {
		case MarketDepositGoods:
			t, err = m.QuoteDeposit(s, req.Slot, req.Item, req.Quantity, req.Percent)
		case MarketWithdrawGoods:
			t, err = m.QuoteWithdraw(s, req.Slot, req.Quantity)
		case MarketCollectCoins:
			t, err = m.QuoteCollect(s)
		case MarketOpenStall:
			if m.IsOpen || s.Minutes%Day < MarketStart || s.Minutes%Day >= MarketEnd {
				return nil, ErrMarketUnavailable
			}
		case MarketCloseStall:
			if !m.IsOpen {
				return nil, ErrMarketUnavailable
			}
		case MarketRepriceStall:
			if m.IsOpen || req.Slot < 0 || req.Slot >= StallSlotCount || m.Slots[req.Slot].Quantity <= 0 {
				return nil, ErrMarketSlot
			}
			price, ok := s.StallUnitPrice(m.Slots[req.Slot].Item, req.Percent)
			if !ok {
				return nil, ErrMarketSlot
			}
			i.quote.UnitPrice = price
		}
	} else {
		f := s.Economy.ProduceFair
		if !f.synchronized(s) || f.Revision >= ^uint64(0)-1 {
			return nil, ErrMarketUnavailable
		}
		i.revision = f.Revision
		switch req.Action {
		case MarketReserveEntry:
			t, err = f.QuoteEntry(s, req.Item)
		case MarketReturnEntry:
			t, err = f.QuoteReturn(s, req.Day, req.Slot)
		case MarketSpecialOrder:
			t, err = f.QuoteSpecialOrder(s)
		case MarketClaimReward:
			t, err = f.QuoteReward(s, req.Day, req.Threshold)
		}
	}
	if err != nil {
		return nil, err
	}
	if t != nil {
		i.ticket = t
		i.quote.Economy = t.Quote()
		i.quote.Quantity = t.Quantity()
		i.quote.UnitPrice = t.UnitPrice()
	}
	return &TownMarketTicket{i}, nil
}
func (s *State) CommitTownMarket(t *TownMarketTicket) (EconomyEvent, []StallSale, error) {
	if t == nil || t.intent == nil || t.intent.used || t.intent.owner != s {
		return EconomyEvent{}, nil, ErrMarketStale
	}
	i := t.intent
	i.used = true
	req := i.quote.Request
	mode := req.Mode()
	if s.Economy == nil || s.Economy != i.economy || s.Economy.TransactionSeq != i.seq || s.Minutes != i.minute || s.NearbyMarket() != mode {
		return EconomyEvent{}, nil, ErrMarketStale
	}
	if mode == MarketStallMode {
		m := s.Economy.PlayerStall
		if !m.synchronized(s) || m.Revision != i.revision {
			return EconomyEvent{}, nil, ErrMarketStale
		}
		switch req.Action {
		case MarketOpenStall:
			ev, err := m.Open(s)
			return EconomyEvent{}, ev, err
		case MarketCloseStall:
			ev, err := m.Close(s)
			return EconomyEvent{}, ev, err
		case MarketRepriceStall:
			return EconomyEvent{}, nil, m.SetPrice(s, req.Slot, req.Percent)
		default:
			ev, err := m.Commit(s, i.ticket)
			return ev, nil, err
		}
	}
	f := s.Economy.ProduceFair
	if !f.synchronized(s) || f.Revision != i.revision {
		return EconomyEvent{}, nil, ErrMarketStale
	}
	ev, err := f.Commit(s, i.ticket)
	return ev, nil, err
}
