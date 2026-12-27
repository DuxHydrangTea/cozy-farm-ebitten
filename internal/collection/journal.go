package collection

import (
	"maps"
	"slices"
)

const (
	SchemaVersion     = 1
	UnitSchemaVersion = 2
	maxEventLines     = 64
	maxEventQuantity  = 1_000_000
	minutesPerDay     = 1440 // River Day, asserted by the future adapter.
	dawnMinute        = 360
)

type Discovery struct {
	Category string `json:"category"`
	FirstDay int    `json:"firstDay"`
	Quantity uint64 `json:"quantity"`
}

type Milestone struct {
	EarnedDay   int    `json:"earnedDay"`
	EarnedCount int    `json:"earnedCount"`
	TotalAtEarn int    `json:"totalAtEarn"`
	Reward      Reward `json:"reward"`
	Claimed     bool   `json:"claimed,omitempty"`
}

// State maps are monotonically accumulated and must be treated as read-only
// snapshots by the caller. Zero denotes an old/no-journal save, without any
// reconstructed history. Stored but temporarily unknown IDs survive reload.
type State struct {
	Schema     int    `json:"schema"`
	Cursor     uint64 `json:"cursor"`
	LastMinute int    `json:"lastMinute"`
	// HistoricalDisplayDay preserves monotone labels after V10 aligns a
	// pre-dawn legacy save back to the previous calendar date. Nonzero only
	// while the most recent committed event displays one day behind history.
	HistoricalDisplayDay int                  `json:"historicalDisplayDay,omitempty"`
	Discoveries          map[string]Discovery `json:"discoveries,omitempty"`
	Milestones           map[string]Milestone `json:"milestones,omitempty"`
	ObservedOn           map[string]int       `json:"observedOn,omitempty"`
}

func (s State) clone() State {
	s.Discoveries = maps.Clone(s.Discoveries)
	s.Milestones = maps.Clone(s.Milestones)
	s.ObservedOn = maps.Clone(s.ObservedOn)
	return s
}

// Validate checks save shape independently of the current active catalog.
// A future caller should also check LastMinute against the authoritative clock.
func (s State) Validate() error {
	if s.Schema != 0 && s.Schema != SchemaVersion && s.Schema != UnitSchemaVersion || s.LastMinute < 0 ||
		len(s.Discoveries) > maxRecords || len(s.Milestones) > maxRecords*3 || len(s.ObservedOn) > maxRecords {
		return ErrState
	}
	if s.HistoricalDisplayDay != 0 && s.HistoricalDisplayDay != displayDay(s.LastMinute)+1 {
		return ErrState
	}
	if s.Cursor == 0 {
		if s.LastMinute != 0 || s.HistoricalDisplayDay != 0 || len(s.Discoveries)+len(s.Milestones)+len(s.ObservedOn) != 0 {
			return ErrState
		}
		return nil
	}
	if s.Schema != SchemaVersion && s.Schema != UnitSchemaVersion || len(s.Discoveries) == 0 {
		return ErrState
	}
	// Historical category evidence is persisted independently of the current
	// catalog so removing/temporarily hiding rows doesn't invalidate rewards.
	// At most three milestone IDs can refer to one category.
	historyDay := max(displayDay(s.LastMinute), s.HistoricalDisplayDay)
	daysByCategory := map[string][]int{}
	for id, d := range s.Discoveries {
		if !stableID(id) || !stableID(d.Category) || d.FirstDay < 1 || d.FirstDay > historyDay || d.Quantity == 0 {
			return ErrState
		}
		daysByCategory[d.Category] = append(daysByCategory[d.Category], d.FirstDay)
	}
	for id, m := range s.Milestones {
		category, i, ok := milestoneParts(id)
		if !ok || m.EarnedDay < 1 || m.EarnedDay > historyDay ||
			m.Reward != rewardForSchema(s.Schema, category, i) || m.TotalAtEarn < 1 || m.TotalAtEarn > maxRecords ||
			m.EarnedCount < threshold(m.TotalAtEarn, milestonePercents[i]) || m.EarnedCount > m.TotalAtEarn {
			return ErrState
		}
		historical := 0
		for _, day := range daysByCategory[category] {
			if day <= m.EarnedDay {
				historical++
			}
		}
		if historical < m.EarnedCount {
			return ErrState
		}
	}
	for id, day := range s.ObservedOn {
		if !stableID(id) || day < -1 || day > careDay(s.LastMinute) {
			return ErrState
		}
	}
	return nil
}

