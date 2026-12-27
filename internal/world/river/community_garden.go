package river

import (
	"errors"
	"fmt"
	"reflect"

	rc "cozyfarm.local/golang/content/river"
)

const GardenProjectID = "community_garden"
const GardenBoardID = "community_garden_board"

// GardenSaveVersion protects durable project contributions from older writers.
const GardenSaveVersion = 5
const gardenSchemaVersion = 1
const gardenClaimInterval = 3

type GardenPhase string

const (
	GardenFunding      GardenPhase = "funding"
	GardenConstruction GardenPhase = "construction"
	GardenCompleted    GardenPhase = "completed"
)

type GardenMaterial string

const (
	GardenWood  GardenMaterial = "wood"
	GardenStone GardenMaterial = "stone"
	GardenWheat GardenMaterial = "wheat"
	GardenCoins GardenMaterial = "coins"
)

var gardenMaterials = [...]GardenMaterial{GardenWood, GardenStone, GardenWheat, GardenCoins}

type GardenAmounts struct {
	Wood  int `json:"wood"`
	Stone int `json:"stone"`
	Wheat int `json:"wheat"`
	Coins int `json:"coins"`
}

// Catalog values are copied into progress only on the first confirmed contribution.
// A future price revision will not recalculate existing donors' obligations.
func gardenCost() GardenAmounts { return GardenAmounts{Wood: 20, Stone: 8, Wheat: 6, Coins: 120} }
func gardenReward() ItemAmount  { return ItemAmount{Item: SeedItem(CropWheat), Quantity: 3} }
func (a GardenAmounts) get(k GardenMaterial) int {
	switch k {
	case GardenWood:
		return a.Wood
	case GardenStone:
		return a.Stone
	case GardenWheat:
		return a.Wheat
	case GardenCoins:
		return a.Coins
	}
	return 0
}
func (a *GardenAmounts) add(k GardenMaterial, n int) {
	switch k {
	case GardenWood:
		a.Wood += n
	case GardenStone:
		a.Stone += n
	case GardenWheat:
		a.Wheat += n
	case GardenCoins:
		a.Coins += n
	}
}

type GardenBlockReason string

const (
	GardenOK              GardenBlockReason = ""
	GardenUnavailable     GardenBlockReason = "unavailable"
	GardenWrongLocation   GardenBlockReason = "wrong_location"
	GardenWrongPhase      GardenBlockReason = "wrong_phase"
	GardenInvalidMaterial GardenBlockReason = "invalid_material"
	GardenInvalidQuantity GardenBlockReason = "invalid_quantity"
	GardenOverNeed        GardenBlockReason = "over_need"
	GardenInsufficient    GardenBlockReason = "insufficient"
	GardenBagFull         GardenBlockReason = "bag_full"
	GardenCooldown        GardenBlockReason = "cooldown"
	GardenStale           GardenBlockReason = "stale"
	GardenInvalidState    GardenBlockReason = "invalid_state"
)

func (r GardenBlockReason) Error() string { return string(r) }
func GardenReason(err error) GardenBlockReason {
	if err == nil {
		return GardenOK
	}
	var reason GardenBlockReason
	if errors.As(err, &reason) {
		return reason
	}
	switch {
	case errors.Is(err, ErrEconomyStale):
		return GardenStale
	case errors.Is(err, ErrEconomyCapacity):
		return GardenBagFull
	case errors.Is(err, ErrEconomyInput), errors.Is(err, ErrEconomyFunds):
		return GardenInsufficient
	default:
		return GardenInvalidState
	}
}

type GardenProgress struct {
	ID                   string        `json:"id"`
	SchemaVersion        int           `json:"schemaVersion"`
	UnitEconomy          bool          `json:"unitEconomy,omitempty"`
	Phase                GardenPhase   `json:"phase"`
	Cost                 GardenAmounts `json:"cost"`
	Donated              GardenAmounts `json:"donated"`
	MigratedFundedMinute *int          `json:"migratedFundedMinute,omitempty"`
	FundedMinute         int           `json:"fundedMinute"`
	ReadyMinute          int           `json:"readyMinute"`
	CompletedMinute      int           `json:"completedMinute"`
	LastClaimDawnDay     *int          `json:"lastClaimDawnDay"`
	NextClaimDawnDay     int           `json:"nextClaimDawnDay"`
	InaugurationSeen     bool          `json:"inaugurationSeen"`
}

