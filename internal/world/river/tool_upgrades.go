package river

import "errors"

// UpgradeToolID is a durable content key. Never derive it from a Tool index:
// Clear currently dispatches several tools, and watering already has levels.
type UpgradeToolID string

const (
	UpgradeAxe UpgradeToolID = "axe"
	UpgradeHoe UpgradeToolID = "hoe"
)

// ToolProgress is an additive, scalar snapshot for future save wiring. It
// contains neither pending purchase tickets nor gameplay objects. Zero is
// legacy behavior, including when older saves omit this entire field.
type ToolProgress struct {
	Axe uint8 `json:"axe,omitempty"`
	Hoe uint8 `json:"hoe,omitempty"`
}

func (p ToolProgress) Valid() bool { return p.Axe <= 1 && p.Hoe <= 1 }

func (p ToolProgress) Tier(tool UpgradeToolID) uint8 {
	switch tool {
	case UpgradeAxe:
		return p.Axe
	case UpgradeHoe:
		return p.Hoe
	}
	return 0
}

// ToolUpgradePrice charges the canonical wallet, wood ledger and OreItem stack.
type ToolUpgradePrice struct {
	Coins int `json:"coins"`
	Wood  int `json:"wood"`
	Ore   int `json:"ore"`
}

func (p ToolUpgradePrice) valid() bool {
	return p.Coins >= 0 && p.Wood >= 0 && p.Ore >= 0 && p.Ore <= BagSlots*StackLimit &&
		(p.Coins != 0 || p.Wood != 0 || p.Ore != 0)
}

type ToolUpgradeCatalog struct {
	Axe ToolUpgradePrice `json:"axe"`
	Hoe ToolUpgradePrice `json:"hoe"`
}

func DefaultToolUpgradeCatalog() ToolUpgradeCatalog {
	price := ToolUpgradePrice{Coins: 120, Wood: 10, Ore: 4}
	return ToolUpgradeCatalog{Axe: price, Hoe: price}
}

type ToolUpgradeOffer struct {
	Tool  UpgradeToolID
	Tier  uint8
	Price ToolUpgradePrice
}

var (
	ErrToolUpgradeInvalid     = errors.New("invalid tool upgrade")
	ErrToolUpgradeMaxed       = errors.New("tool is already at the highest tier")
	ErrToolUpgradeUnavailable = errors.New("not at the blacksmith")
	ErrToolUpgradeStale       = errors.New("tool upgrade offer expired")
)

// Offer exposes the tier and price even when the player can't afford them.
// The confirmed purchase flow must use PreviewToolUpgrade and CommitToolUpgrade.
func (c ToolUpgradeCatalog) Offer(progress ToolProgress, tool UpgradeToolID) (ToolUpgradeOffer, error) {
	price := c.Axe
	switch tool {
	case UpgradeAxe:
	case UpgradeHoe:
		price = c.Hoe
	default:
		return ToolUpgradeOffer{}, ErrToolUpgradeInvalid
	}
	if !progress.Valid() || !price.valid() {
		return ToolUpgradeOffer{}, ErrToolUpgradeInvalid
	}
	if progress.Tier(tool) != 0 {
		return ToolUpgradeOffer{}, ErrToolUpgradeMaxed
	}
	return ToolUpgradeOffer{Tool: tool, Tier: 1, Price: price}, nil
}

// ToolUpgradeTicket is transient and bound to both the economy and tool
// progress that were previewed. Copies share the underlying single-use intent.
type ToolUpgradeTicket struct {
	owner    *State
	progress *ToolProgress
	offer    ToolUpgradeOffer
	ticket   *EconomyTicket
}

func (t *ToolUpgradeTicket) Offer() ToolUpgradeOffer {
	if t == nil {
		return ToolUpgradeOffer{}
	}
	return t.offer
}

func (t *ToolUpgradeTicket) Cancel() {
	if t != nil {
		t.ticket.Cancel()
	}
}