// ValidateState adds known stable category checks, including disabled rows.
// Unknown historical IDs are retained and may anchor an old earned milestone;
// this is malformed-save validation, not cryptographic save tamper-proofing.
func (c Catalog) ValidateState(s State) error {
	if err := s.Validate(); err != nil {
		return err
	}
	for id, d := range s.Discoveries {
		if category, known := c.knownCategory[id]; known && category != d.Category {
			return ErrState
		}
	}
	return nil
}

type Amount struct {
	ItemID   uint16
	Quantity int
}

// Event is a typed projection of a successful acquisition, not a proposal,
// purchase, sale, bag diff or serialized queue. The future State adapter must
// enforce provenance and apply it once with the corresponding world mutation.
// Sequence is journal-local, persisting strictly increasing identity; it is
// not the EconomyTransactionSeq (legacy producers don't increment that).
type Event struct {
	Sequence      uint64
	Minute        int // Absolute River minute from the authoritative EconomyClock.
	Source        Source
	Outputs       []Amount
	ObservationID string
	SpotID        string
}

type Outcome struct {
	Duplicate     bool
	NewEntries    []string
	NewMilestones []string
}

// ApplyCommitted returns a candidate snapshot only. It never calls a producer
// or save writer. The outer River transaction must publish producer, journal
// and cursor together, not expose or persist the former before applying this.
func (c Catalog) ApplyCommitted(s State, e Event) (State, Outcome, error) {
	if err := c.ValidateState(s); err != nil {
		return s, Outcome{}, err
	}
	if !e.Source.valid() || e.Sequence == 0 || e.Minute < 0 {
		return s, Outcome{}, ErrEvent
	}
	if e.Sequence <= s.Cursor {
		return s, Outcome{Duplicate: true}, nil
	}
	if e.Sequence-s.Cursor != 1 {
		return s, Outcome{}, ErrSequence
	}
	if s.Cursor > 0 && e.Minute < s.LastMinute {
		return s, Outcome{}, ErrEvent
	}
	amounts := map[string]uint64{}
	if e.Source == Observation {
		id, ok := c.observations[e.ObservationID]
		if !ok || len(e.Outputs) != 0 || !slices.Contains(c.activeByID[id].Spots, e.SpotID) {
			return s, Outcome{}, ErrEvent
		}
		if !c.activeByID[id].Hours.contains(e.Minute) {
			return s, Outcome{}, ErrObservationTime
		}
		if day, seen := s.ObservedOn[e.SpotID]; seen && day == careDay(e.Minute) {
			return s, Outcome{}, ErrAlreadyObserved
		}
		amounts[id] = 1
	} else {
		if e.ObservationID != "" || e.SpotID != "" || len(e.Outputs) == 0 || len(e.Outputs) > maxEventLines {
			return s, Outcome{}, ErrEvent
		}
		for _, a := range e.Outputs {
			id, ok := c.itemRoutes[itemRoute{e.Source, a.ItemID}]
			if !ok {
				return s, Outcome{}, ErrEvent
			}
			if a.Quantity < 1 || uint64(a.Quantity) > maxEventQuantity-amounts[id] {
				return s, Outcome{}, ErrQuantity
			}
			amounts[id] += uint64(a.Quantity)
		}
	}

	var outcome Outcome
	newCategories := map[string]bool{}
	next := s.clone()
	if next.Schema == 0 {
		next.Schema = SchemaVersion
	}
	next.Cursor, next.LastMinute = e.Sequence, e.Minute
	// Keep discovery/milestone labels monotone; observation budgets still
	// use actual 06:00 care-day below. Retire the temporary anchor at the
	// next committed event on or after the matching calendar date.
	labelDay := max(displayDay(e.Minute), s.HistoricalDisplayDay)
	if displayDay(e.Minute) >= next.HistoricalDisplayDay {
		next.HistoricalDisplayDay = 0
	}
	if next.Discoveries == nil {
		next.Discoveries = make(map[string]Discovery)
	}
	for id, quantity := range amounts {
		d, known := s.Discoveries[id]
		if !known {
			d.Category = c.activeByID[id].Category
			d.FirstDay = labelDay
			outcome.NewEntries = append(outcome.NewEntries, id)
			newCategories[c.activeByID[id].Category] = true
		}
		count, ok := sumQuantity(d.Quantity, quantity)
		if !ok {
			return s, Outcome{}, ErrQuantity
		}
		d.Quantity = count
		next.Discoveries[id] = d
	}
	if e.Source == Observation {
		if next.ObservedOn == nil {
			next.ObservedOn = make(map[string]int)
		}
		next.ObservedOn[e.SpotID] = careDay(e.Minute)
	}
	categories := make([]string, 0, len(newCategories))
	for category := range newCategories {
		categories = append(categories, category)
	}
	slices.Sort(categories)
	slices.Sort(outcome.NewEntries)
	for _, category := range categories {
		after := c.Progress(next, category)
		for i, pct := range milestonePercents {
			target := threshold(after.Total, pct)
			if after.Discovered < target {
				continue
			}
			id := category + ":" + milestoneSuffixes[i]
			if _, earned := s.Milestones[id]; earned {
				continue
			}
			if next.Milestones == nil {
				next.Milestones = make(map[string]Milestone)
			}
			next.Milestones[id] = Milestone{EarnedDay: labelDay, EarnedCount: after.Discovered,
				TotalAtEarn: after.Total, Reward: rewardForSchema(next.Schema, category, i)}
			outcome.NewMilestones = append(outcome.NewMilestones, id)
		}
	}
	if err := c.ValidateState(next); err != nil {
		return s, Outcome{}, err
	}
	return next, outcome, nil
}

