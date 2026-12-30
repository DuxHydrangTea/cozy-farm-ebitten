package river

import (
	"errors"
	"sort"

	"cozyfarm.local/golang/internal/world"
)

// BuildExpandSaveVersion protects the combined warehouse/silo release from
// older writers. A named marker, not the input version alone, selects it.
const BuildExpandSaveVersion = 7

const (
	SiloCapacity = 120 // ration units supplied by each actually placed silo
	SiloRange    = 24  // inclusive Manhattan door-to-door distance, in map tiles
)

// SiloReserve is one feed-only farm pool, independent of bag, troughs and
// Warehouse. Auto defaults off. Built/unbuilt silo stock has no feed payload.
type SiloReserve struct {
	Rations int  `json:"rations"`
	Auto    bool `json:"auto"`
}

func (s *State) siloPlaced() int {
	if s == nil {
		return 0
	}
	n := 0
	for _, o := range s.Objects {
		if o.Kind == Silo {
			n++
		}
	}
	return n
}

func (s *State) SiloCapacity() int { return s.siloPlaced() * SiloCapacity }

// CanReturnSilo is the shared reclaim guard; returning a silo never destroys
// stored units. A move retains capacity and the pool, and merely changes coverage.
func (s *State) CanReturnSilo() bool {
	if s == nil || s.siloPlaced() == 0 {
		return false
	}
	reserve := 0
	if s.Silo != nil {
		reserve = s.Silo.Rations
	}
	return reserve >= 0 && reserve <= s.SiloCapacity()-SiloCapacity
}

// ValidateSilo is pure. The common build/save layer must install the reserve
// marker on the first successful acquisition/placement and raise the version.
func (s *State) ValidateSilo() error {
	bad := errors.New("dữ liệu kho thức ăn không hợp lệ")
	if s == nil {
		return bad
	}
	if s.Stock[Silo] < 0 {
		return bad
	}
	if s.Silo == nil {
		if s.siloPlaced() != 0 || s.Stock[Silo] != 0 {
			return bad
		}
		return nil
	}
	if s.Silo.Rations < 0 || s.Silo.Rations > s.SiloCapacity() {
		return bad
	}
	for _, o := range s.Objects {
		if o.Kind == Silo && !o.validSiloPayload() {
			return bad
		}
	}
	return nil
}

// The feed pool lives in State, never in an individual object's payload.
func (o Object) validSiloPayload() bool {
	return o.Pen == nil && o.Processing == nil && len(o.Herd) == 0 &&
		o.Stored == 0 && o.Work == 0 && o.Level == 0 &&
		o.Feed == 0 && o.LegacyGoods == 0 && o.ChopDamage == 0 && o.TypeID == ""
}

// PenSiloForecast distinguishes physical coverage, global automation,
// shortage before delivery, planned delivery, and unmet need after delivery.
type PenSiloForecast struct {
	Covered, Auto         bool
	Need, Delivery, Unmet int
	Minute                int // absolute next due; zero in legacy
}

type siloDawnEntry struct {
	index          int
	door           Cell
	refID          uint64
	kind           Kind
	need, delivery int
}

