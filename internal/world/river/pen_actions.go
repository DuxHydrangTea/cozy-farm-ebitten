package river

import "errors"

// These actions do not select an NPC or render a confirmation. The caller
// establishes its interaction context. The quote is read-only; only a
// state-bound one-shot ticket may commit.
type PenAction uint8

const (
	PenBuyAnimal PenAction = iota + 1
	PenUpgrade
	PenConvertCustom
)

type PenActionReason uint8

const (
	PenActionAvailable PenActionReason = iota
	PenActionInvalid
	PenActionStale
	PenActionFull
	PenActionNeedCustom
	PenActionAlreadyCustom
	PenActionMaxLevel
	PenActionLayoutBlocked
	PenActionFunds
	PenActionMaterials
	PenActionStock
	PenActionCounterLimit
	PenActionNeedsSpace
	PenActionNotRetired
	PenActionGoodsRemaining
)

// PenActionQuote is comparable and does not contain mutable aliases or a
// capability. LayoutReason is from L1; Reason describes the economic action.
// Current balances and stock are included so an old visible quote cannot
// silently authorize a different transaction when resources change.
type PenActionQuote struct {
	Ref                                               PenRef
	Action                                            PenAction
	Enabled                                           bool
	Reason                                            PenActionReason
	LayoutReason                                      PenReason
	Mode                                              PenMode
	Level, NewLevel, HerdCount, Capacity, NewCapacity int
	Cost                                              PenActionCost
	RequiredFence, RequiredGate                       int
	Coins, Wood, Stone, FenceStock, GateStock         int
}

var (
	ErrPenActionUnavailable = errors.New("pen action unavailable")
	ErrPenActionStale       = errors.New("pen action preview expired")
)

type PenActionTicket struct{ intent *penActionIntent }
type penActionIntent struct {
	owner             *State
	economy           *FarmEconomy
	quote             PenActionQuote
	sequence, nextPen uint64
	nextAnimal        int
	used              bool
}

func (t *PenActionTicket) Quote() PenActionQuote {
	if t == nil || t.intent == nil {
		return PenActionQuote{Reason: PenActionInvalid}
	}
	return t.intent.quote
}
func (t *PenActionTicket) Cancel() {
	if t != nil && t.intent != nil {
		t.intent.used = true
	}
}

// QuotePenAction performs no persistent writes, even for legacy nil PenMeta.
// It uses the same projection as UI/shop and the same conversion preview as
// the spatial commit. No pen ID is reserved merely by viewing a quote.
func (s *State) QuotePenAction(ref PenRef, action PenAction) PenActionQuote {
	q, _ := s.quotePenAction(ref, action)
	return q
}
func (s *State) quotePenAction(ref PenRef, action PenAction) (PenActionQuote, PenConversionPlan) {
	q := PenActionQuote{Ref: ref, Action: action, Reason: PenActionInvalid}
	var conversion PenConversionPlan
	if s == nil || s.Economy == nil || s.Economy.Bag == nil {
		return q, conversion
	}
	i, ok := s.ResolvePenRef(ref)
	if !ok || i < 0 || i >= len(s.Objects) {
		q.Reason = PenActionStale
		return q, conversion
	}
	p, ok := s.PenStatusAt(i)
	if !ok {
		return q, conversion
	}
	o := s.Objects[i]
	q.Mode, q.Level, q.NewLevel = p.Mode, p.Level, p.Level
	q.HerdCount, q.Capacity, q.NewCapacity = p.HerdCount, p.Capacity, p.Capacity
	q.LayoutReason = p.Reason
	q.Coins, q.Wood, q.Stone = s.Coins, s.Wood, s.BagQty(StoneItem)
	q.FenceStock, q.GateStock = s.Stock[Fence], s.Stock[Gate]
	if s.Economy.TransactionSeq == ^uint64(0) || (o.Pen == nil && s.NextPenID == ^uint64(0)) {
		q.Reason = PenActionCounterLimit
		return q, conversion
	}
	switch action {
	case PenBuyAnimal:
		if !p.PenLayoutValid() {
			q.Reason = PenActionLayoutBlocked
			return q, conversion
		}
		if p.HerdCount >= p.Capacity || p.HerdCount >= PenMaxAnimals {
			q.Reason = PenActionFull
			return q, conversion
		}
		if s.NextAnimal < 0 || s.NextAnimal == int(^uint(0)>>1) {
			q.Reason = PenActionCounterLimit
			return q, conversion
		}
		if s.RealtimeRules != nil {
			if _, ok := realtimePenDue(s.Minutes, s.realtimePenCycle(o.Kind)+1); !ok {
				q.Reason = PenActionCounterLimit
				return q, conversion
			}
		}
		q.Cost.Coins = s.PenAnimalPrice(o.Kind)
		if q.Cost.Coins <= 0 {
			return q, conversion
		}
	case PenUpgrade:
		if p.Mode != PenCustom {
			q.Reason = PenActionNeedCustom
			return q, conversion
		}
		if p.Level >= PenMaxLevel {
			q.Reason = PenActionMaxLevel
			return q, conversion
		}
		if !p.PenLayoutValid() {
			q.Reason = PenActionLayoutBlocked
			return q, conversion
		}
		q.NewLevel = p.Level + 1
		cost, ok := s.PenUpgradePrice(o.Kind, q.NewLevel)
		if !ok {
			return q, conversion
		}
		q.Cost = cost
		q.NewCapacity = penNextTierCapacity(p)
		if !penUpgradeAddsCapacity(p) {
			// Do not sell a larger tier that the current pasture cannot use.
			q.Reason = PenActionNeedsSpace
			return q, conversion
		}
	case PenConvertCustom:
		if p.Mode == PenCustom {
			q.Reason = PenActionAlreadyCustom
			return q, conversion
		}
		var reason PenReason
		conversion, reason = s.PreviewPenConversion(ref)
		q.RequiredFence, q.RequiredGate = conversion.RequiredFence, conversion.RequiredGate
		q.NewCapacity = conversion.Prospective.Capacity
		q.LayoutReason = reason
		if q.FenceStock < q.RequiredFence || q.GateStock < q.RequiredGate {
			q.Reason = PenActionStock
			return q, conversion
		}
		if reason != PenReady {
			q.Reason = PenActionLayoutBlocked
			return q, conversion
		}
	default:
		return q, conversion
	}
	if q.Coins < q.Cost.Coins {
		q.Reason = PenActionFunds
		return q, conversion
	}
	if q.Wood < q.Cost.Wood || q.Stone < q.Cost.Stone {
		q.Reason = PenActionMaterials
		return q, conversion
	}
	q.Enabled, q.Reason = true, PenActionAvailable
	return q, conversion
}

