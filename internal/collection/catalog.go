// Package collection implements the isolated River collection journal rules.
// It never reads a bag, creates a FarmItem, mutates the economy, or writes a save.
package collection

import (
	"errors"
	"math"
	"slices"
	"strings"
)

const maxRecords = 4096

type Source uint8

const (
	Harvest Source = iota + 1
	Animal
	Processing
	Fishing
	Gather
	Observation
	Decoration
)

func (s Source) valid() bool { return s >= Harvest && s <= Decoration }

// Entry identifies a gameplay acquisition independently of its label, icon,
// list position and current possession. Observation spots are audited anchors,
// not map coordinates or render frame IDs. ItemID 0 denotes no item.
type Entry struct {
	ID, Category        string
	DisplayKey, HintKey string
	Source              Source
	ItemID              uint16
	ObservationID       string
	Spots               []string
	Hours               ObservationWindow
	Disabled            bool
}

// ObservationWindow uses local game minutes with an inclusive start and
// exclusive end. The zero value means all day. V1 does not use overnight
// windows; the adapter must get these values from the audited fixture.
type ObservationWindow struct{ Start, End int }

func (w ObservationWindow) valid() bool {
	return w == (ObservationWindow{}) || w.Start >= 0 && w.Start < w.End && w.End <= minutesPerDay
}

func (w ObservationWindow) contains(minute int) bool {
	m := minute % minutesPerDay
	return w == (ObservationWindow{}) || m >= w.Start && m < w.End
}

// Reward captures the earned payout. Schema 1 only supports the authorized
// coin payouts for each category and threshold. Item fields are reserved to detect and reject
// malformed/unsupported snapshots, never allocated or granted in V1.
type Reward struct {
	Coins    int    `json:"coins,omitempty"`
	ItemID   uint16 `json:"itemId,omitempty"`
	Quantity int    `json:"quantity,omitempty"`
}

func v1Reward(category string, tier int) Reward {
	coins := [3]int{10, 25, 50}
	switch category {
	case "nature":
		coins = [3]int{3, 5, 10}
	case "animals":
		coins = [3]int{5, 10, 15}
	}
	return Reward{Coins: coins[tier]}
}

// MilestoneReward is the single payout policy for snapshots and projections.
func MilestoneReward(id string) (Reward, bool) {
	return MilestoneRewardForSchema(SchemaVersion, id)
}

// MilestoneRewardForSchema keeps the old journal payout contract available
// while an observed V1–V11 farm settles; only a V12 journal uses new coins.
func MilestoneRewardForSchema(schema int, id string) (Reward, bool) {
	category, tier, ok := milestoneParts(id)
	if !ok || schema != 0 && schema != SchemaVersion && schema != UnitSchemaVersion {
		return Reward{}, false
	}
	return rewardForSchema(schema, category, tier), true
}

func rewardForSchema(schema int, category string, tier int) Reward {
	r := v1Reward(category, tier)
	if schema == UnitSchemaVersion {
		r.Coins *= 100
	}
	return r
}

var (
	ErrCatalog         = errors.New("invalid collection catalog")
	ErrState           = errors.New("invalid collection snapshot")
	ErrEvent           = errors.New("invalid collection event")
	ErrSequence        = errors.New("collection event is not next in order")
	ErrQuantity        = errors.New("invalid collection quantity")
	ErrAlreadyObserved = errors.New("collection spot already observed this game day")
	ErrObservationTime = errors.New("collection fixture is outside observation hours")
	ErrWalletCapacity  = errors.New("collection reward does not fit wallet")
	ErrDisabled        = errors.New("collection category inactive")
	ErrNotEarned       = errors.New("collection milestone not earned")
	ErrClaimed         = errors.New("collection milestone already claimed")
)

type itemRoute struct {
	source Source
	item   uint16
}

type Catalog struct {
	knownCategory map[string]string
	activeByID    map[string]Entry
	activeByGroup map[string][]string
	itemRoutes    map[itemRoute]string
	observations  map[string]string
}