// siloDawnPlan has no side effects. A pen joins the plan at most once even
// within multiple silos' ranges. Full-product animals are excluded by the
// same existing trough-only forecast used for actual settlement.
//
// Order is deterministic, independent of swap-deletions in Objects; start
// rotates by dawn day and each pass gives one ration per eligible pen.
func (s *State) siloDawnPlan(day int) []siloDawnEntry {
	if s == nil {
		return nil
	}
	var doors []Cell
	for _, o := range s.Objects {
		if o.Kind == Silo && o.Door().Valid() {
			doors = append(doors, o.Door())
		}
	}
	if len(doors) == 0 {
		return nil
	}
	var entries []siloDawnEntry
	for i, o := range s.Objects {
		if o.Kind == Silo || !o.Kind.Pen() || !o.Door().Valid() {
			continue
		}
		p := o.Door()
		var covered bool
		for _, d := range doors {
			if abs(p.Row-d.Row)+abs(p.Col-d.Col) <= SiloRange {
				covered = true
				break
			}
		}
		if !covered {
			continue
		}
		id := uint64(0)
		if o.Pen != nil {
			id = o.Pen.ID
		}
		f := planPenDawn(o, day)
		entries = append(entries, siloDawnEntry{index: i, door: p, refID: id, kind: o.Kind, need: f.NeedsFeed})
	}
	if s.Silo == nil || !s.Silo.Auto || s.Silo.Rations <= 0 || len(entries) == 0 {
		return entries
	}
	// Coordinates plus stable pen ID define an unambiguous identity in a
	// validated farm; sorting is independent of input slice order.
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.door.Row != b.door.Row {
			return a.door.Row < b.door.Row
		}
		if a.door.Col != b.door.Col {
			return a.door.Col < b.door.Col
		}
		if a.kind != b.kind {
			return a.kind < b.kind
		}
		return a.refID < b.refID
	})
	// Zero-demand pens remain in the coverage projection but are excluded
	// from the rotation: a cluster of full/empty pens must not bias the
	// first ration toward one of two competing hungry pens.
	eligible := make([]int, 0, len(entries))
	for j, e := range entries {
		if e.need > 0 {
			eligible = append(eligible, j)
		}
	}
	if len(eligible) == 0 {
		return entries
	}
	remaining := min(s.Silo.Rations, s.SiloCapacity())
	start := day % len(eligible)
	if start < 0 {
		start += len(eligible)
	}
	// At most MaxPenHerd passes. Existing trough contents were included
	// in each need; no extra feed is left in a trough by automatic delivery.
	for pass := 0; pass < MaxPenHerd && remaining > 0; pass++ {
		added := 0
		for j := 0; j < len(eligible) && remaining > 0; j++ {
			e := &entries[eligible[(start+j)%len(eligible)]]
			if e.delivery < e.need {
				e.delivery++
				remaining--
				added++
			}
		}
		if added == 0 {
			break
		}
	}
	return entries
}

func (s *State) PenSiloForecast(i int) PenSiloForecast {
	if s == nil || i < 0 || i >= len(s.Objects) || s.Objects[i].Kind == Silo || !s.Objects[i].Kind.Pen() {
		return PenSiloForecast{}
	}
	if s.RealtimeRules != nil {
		_, f := s.realtimePenForecast(i)
		return f
	}
	day := s.NextDawnDay()
	need := planPenDawn(s.Objects[i], day).NeedsFeed
	out := PenSiloForecast{Need: need, Unmet: need, Auto: s.Silo != nil && s.Silo.Auto}
	for _, e := range s.siloDawnPlan(day) {
		if e.index == i {
			out.Covered = true
			out.Delivery = e.delivery
			out.Unmet = need - e.delivery
			break
		}
	}
	return out
}

// Called once by settleFarm under the existing LastPaidDay guard,
// immediately before its ordinary per-pen settlement loop.
func (s *State) deliverSiloDawn(day int) {
	if s == nil || s.Silo == nil || !s.Silo.Auto || s.Silo.Rations <= 0 {
		return
	}
	plan := s.siloDawnPlan(day)
	used := 0
	for _, e := range plan {
		if e.delivery > 0 {
			s.Objects[e.index].Feed += e.delivery
			s.markObjectDirty(e.index)
			used += e.delivery
		}
	}
	if used > 0 {
		next := *s.Silo
		next.Rations -= used
		s.Silo = &next
	}
}

type SiloView struct {
	Placed, Reserve, Capacity, Bag, DepositMax, WithdrawMax    int
	Auto, Near                                                 bool
	CoveredPens, CoveredHerd, CoveredNeed, NextDelivery, Unmet int
	Minute                                                     int // earliest due among covered pens; zero in legacy
}