// The prospective limit is independent of existing herd and current level cap.
func penNextTierCapacity(p PenStatus) int {
	return min(PenLevelCapacity(p.Mode, p.Level+1), p.AreaCapacity, p.AnchorCapacity)
}

func penUpgradeAddsCapacity(p PenStatus) bool {
	return penNextTierCapacity(p) > PenLevelCapacity(p.Mode, p.Level)
}

func (s *State) BeginPenAction(ref PenRef, action PenAction) (*PenActionTicket, error) {
	q := s.QuotePenAction(ref, action)
	if !q.Enabled {
		return nil, ErrPenActionUnavailable
	}
	return &PenActionTicket{&penActionIntent{owner: s, economy: s.Economy, quote: q, sequence: s.Economy.TransactionSeq, nextPen: s.NextPenID, nextAnimal: s.NextAnimal}}, nil
}

func (s *State) CommitPenAction(t *PenActionTicket) (PenActionQuote, error) {
	var invalid PenActionQuote
	if t == nil || t.intent == nil || t.intent.owner != s || t.intent.used {
		return invalid, ErrPenActionStale
	}
	p := t.intent
	p.used = true // aliases are one-shot, including a rejected/cancelled commit.
	if s.Economy != p.economy || s.Economy == nil || s.Economy.TransactionSeq != p.sequence || s.NextPenID != p.nextPen || s.NextAnimal != p.nextAnimal {
		return invalid, ErrPenActionStale
	}
	q, conversion := s.quotePenAction(p.quote.Ref, p.quote.Action)
	if !q.Enabled || q != p.quote {
		return invalid, ErrPenActionStale
	}
	i, ok := s.ResolvePenRef(q.Ref)
	if !ok {
		return invalid, ErrPenActionStale
	}
	o := &s.Objects[i]
	newID := o.Pen == nil
	meta := PenMeta{Schema: PenMetaSchema, Mode: q.Mode, Level: q.NewLevel}
	if newID {
		meta.ID = s.NextPenID + 1
	} else {
		meta.ID = o.Pen.ID
	}
	if q.Action == PenConvertCustom {
		meta.Mode = PenCustom
		// L1 revalidates ref/geometry/fence and gate stock, then applies all
		// of them atomically. A failed conversion cannot spend or assign ID.
		if !s.CommitPenConversion(conversion, meta) {
			return invalid, ErrPenActionStale
		}
		if newID {
			s.NextPenID = meta.ID
		}
		s.Economy.TransactionSeq++
		s.setZoneVersion()
		return q, nil
	}
	tx := EconomyTransaction{CoinDelta: -q.Cost.Coins, WoodDelta: -q.Cost.Wood, EventKind: EventTransaction, SourceID: "pen-action"}
	if q.Cost.Stone > 0 {
		tx.Inputs = []ItemAmount{{Item: StoneItem, Quantity: q.Cost.Stone}}
	}
	if q.Action == PenUpgrade {
		tx.EventKind = EventUpgrade
	}
	payment, err := s.PreviewEconomyTransaction(tx)
	if err != nil {
		return invalid, err
	}
	if _, err = s.CommitEconomyTransaction(payment); err != nil {
		return invalid, err
	}
	// CommitEconomyTransaction mutates only wallet/bag/stock/sequence, never Objects.
	// The resolved object pointer therefore remains valid in this single-threaded domain.
	// No fallible mutation remains. The transaction and ID are durable
	// together, but the caller still controls external save/CAS semantics.
	if newID {
		s.NextPenID = meta.ID
	}
	o.Pen = &meta
	if q.Action == PenBuyAnimal {
		s.NextAnimal++
		a := Animal{ID: s.NextAnimal}
		if s.RealtimeRules != nil {
			a.NextReadyMinute, _ = realtimePenDue(s.Minutes, s.realtimePenCycle(o.Kind)+1)
			if s.Version >= LivestockSaveVersion {
				a.LifeStage = AnimalJuvenile
			}
		}
		o.Herd = append(o.Herd, a)
	}
	s.markObjectDirty(i)
	s.InvalidatePenLayout()
	s.setZoneVersion()
	return q, nil
}