func cloneGarden(p *GardenProgress) *GardenProgress {
	if p == nil {
		return nil
	}
	q := *p
	if p.MigratedFundedMinute != nil {
		x := *p.MigratedFundedMinute
		q.MigratedFundedMinute = &x
	}
	if p.LastClaimDawnDay != nil {
		x := *p.LastClaimDawnDay
		q.LastClaimDawnDay = &x
	}
	return &q
}
func newGarden(states ...*State) *GardenProgress {
	s := recipeUnitState(states)
	p := &GardenProgress{ID: GardenProjectID, SchemaVersion: gardenSchemaVersion, Phase: GardenFunding, Cost: gardenCost()}
	if s != nil && s.UnitEconomyActive() {
		p.UnitEconomy = true
		p.Cost.Wheat = s.AmountUnits(ItemAmount{ProduceItem(CropWheat), p.Cost.Wheat}).Quantity
		p.Cost.Coins = s.CoinScale(p.Cost.Coins)
	}
	return p
}
func nextGardenDawn(m int) (int, bool) {
	if m < 0 {
		return 0, false
	}
	delta := (360 - m%Day + Day) % Day
	if delta == 0 {
		delta = Day
	}
	if m > int(^uint(0)>>1)-delta {
		return 0, false
	}
	return m + delta, true
}
func validateGarden(p *GardenProgress, minute int, loading bool, states ...*State) error {
	s := recipeUnitState(states)
	if p == nil {
		return nil
	}
	bad := fmt.Errorf("community garden: invalid progress")
	if minute < 0 || p.ID != GardenProjectID || p.SchemaVersion != gardenSchemaVersion || p.UnitEconomy != (s != nil && s.UnitEconomyActive()) {
		return bad
	}
	for _, k := range gardenMaterials {
		c, n := p.Cost.get(k), p.Donated.get(k)
		limit := int64(ledgerLimit)
		if p.UnitEconomy {
			if k == GardenWheat {
				limit *= int64(s.ItemYield(ProduceItem(CropWheat)))
			}
			if k == GardenCoins {
				limit *= 100
			}
		}
		if c <= 0 || int64(c) > limit || n < 0 || n > c {
			return bad
		}
	}
	if p.Donated == (GardenAmounts{}) {
		return bad
	}
	if p.Phase == GardenFunding {
		if p.Donated == p.Cost || p.FundedMinute != 0 || p.ReadyMinute != 0 || p.CompletedMinute != 0 || p.LastClaimDawnDay != nil || p.NextClaimDawnDay != 0 || p.InaugurationSeen {
			return bad
		}
		return nil
	}
	ready, ok := nextGardenDawn(p.FundedMinute)
	if !ok || p.Donated != p.Cost || p.FundedMinute > minute || p.ReadyMinute != ready {
		return bad
	}
	if p.Phase == GardenConstruction {
		if p.CompletedMinute != 0 || p.LastClaimDawnDay != nil || p.NextClaimDawnDay != 0 || p.InaugurationSeen || (!loading && minute >= ready) {
			return bad
		}
		return nil
	}
	if p.Phase != GardenCompleted || p.CompletedMinute != ready || minute < ready {
		return bad
	}
	initial := careDay(ready)
	if p.LastClaimDawnDay == nil {
		if p.NextClaimDawnDay != initial {
			return bad
		}
	} else {
		last := *p.LastClaimDawnDay
		if last < initial || last > careDay(minute) || p.NextClaimDawnDay != last+gardenClaimInterval {
			return bad
		}
	}
	return nil
}
func (s *State) settleCommunityGarden() {
	if p := s.CommunityGarden; p != nil && p.Phase == GardenConstruction && s.Minutes >= p.ReadyMinute {
		p.Phase = GardenCompleted
		p.CompletedMinute = p.ReadyMinute
		p.NextClaimDawnDay = careDay(p.ReadyMinute)
	}
}
func gardenBoardAvailable() bool {
	for _, f := range rc.Active().Town.Fixtures {
		if f.ID == GardenBoardID && f.Service == "talk" && f.Approach != nil {
			return true
		}
	}
	return false
}
func (s *State) gardenLocation() GardenBlockReason {
	if s == nil || s.Economy == nil || s.Economy.Bag == nil || s.collectionWriting || !s.validZoneVersion() || validateGarden(s.CommunityGarden, s.Minutes, false, s) != nil {
		return GardenInvalidState
	}
	if !gardenBoardAvailable() {
		return GardenUnavailable
	}
	if !s.InTown() || s.InInterior() || s.NearbyVenue() != GardenBoardID {
		return GardenWrongLocation
	}
	return GardenOK
}
func (s *State) gardenOwned(k GardenMaterial) int {
	switch k {
	case GardenWood:
		return s.Wood
	case GardenStone:
		return s.BagQty(StoneItem)
	case GardenWheat:
		return s.BagQty(ProduceItem(CropWheat))
	case GardenCoins:
		return s.Coins
	}
	return 0
}
func (s *State) gardenCanCarry() bool {
	if s == nil || s.Economy == nil || s.Economy.Bag == nil {
		return false
	}
	a := gardenReward()
	n := s.BagQty(a.Item)
	return n >= 0 && int64(n) <= int64(BagSlots)*int64(s.ItemStackLimit(a.Item))-int64(a.Quantity) && recipeUsedSlots(s, s.Economy.Bag)-recipeSlotCount(s, a.Item, n)+recipeSlotCount(s, a.Item, n+a.Quantity) <= BagSlots
}