// Manual transfers and toggle use an actual placed silo's farm door. Auto
// delivery intentionally does not depend on the avatar's current zone.
func (s *State) siloNear(i int) bool {
	if s == nil || s.InTown() || s.InInterior() || i < 0 || i >= len(s.Objects) || s.Objects[i].Kind != Silo {
		return false
	}
	d := s.Objects[i].Door()
	return d.Valid() && world.Dist2(d.Center(), s.Player) <= 25*25 && s.routeEdge(s.Player, d.Center())
}

func (s *State) SiloView(i int) SiloView {
	if s == nil {
		return SiloView{}
	}
	v := SiloView{Placed: s.siloPlaced(), Capacity: s.SiloCapacity(), Bag: s.BagQty(RationItem), Near: s.siloNear(i)}
	if s.Silo != nil {
		v.Reserve, v.Auto = s.Silo.Rations, s.Silo.Auto
	}
	v.DepositMax = max(0, min(v.Bag, v.Capacity-v.Reserve))
	if s.Economy != nil && s.Economy.Bag != nil {
		room := s.ItemStackRoom(RationItem, v.Bag, max(0, BagSlots-s.UsedBagSlots()))
		v.WithdrawMax = max(0, min(room, v.Reserve))
	}
	if s.RealtimeRules != nil {
		for i, o := range s.Objects {
			if !o.Kind.Pen() || !s.realtimePenCovered(o) {
				continue
			}
			v.CoveredPens++
			v.CoveredHerd += len(o.Herd)
			due := s.NextPenProductionMinute(i)
			if due > 0 && (v.Minute == 0 || due < v.Minute) {
				v.Minute = due
			}
		}
		for _, e := range s.realtimePenProjection(v.Minute) {
			if e.covered {
				v.CoveredNeed += len(e.missing)
				v.NextDelivery += e.delivered
			}
		}
		v.Unmet = v.CoveredNeed - v.NextDelivery
		return v
	}
	for _, e := range s.siloDawnPlan(s.NextDawnDay()) {
		v.CoveredPens++
		v.CoveredHerd += len(s.Objects[e.index].Herd)
		v.CoveredNeed += e.need
		v.NextDelivery += e.delivery
	}
	v.Unmet = v.CoveredNeed - v.NextDelivery
	return v
}

type SiloAction uint8

const (
	SiloDeposit SiloAction = iota + 1
	SiloWithdraw
	SiloToggleAuto
)

type SiloActionReason uint8

const (
	SiloActionAvailable SiloActionReason = iota
	SiloActionInvalid
	SiloActionFar
	SiloActionQuantity
	SiloActionCapacity
	SiloActionBag
	SiloActionReserve
	SiloActionCounterLimit
)

type SiloQuote struct {
	SiloView
	Action   SiloAction
	Quantity int
	Index    int
	Door     Cell
	Minute   int
	NewAuto  bool
	Enabled  bool
	Reason   SiloActionReason
}

var (
	ErrSiloUnavailable = errors.New("silo action unavailable")
	ErrSiloStale       = errors.New("silo action preview expired")
)

func (s *State) QuoteSiloAction(i int, action SiloAction, n int) SiloQuote {
	q := SiloQuote{SiloView: s.SiloView(i), Action: action, Quantity: n, Index: i, Reason: SiloActionInvalid}
	if s == nil || s.Silo == nil || s.Economy == nil || s.Economy.Bag == nil || i < 0 || i >= len(s.Objects) || s.Objects[i].Kind != Silo {
		return q
	}
	q.Door, q.Minute, q.NewAuto = s.Objects[i].Door(), s.Minutes, q.Auto
	if !q.Near {
		q.Reason = SiloActionFar
		return q
	}
	if s.Economy.TransactionSeq == ^uint64(0) {
		q.Reason = SiloActionCounterLimit
		return q
	}
	switch action {
	case SiloDeposit:
		if n <= 0 {
			q.Reason = SiloActionQuantity
			return q
		}
		if n > q.Bag {
			q.Reason = SiloActionBag
			return q
		}
		if n > q.DepositMax {
			q.Reason = SiloActionCapacity
			return q
		}
	case SiloWithdraw:
		if n <= 0 {
			q.Reason = SiloActionQuantity
			return q
		}
		if n > q.Reserve {
			q.Reason = SiloActionReserve
			return q
		}
		if n > q.WithdrawMax {
			q.Reason = SiloActionBag
			return q
		}
	case SiloToggleAuto:
		if n != 0 {
			q.Reason = SiloActionQuantity
			return q
		}
		q.NewAuto = !q.Auto
	default:
		return q
	}
	q.Enabled, q.Reason = true, SiloActionAvailable
	return q
}