func stableID(s string) bool {
	if len(s) == 0 || len(s) > 96 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// NewCatalog is called at content registration, not during rendering. Disabled
// rows keep their contracts validated but participate in no routes/denominators.
func NewCatalog(entries []Entry) (Catalog, error) {
	if len(entries) > maxRecords {
		return Catalog{}, ErrCatalog
	}
	c := Catalog{
		knownCategory: make(map[string]string), activeByID: make(map[string]Entry), activeByGroup: make(map[string][]string),
		itemRoutes: make(map[itemRoute]string), observations: make(map[string]string),
	}
	ids, observations, spots := map[string]bool{}, map[string]bool{}, map[string]bool{}
	items := map[uint16]bool{}
	for _, e := range entries {
		if !stableID(e.ID) || !stableID(e.Category) || !stableID(e.DisplayKey) || !stableID(e.HintKey) || !e.Source.valid() || ids[e.ID] {
			return Catalog{}, ErrCatalog
		}
		ids[e.ID] = true
		c.knownCategory[e.ID] = e.Category
		if e.Source == Observation {
			if e.ItemID != 0 || !stableID(e.ObservationID) || observations[e.ObservationID] || len(e.Spots) == 0 || len(e.Spots) > maxRecords-len(spots) || !e.Hours.valid() {
				return Catalog{}, ErrCatalog
			}
			observations[e.ObservationID] = true
			for _, spot := range e.Spots {
				if !stableID(spot) || spots[spot] {
					return Catalog{}, ErrCatalog
				}
				spots[spot] = true
			}
		} else {
			if e.ItemID == 0 || e.ObservationID != "" || len(e.Spots) != 0 || e.Hours != (ObservationWindow{}) || items[e.ItemID] {
				return Catalog{}, ErrCatalog
			}
			items[e.ItemID] = true
		}
		if e.Disabled {
			continue
		}
		e.Spots = slices.Clone(e.Spots)
		c.activeByID[e.ID] = e
		c.activeByGroup[e.Category] = append(c.activeByGroup[e.Category], e.ID)
		if e.Source == Observation {
			c.observations[e.ObservationID] = e.ID
		} else {
			c.itemRoutes[itemRoute{e.Source, e.ItemID}] = e.ID
		}
	}
	for cat := range c.activeByGroup {
		slices.Sort(c.activeByGroup[cat])
	}
	return c, nil
}

type Progress struct{ Discovered, Total int }

func (c Catalog) Progress(s State, category string) Progress {
	p := Progress{Total: len(c.activeByGroup[category])}
	for _, id := range c.activeByGroup[category] {
		if _, ok := s.Discoveries[id]; ok {
			p.Discovered++
		}
	}
	return p
}

// EntryView contains only presentation keys and the explicit discovery count.
// Unlocking silhouettes and labels belongs to the UI, not the inventory.
type EntryView struct {
	ID, DisplayKey, HintKey string
	Discovered              bool
	FirstDay                int
	Quantity                uint64
	CurrentlyOwned          bool
}

func (c Catalog) Entries(s State, category string) []EntryView {
	return c.EntriesWithOwnership(s, category, nil)
}

// EntriesWithOwnership projects current holdings as a separate optional badge.
// The caller may use positive bag/shipping quantities. This does not mutate or
// infer discovery, history, unlock rewards or reveal unknown labels.
func (c Catalog) EntriesWithOwnership(s State, category string, owned map[uint16]bool) []EntryView {
	out := make([]EntryView, 0, len(c.activeByGroup[category]))
	for _, id := range c.activeByGroup[category] {
		e := c.activeByID[id]
		d, known := s.Discoveries[id]
		label := ""
		if known {
			label = e.DisplayKey
		}
		out = append(out, EntryView{ID: id, DisplayKey: label, HintKey: e.HintKey,
			Discovered: known, FirstDay: d.FirstDay, Quantity: d.Quantity,
			CurrentlyOwned: e.ItemID > 0 && owned[e.ItemID]})
	}
	return out
}

var milestonePercents = [3]int{25, 50, 100}
var milestoneSuffixes = [3]string{"25", "50", "100"}

func milestoneParts(id string) (string, int, bool) {
	category, suffix, ok := strings.Cut(id, ":")
	i := slices.Index(milestoneSuffixes[:], suffix)
	return category, i, ok && stableID(category) && i >= 0
}

func milestoneCategory(id string) (string, bool) {
	category, _, ok := milestoneParts(id)
	return category, ok
}

func threshold(total, pct int) int { return (total*pct + 99) / 100 }

func sumQuantity(a, b uint64) (uint64, bool) {
	if b > math.MaxUint64-a {
		return 0, false
	}
	return a + b, true
}