// atBlacksmith must come from the current gameplay scene/reach check, not
// from a UI panel merely being open.
func (s *State) PreviewToolUpgrade(progress *ToolProgress, catalog ToolUpgradeCatalog, tool UpgradeToolID, atBlacksmith bool) (*ToolUpgradeTicket, error) {
	if progress == nil || s == nil {
		return nil, ErrToolUpgradeInvalid
	}
	if !atBlacksmith {
		return nil, ErrToolUpgradeUnavailable
	}
	offer, err := catalog.Offer(*progress, tool)
	if err != nil {
		return nil, err
	}
	tx := EconomyTransaction{
		CoinDelta: -offer.Price.Coins, WoodDelta: -offer.Price.Wood,
		EventKind: EventUpgrade, SourceID: "tool:" + string(tool) + "/tier:1",
	}
	if offer.Price.Ore != 0 {
		tx.Inputs = []ItemAmount{{OreItem, offer.Price.Ore}}
	}
	t, err := s.PreviewEconomyTransaction(tx)
	if err != nil {
		return nil, err
	}
	return &ToolUpgradeTicket{owner: s, progress: progress, offer: offer, ticket: t}, nil
}

// CommitToolUpgrade rechecks tier, price and reach. It commits the B0 ticket
// and marks the tier in one synchronous domain update, before handing the
// event to callers. No fallible work is left after the B0 commit.
func (s *State) CommitToolUpgrade(progress *ToolProgress, catalog ToolUpgradeCatalog, t *ToolUpgradeTicket, atBlacksmith bool) (EconomyEvent, error) {
	if t == nil || t.ticket == nil || s == nil || t.owner != s || progress == nil || t.progress != progress {
		return EconomyEvent{}, ErrToolUpgradeStale
	}
	if !atBlacksmith {
		t.Cancel()
		return EconomyEvent{}, ErrToolUpgradeUnavailable
	}
	offer, err := catalog.Offer(*progress, t.offer.Tool)
	if err != nil || offer != t.offer {
		t.Cancel()
		return EconomyEvent{}, ErrToolUpgradeStale
	}
	e, err := s.CommitEconomyTransaction(t.ticket)
	if err != nil {
		return EconomyEvent{}, err
	}
	if offer.Tool == UpgradeAxe {
		progress.Axe = offer.Tier
	} else {
		progress.Hoe = offer.Tier
	}
	return e, nil
}

// AxeStrikesRemaining applies a tier to a valid, still-present tree's base
// harvest profile. Existing damage is never reset or applied twice; an
// upgrade cannot remove a tree without the player landing another hit.
func (p ToolProgress) AxeStrikesRemaining(baseHits, damage int) int {
	if baseHits < 1 {
		return 0
	}
	if p.Axe == 1 && baseHits > 1 {
		baseHits--
	}
	return max(1, baseHits-max(0, damage))
}

// HoeTargets uses the original one-cell preview at tier 0. At tier 1 the
// second tile is directly ahead. A planted/tilled first tile is not a
// barrier, but real blocking geometry cannot be skipped to till beyond it.
func (p ToolProgress) HoeTargets(s *State, first, dir Cell) []Target {
	if s == nil {
		return nil
	}
	if p.Hoe != 1 {
		return s.Targets(Hoe, first, dir, 0)
	}
	if s.InTown() || !first.Valid() || !cardinalHoeDirection(dir) {
		return nil
	}
	second := first.Add(dir.Row, dir.Col)
	a := s.Targets(Hoe, first, dir, 0)[0]
	b := Target{Cell: second, Status: Invalid}
	if s.Fields[first.ID()].Planted || !s.Walkable(first) {
		a.Status = Invalid
	}
	if second.Valid() && !s.Fields[second.ID()].Planted &&
		s.activeSweep(first.Center(), second.Center()) {
		b = s.Targets(Hoe, second, dir, 0)[0]
	}
	return []Target{a, b}
}

func cardinalHoeDirection(p Cell) bool {
	return p.Row == 0 && (p.Col == -1 || p.Col == 1) ||
		p.Col == 0 && (p.Row == -1 || p.Row == 1)
}

// UseHoe rechecks eligibility with the same footprint at impact. The input
// caller still owns facing, target identity and reach checks for the swing.
func (p ToolProgress) UseHoe(s *State, first, dir Cell) int {
	if s == nil {
		return 0
	}
	if p.Hoe != 1 {
		return s.Use(Hoe, first, dir, 0)
	}
	n := 0
	for _, tile := range p.HoeTargets(s, first, dir) {
		if tile.Status == Ready {
			n += s.Use(Hoe, tile.Cell, dir, 0)
		}
	}
	return n
}