type SiloTicket struct{ intent *siloIntent }
type siloIntent struct {
	owner           *State
	economy         *FarmEconomy
	reserve         *SiloReserve
	sequence, epoch uint64
	player          world.Vec
	quote           SiloQuote
	payment         *EconomyTicket
	used            bool
}

func (t *SiloTicket) Quote() SiloQuote {
	if t == nil || t.intent == nil {
		return SiloQuote{Reason: SiloActionInvalid}
	}
	return t.intent.quote
}
func (t *SiloTicket) Cancel() {
	if t != nil && t.intent != nil {
		t.intent.used = true
		if t.intent.payment != nil {
			t.intent.payment.Cancel()
		}
	}
}

func (s *State) BeginSiloAction(i int, action SiloAction, n int) (*SiloTicket, error) {
	q := s.QuoteSiloAction(i, action, n)
	if !q.Enabled {
		return nil, ErrSiloUnavailable
	}
	var pay *EconomyTicket
	if action != SiloToggleAuto {
		tx := EconomyTransaction{SourceID: "silo-transfer", EventKind: EventTransaction}
		if action == SiloDeposit {
			tx.Inputs = []ItemAmount{{Item: RationItem, Quantity: n}}
		} else {
			tx.Outputs = []ItemAmount{{Item: RationItem, Quantity: n}}
		}
		var err error
		pay, err = s.PreviewEconomyTransaction(tx)
		if err != nil {
			return nil, err
		}
	}
	return &SiloTicket{&siloIntent{owner: s, economy: s.Economy, reserve: s.Silo,
		sequence: s.Economy.TransactionSeq, epoch: s.structureEpoch, player: s.Player, quote: q, payment: pay}}, nil
}

func (s *State) CommitSiloAction(t *SiloTicket) (SiloQuote, error) {
	var invalid SiloQuote
	if s == nil || t == nil || t.intent == nil || t.intent.owner != s || t.intent.used {
		return invalid, ErrSiloStale
	}
	p := t.intent
	p.used = true
	if s.Economy == nil || s.Economy != p.economy || s.Silo == nil || s.Silo != p.reserve ||
		s.Economy.TransactionSeq != p.sequence || s.structureEpoch != p.epoch || s.Player != p.player {
		return invalid, ErrSiloStale
	}
	q := s.QuoteSiloAction(p.quote.Index, p.quote.Action, p.quote.Quantity)
	if !q.Enabled || q != p.quote {
		return invalid, ErrSiloStale
	}
	next := *s.Silo
	switch q.Action {
	case SiloDeposit:
		next.Rations += q.Quantity
	case SiloWithdraw:
		next.Rations -= q.Quantity
	case SiloToggleAuto:
		next.Auto = q.NewAuto
	}
	if q.Action == SiloToggleAuto {
		// No bag transaction for an ON/OFF toggle. Invalidate older economy
		// tickets as with every successful player resource-control action.
		s.Economy.TransactionSeq++
	} else {
		if _, err := s.CommitEconomyTransaction(p.payment); err != nil {
			return invalid, err
		}
	}
	// No fallible operations remain once the bag exchange has committed.
	s.Silo = &next
	s.setZoneVersion()
	return q, nil
}