type GardenLine struct {
	Kind                          GardenMaterial
	Required, Donated, Owned, Max int
	Disabled                      GardenBlockReason
}
type GardenView struct {
	ID                                                   string
	Phase                                                GardenPhase
	Lines                                                [4]GardenLine
	ReadyMinute                                          int
	ClaimReady, CanCarry, NearBoard, InaugurationPending bool
	NextClaimDawnDay                                     int
	SeedReward                                           ItemAmount
	ClaimDisabled                                        GardenBlockReason
}

func (s *State) gardenView(p *GardenProgress, location GardenBlockReason) GardenView {
	if p == nil {
		p = newGarden(s)
	}
	v := GardenView{ID: GardenProjectID, Phase: p.Phase, ReadyMinute: p.ReadyMinute, NextClaimDawnDay: p.NextClaimDawnDay, SeedReward: gardenReward(), NearBoard: location == GardenOK, InaugurationPending: p.Phase == GardenCompleted && !p.InaugurationSeen}
	for i, k := range gardenMaterials {
		owned := 0
		if s != nil {
			owned = max(0, s.gardenOwned(k))
		}
		need := max(0, p.Cost.get(k)-p.Donated.get(k))
		l := GardenLine{Kind: k, Required: p.Cost.get(k), Donated: p.Donated.get(k), Owned: owned, Max: min(owned, need), Disabled: location}
		if l.Disabled == GardenOK {
			switch {
			case p.Phase != GardenFunding:
				l.Disabled = GardenWrongPhase
			case need == 0:
				l.Disabled = GardenOverNeed
			case owned == 0:
				l.Disabled = GardenInsufficient
			}
		}
		v.Lines[i] = l
	}
	v.CanCarry = s.gardenCanCarry()
	v.ClaimReady = s != nil && p.Phase == GardenCompleted && careDay(s.Minutes) >= p.NextClaimDawnDay
	v.ClaimDisabled = location
	if location == GardenOK {
		switch {
		case p.Phase != GardenCompleted:
			v.ClaimDisabled = GardenWrongPhase
		case !v.ClaimReady:
			v.ClaimDisabled = GardenCooldown
		case !v.CanCarry:
			v.ClaimDisabled = GardenBagFull
		}
	}
	return v
}

// CommunityGardenView is a copy-only query. No initialization, clock settlement,
// reward, event, save or ceremony acknowledgment may occur in Draw.
func (s *State) CommunityGardenView() GardenView {
	if s == nil {
		return s.gardenView(nil, GardenInvalidState)
	}
	return s.gardenView(s.CommunityGarden, s.gardenLocation())
}

type GardenDonateQuote struct {
	Material      GardenMaterial
	Quantity      int
	Before, After GardenView
	Economy       EconomyQuote
}
type GardenClaimQuote struct {
	Before, After GardenView
	Economy       EconomyQuote
}
type GardenReceipt struct {
	Event      EconomyEvent
	ProjectID  string
	Material   GardenMaterial
	Quantity   int
	PhaseAfter GardenPhase
	Reward     ItemAmount
}
type gardenIntent struct {
	owner         *State
	before, after *GardenProgress
	minute        int
	ticket        *EconomyTicket
	used          bool
}
type GardenDonateTicket struct {
	intent *gardenIntent
	quote  GardenDonateQuote
}
type GardenClaimTicket struct {
	intent *gardenIntent
	quote  GardenClaimQuote
}