type ClaimPlan struct {
	Reward Reward
	Next   State
}

// PlanClaim stages a claim without spending or modifying the authoritative
// snapshot. Only a single authoritative profile transaction may use it;
// it must revalidate the live profile and commit reward + Next together.
// Discard on stale preview, insufficient room or save failure. A claim plan
// does NOT own an economy ticket and may not be reused after any commit.
func (c Catalog) PlanClaim(s State, id string) (ClaimPlan, error) {
	if err := c.ValidateState(s); err != nil {
		return ClaimPlan{}, err
	}
	category, ok := milestoneCategory(id)
	if !ok {
		return ClaimPlan{}, ErrNotEarned
	}
	if len(c.activeByGroup[category]) == 0 {
		return ClaimPlan{}, ErrDisabled
	}
	m, ok := s.Milestones[id]
	if !ok {
		return ClaimPlan{}, ErrNotEarned
	}
	if m.Claimed {
		return ClaimPlan{}, ErrClaimed
	}
	next := s.clone()
	m.Claimed = true
	next.Milestones[id] = m
	return ClaimPlan{Reward: m.Reward, Next: next}, nil
}

// CoinClaimPlan is a pure bounded wallet candidate, not a second ledger.
// The adapter uses its canonical wallet cap and validates the authoritative
// economy snapshot again before writing this plan's balance and journal together.
type CoinClaimPlan struct {
	Next                    State
	CoinsBefore, CoinsAfter int
}

func (c Catalog) PlanCoinClaim(s State, id string, coins, cap int) (CoinClaimPlan, error) {
	claim, err := c.PlanClaim(s, id)
	if err != nil {
		return CoinClaimPlan{}, err
	}
	if coins < 0 || cap < coins || claim.Reward.Coins > cap-coins {
		return CoinClaimPlan{}, ErrWalletCapacity
	}
	return CoinClaimPlan{Next: claim.Next, CoinsBefore: coins, CoinsAfter: coins + claim.Reward.Coins}, nil
}

// Display day rolls at midnight, matching the HUD. Per-spot observation
// budget rolls at River's 06:00 care/dawn boundary instead.
func displayDay(minute int) int { return minute/minutesPerDay + 1 }
func careDay(minute int) int {
	if minute < dawnMinute {
		return -1
	}
	return (minute - dawnMinute) / minutesPerDay
}