func (i *gardenIntent) cancel() {
	if i != nil {
		i.used = true
		i.ticket.Cancel()
	}
}
func (t *GardenDonateTicket) Cancel() {
	if t != nil {
		t.intent.cancel()
	}
}
func (t *GardenClaimTicket) Cancel() {
	if t != nil {
		t.intent.cancel()
	}
}
func (t *GardenDonateTicket) Quote() GardenDonateQuote {
	if t == nil {
		return GardenDonateQuote{}
	}
	q := t.quote
	q.Economy.Transaction = cloneTx(q.Economy.Transaction)
	return q
}
func (t *GardenClaimTicket) Quote() GardenClaimQuote {
	if t == nil {
		return GardenClaimQuote{}
	}
	q := t.quote
	q.Economy.Transaction = cloneTx(q.Economy.Transaction)
	return q
}
func (s *State) PreviewGardenDonate(k GardenMaterial, n int) (*GardenDonateTicket, error) {
	if loc := s.gardenLocation(); loc != GardenOK {
		return nil, loc
	}
	b := s.CommunityGardenView()
	if b.Phase != GardenFunding {
		return nil, GardenWrongPhase
	}
	idx := -1
	for i, m := range gardenMaterials {
		if m == k {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, GardenInvalidMaterial
	}
	if n <= 0 {
		return nil, GardenInvalidQuantity
	}
	l := b.Lines[idx]
	if n > l.Required-l.Donated {
		return nil, GardenOverNeed
	}
	if n > l.Owned {
		return nil, GardenInsufficient
	}
	p := cloneGarden(s.CommunityGarden)
	if p == nil {
		p = newGarden(s)
	}
	p.Donated.add(k, n)
	if p.Donated == p.Cost {
		ready, ok := nextGardenDawn(s.Minutes)
		if !ok {
			return nil, GardenInvalidState
		}
		p.Phase = GardenConstruction
		p.FundedMinute = s.Minutes
		p.ReadyMinute = ready
	}
	tx := EconomyTransaction{SourceID: "project:community_garden:donate:" + string(k), EventKind: EventTransaction}
	switch k {
	case GardenWood:
		tx.WoodDelta = -n
	case GardenCoins:
		tx.CoinDelta = -n
	case GardenStone:
		tx.Inputs = []ItemAmount{{Item: StoneItem, Quantity: n}}
	case GardenWheat:
		tx.Inputs = []ItemAmount{{Item: ProduceItem(CropWheat), Quantity: n}}
	}
	t, err := s.PreviewEconomyTransaction(tx)
	if err != nil {
		return nil, GardenReason(err)
	}
	a := s.gardenView(p, GardenOK)
	a.Lines[idx].Owned -= n
	a.Lines[idx].Max = min(a.Lines[idx].Owned, a.Lines[idx].Required-a.Lines[idx].Donated)
	if a.Phase == GardenFunding && a.Lines[idx].Disabled == GardenOK && a.Lines[idx].Max == 0 {
		a.Lines[idx].Disabled = GardenInsufficient
	}
	// Project the actual after-transaction spare slots for the reward, even
	// though funding/construction cannot claim yet.
	q := t.Quote()
	reward := gardenReward()
	count := s.BagQty(reward.Item)
	a.CanCarry = q.SlotsAfter-recipeSlotCount(s, reward.Item, count)+recipeSlotCount(s, reward.Item, count+reward.Quantity) <= BagSlots
	return &GardenDonateTicket{intent: &gardenIntent{s, cloneGarden(s.CommunityGarden), p, s.Minutes, t, false}, quote: GardenDonateQuote{k, n, b, a, q}}, nil
}
func (s *State) PreviewGardenClaim() (*GardenClaimTicket, error) {
	if loc := s.gardenLocation(); loc != GardenOK {
		return nil, loc
	}
	b := s.CommunityGardenView()
	if b.ClaimDisabled != GardenOK {
		return nil, b.ClaimDisabled
	}
	p := cloneGarden(s.CommunityGarden)
	d := careDay(s.Minutes)
	p.LastClaimDawnDay = &d
	p.NextClaimDawnDay = d + gardenClaimInterval
	reward := gardenReward()
	t, err := s.PreviewEconomyTransaction(EconomyTransaction{Outputs: []ItemAmount{reward}, EventKind: EventTransaction, SourceID: "project:community_garden:claim"})
	if err != nil {
		return nil, GardenReason(err)
	}
	a := s.gardenView(p, GardenOK)
	q := t.Quote()
	count := s.BagQty(reward.Item) + reward.Quantity
	a.CanCarry = int64(count) <= int64(BagSlots)*int64(s.ItemStackLimit(reward.Item))-int64(reward.Quantity) && q.SlotsAfter-recipeSlotCount(s, reward.Item, count)+recipeSlotCount(s, reward.Item, count+reward.Quantity) <= BagSlots
	return &GardenClaimTicket{intent: &gardenIntent{s, cloneGarden(s.CommunityGarden), p, s.Minutes, t, false}, quote: GardenClaimQuote{b, a, q}}, nil
}
func (s *State) commitGarden(i *gardenIntent) (EconomyEvent, error) {
	if i == nil || i.used || i.owner != s {
		return EconomyEvent{}, GardenStale
	}
	i.used = true
	defer i.ticket.Cancel()
	if loc := s.gardenLocation(); loc != GardenOK {
		return EconomyEvent{}, loc
	}
	if s.Minutes != i.minute || !reflect.DeepEqual(i.before, s.CommunityGarden) {
		return EconomyEvent{}, GardenStale
	}
	if err := validateGarden(i.after, s.Minutes, false, s); err != nil {
		return EconomyEvent{}, GardenInvalidState
	}
	event, err := s.CommitEconomyTransaction(i.ticket)
	if err != nil {
		return EconomyEvent{}, GardenReason(err)
	}
	s.CommunityGarden = i.after
	s.setZoneVersion()
	return event, nil
}
func (s *State) CommitGardenDonate(t *GardenDonateTicket) (GardenReceipt, error) {
	if t == nil {
		return GardenReceipt{}, GardenStale
	}
	event, err := s.commitGarden(t.intent)
	if err != nil {
		return GardenReceipt{}, err
	}
	return GardenReceipt{Event: event, ProjectID: GardenProjectID, Material: t.quote.Material, Quantity: t.quote.Quantity, PhaseAfter: s.CommunityGarden.Phase}, nil
}
func (s *State) CommitGardenClaim(t *GardenClaimTicket) (GardenReceipt, error) {
	if t == nil {
		return GardenReceipt{}, GardenStale
	}
	event, err := s.commitGarden(t.intent)
	if err != nil {
		return GardenReceipt{}, err
	}
	reward := gardenReward()
	return GardenReceipt{Event: event, ProjectID: GardenProjectID, Quantity: reward.Quantity, PhaseAfter: s.CommunityGarden.Phase, Reward: reward}, nil
}

// Call only from live Update after the completed garden actually enters view.
func (s *State) MarkGardenInaugurationSeen() bool {
	if s == nil || !s.InTown() || s.InInterior() || s.collectionWriting || !s.validZoneVersion() || validateGarden(s.CommunityGarden, s.Minutes, false, s) != nil || s.CommunityGarden == nil || s.CommunityGarden.Phase != GardenCompleted || s.CommunityGarden.InaugurationSeen {
		return false
	}
	s.CommunityGarden.InaugurationSeen = true
	return true
}

func (s *State) migrateUnitGarden(old *GardenProgress) (*GardenProgress, error) {
	if old == nil {
		return nil, nil
	}
	if err := validateGarden(old, s.Minutes, true); err != nil {
		return nil, err
	}
	p := cloneGarden(old)
	for _, a := range []*GardenAmounts{&p.Cost, &p.Donated} {
		var err error
		if a.Wheat > 0 {
			wheat, err := s.ScaleAmountChecked(ItemAmount{ProduceItem(CropWheat), a.Wheat})
			if err != nil {
				return nil, err
			}
			a.Wheat = wheat.Quantity
		}
		a.Coins, err = s.ScaleCoinChecked(a.Coins)
		if err != nil {
			return nil, err
		}
	}
	p.UnitEconomy = true
	if err := validateGarden(p, s.Minutes, true, s); err != nil {
		return nil, err
	}
	return p, nil
}
