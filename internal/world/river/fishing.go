package river

import (
	"errors"
	"math"
	"slices"
	"strconv"
)

type FishingPhase uint8

const (
	FishingIdle FishingPhase = iota
	FishingWaiting
	FishingBite
	FishingReeling
	FishingPending
)

type FishingMode uint8

const (
	FishingStandard FishingMode = iota
	FishingAssist
	FishingEasy
)

var (
	ErrFishingConfig   = errors.New("invalid fishing configuration or progress")
	ErrFishingOwner    = errors.New("fishing session belongs to a different farm state")
	ErrFishingNoRod    = errors.New("fishing rod is locked")
	ErrFishingSpot     = errors.New("fishing spot or stance unavailable")
	ErrFishingCooldown = errors.New("fishing spot is cooling down")
	ErrFishingBusy     = errors.New("fishing attempt or catch already active")
	ErrFishingClock    = errors.New("invalid fishing simulation clock")
	ErrFishingNoFish   = errors.New("no eligible fishing species")
	ErrFishingStale    = errors.New("fishing catch no longer available")
	ErrFishingSpecies  = errors.New("fishing species has no approved item mapping")
)

// Update ticks are active 60 Hz simulation steps, not render frames,
// wall-clock intervals, or River's separate absolute economy minute.
const fishingTPS = 60
const fishingReelTicks = fishingTPS + fishingTPS/2
const fishingMaxAttemptTicks = 12 * fishingTPS

type FishingSpecies struct {
	ID          string
	SpotTags    []string
	Weight      uint32
	RainBonus   uint32
	FromMinute  int
	UntilMinute int
}

type FishingConfig struct {
	Spots   []FishingSpot
	Species []FishingSpecies
}

type FishingCatch struct {
	CastID   uint64 `json:"castId"`
	Spot     string `json:"spot"`
	Species  string `json:"species"`
	Quantity int    `json:"quantity"`
}

// FishingProgress is persisted in the same atomic save payload as the
// canonical State by its owner adapter. Active casts aren't restored, but
// their consumed CastSerial is: quitting can't reroll the same attempt.
type FishingProgress struct {
	Rod              bool             `json:"rod,omitempty"`
	CastSerial       uint64           `json:"castSerial,omitempty"`
	CooldownUntil    map[string]int   `json:"cooldownUntil,omitempty"`
	CooldownUntilUTC map[string]int64 `json:"cooldownUntilUtc,omitempty"`
	Discovered       map[string]bool  `json:"discovered,omitempty"`
	Pending          *FishingCatch    `json:"pending,omitempty"`
}

type FishingInput struct {
	Facing     FishingFacing
	ActionDown bool
	Blocked    bool // real caller modal/build/travel/input suppression state
}

type FishingView struct {
	Phase                          FishingPhase
	Spot                           string
	Tick, Deadline                 int64
	ReelRound, ReelHits            uint8
	ReelTargetStart, ReelTargetEnd int64 // inclusive/exclusive tick bounds
	Pending                        *FishingCatch
}

type fishingAttempt struct {
	spot        FishingSpot
	target      Cell
	species     string
	mode        FishingMode
	deadline    int64
	minute      int
	held, spent bool
	round, hits uint8
}

// FishingAuthority is the private domain seam for the canonical State/save
// adapter. Each loaded State must have exactly one authority, created by the
// adapter, not by UI panels or individual commands. No global registry is
// used. The constructor is package-private. Production commands are restricted
// to the single State-owned binding; callers cannot construct another.
type FishingAuthority struct {
	session FishingSession
}

// FishingSession is a handle to one authority-owned session. Copying a
// handle preserves its identity; it does not fork a pending catch. Use only
// a handle returned by FishingAuthority.Session, on one serialized update
// loop. Rendering only calls View().
type FishingSession struct {
	*fishingSession
}

// Session returns the same underlying session each time for its owner.
func (a *FishingAuthority) Session(owner *State) (FishingSession, error) {
	if a == nil || a.session.fishingSession == nil || owner != a.session.owner {
		return FishingSession{}, ErrFishingOwner
	}
	return a.session, nil
}

type fishingSession struct {
	owner    *State
	seed     uint64
	spots    map[string]FishingSpot
	species  []FishingSpecies
	items    map[string]FarmItem // private, immutable, approved catalog snapshot
	progress FishingProgress
	phase    FishingPhase
	tick     int64
	clockSet bool
	attempt  fishingAttempt
}

func validFishingID(id string) bool {
	if len(id) == 0 || len(id) > 32 {
		return false
	}
	for i := range len(id) {
		b := id[i]
		if !(b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_' || b == '-') {
			return false
		}
	}
	return true
}

// newFishingAuthority is private to the canonical save adapter and pure
// domain tests, never a public action/renderer API. approvedItems may be absent or partial while catalog work is
// pending; an unmapped catch cannot be claimed. A supplied map must use
// configured species and distinct, valid existing FarmItems. The integration
// adapter must additionally approve the fish category/tag when that catalog
// exists; no production fish IDs are assigned by this draft.
func newFishingAuthority(owner *State, seed uint64, cfg FishingConfig, saved FishingProgress, approvedItems map[string]FarmItem) (*FishingAuthority, error) {
	if owner == nil {
		return nil, ErrFishingOwner
	}
	if len(cfg.Spots) == 0 || len(cfg.Spots) > 32 || len(cfg.Species) == 0 || len(cfg.Species) > 64 {
		return nil, ErrFishingConfig
	}
	f := &fishingSession{owner: owner, seed: seed, spots: make(map[string]FishingSpot, len(cfg.Spots)), species: slices.Clone(cfg.Species)}
	tags := make(map[string]bool)
	for _, spot := range cfg.Spots {
		if _, exists := f.spots[spot.ID]; exists || !validFishingSpot(spot) {
			return nil, ErrFishingConfig
		}
		spot.Targets = slices.Clone(spot.Targets)
		f.spots[spot.ID], tags[spot.Tag] = spot, true
	}
	slices.SortFunc(f.species, func(a, b FishingSpecies) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	ids := make(map[string]bool, len(f.species))
	covered := make(map[string]bool)
	for i, fish := range f.species {
		if !validFishingID(fish.ID) || ids[fish.ID] || len(fish.SpotTags) == 0 || len(fish.SpotTags) > len(tags) ||
			fish.Weight == 0 || fish.Weight > 100_000 || fish.RainBonus > 100_000 ||
			fish.FromMinute < 0 || fish.FromMinute >= 1440 || fish.UntilMinute < 0 || fish.UntilMinute > 1440 ||
			fish.FromMinute == fish.UntilMinute && fish.FromMinute != 0 {
			return nil, ErrFishingConfig
		}
		seen := make(map[string]bool)
		for _, tag := range fish.SpotTags {
			if !tags[tag] || seen[tag] {
				return nil, ErrFishingConfig
			}
			seen[tag], covered[tag] = true, true
		}
		f.species[i].SpotTags = slices.Clone(fish.SpotTags)
		ids[fish.ID] = true
	}
	if len(approvedItems) > len(ids) {
		return nil, ErrFishingConfig
	}
	f.items = make(map[string]FarmItem, len(approvedItems))
	used := make(map[FarmItem]bool, len(approvedItems))
	for species, item := range approvedItems {
		if !ids[species] || !item.Valid() || used[item] {
			return nil, ErrFishingConfig
		}
		f.items[species], used[item] = item, true
	}
	if len(tags) != len(covered) || len(saved.CooldownUntil) > len(f.spots) || len(saved.CooldownUntilUTC) > len(f.spots) || len(saved.Discovered) > len(ids) ||
		!saved.Rod && saved.CastSerial != 0 ||
		saved.CastSerial == 0 && (len(saved.CooldownUntil) != 0 || len(saved.CooldownUntilUTC) != 0 || len(saved.Discovered) != 0 || saved.Pending != nil) {
		return nil, ErrFishingConfig
	}
	for id, until := range saved.CooldownUntil {
		if _, ok := f.spots[id]; !ok || until <= 0 {
			return nil, ErrFishingConfig
		}
	}
	if owner.RealtimeRules == nil && len(saved.CooldownUntilUTC) != 0 || owner.RealtimeRules != nil && len(saved.CooldownUntil) != 0 {
		return nil, ErrFishingConfig
	}
	for id, until := range saved.CooldownUntilUTC {
		if _, ok := f.spots[id]; !ok || until <= 0 {
			return nil, ErrFishingConfig
		}
	}
	for id, earned := range saved.Discovered {
		if !ids[id] || !earned {
			return nil, ErrFishingConfig
		}
	}
	if p := saved.Pending; p != nil {
		spot, ok := f.spots[p.Spot]
		if p.CastID == 0 || p.CastID != saved.CastSerial || p.Quantity != 1 || !ok ||
			!f.speciesAt(p.Species, spot.Tag) || !saved.hasCooldownProof(owner, p.Spot) {
			return nil, ErrFishingConfig
		}
		f.phase = FishingPending
	}
	f.progress = copyFishingProgress(saved)
	return &FishingAuthority{session: FishingSession{fishingSession: f}}, nil
}

func copyFishingCatch(c *FishingCatch) *FishingCatch {
	if c == nil {
		return nil
	}
	v := *c
	return &v
}

func copyFishingProgress(p FishingProgress) FishingProgress {
	out := FishingProgress{
		Rod: p.Rod, CastSerial: p.CastSerial, Pending: copyFishingCatch(p.Pending),
		CooldownUntil: make(map[string]int, len(p.CooldownUntil)),
		Discovered:    make(map[string]bool, len(p.Discovered)),
	}
	if len(p.CooldownUntilUTC) > 0 {
		out.CooldownUntilUTC = make(map[string]int64, len(p.CooldownUntilUTC))
		for id, utc := range p.CooldownUntilUTC {
			out.CooldownUntilUTC[id] = utc
		}
	}
	for id, minute := range p.CooldownUntil {
		out.CooldownUntil[id] = minute
	}
	for id := range p.Discovered {
		out.Discovered[id] = true
	}
	return out
}

func (f *fishingSession) Progress() FishingProgress { return copyFishingProgress(f.progress) }

// Call only from the reviewed introductory interaction, never from loading
// or drawing. The rod is not a bag/stock item and does not occupy a hotbar ID.
func (f *fishingSession) UnlockRod() bool {
	if f.progress.Rod {
		return false
	}
	f.progress.Rod = true
	return true
}

func (f *fishingSession) speciesAt(id, tag string) bool {
	for _, fish := range f.species {
		if fish.ID == id {
			return slices.Contains(fish.SpotTags, tag)
		}
	}
	return false
}

func (fish FishingSpecies) weight(tag string, minute int, rainy bool) uint64 {
	if !slices.Contains(fish.SpotTags, tag) {
		return 0
	}
	minute %= 1440
	a, b := fish.FromMinute, fish.UntilMinute
	if a != b && (a < b && !(minute >= a && minute < b) || a > b && !(minute >= a || minute < b)) {
		return 0
	}
	n := uint64(fish.Weight)
	if rainy {
		n += uint64(fish.RainBonus)
	}
	return n
}

// Deterministic gameplay RNG, with independent cast/wait and species lanes.
func fishingWord(seed, serial, lane uint64) uint64 {
	z := seed + 0x9e3779b97f4a7c15*serial + 0xd1b54a32d192ed03*lane
	z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
	z = (z ^ z>>27) * 0x94d049bb133111eb
	return z ^ z>>31
}

func (f *fishingSession) choose(tag string, minute int, rainy bool, serial uint64) string {
	var total uint64
	for _, fish := range f.species {
		total += fish.weight(tag, minute, rainy)
	}
	if total == 0 {
		return ""
	}
	n := fishingWord(f.seed, serial, 2) % total
	for _, fish := range f.species {
		w := fish.weight(tag, minute, rainy)
		if n < w {
			return fish.ID
		}
		n -= w
	}
	return ""
}

// Cast checks actual River movement and time sources. The environmental
// species roll is frozen with the accepted cast, not rerun on hook or claim.
func (f *fishingSession) Cast(s *State, spotID string, target Cell, input FishingInput, mode FishingMode, tick int64) error {
	if s != f.owner {
		return ErrFishingOwner
	}
	if f.phase != FishingIdle {
		return ErrFishingBusy
	}
	if !f.progress.Rod {
		return ErrFishingNoRod
	}
	spot, ok := f.spots[spotID]
	if !ok || !slices.Contains(spot.Targets, target) || !fishingStance(s, spot, input.Facing, input.Blocked) || !fishingCastClear(s, spot, target) {
		return ErrFishingSpot
	}
	if mode > FishingEasy || tick < 0 || tick > math.MaxInt64-fishingMaxAttemptTicks ||
		f.clockSet && tick <= f.tick || s.Minutes < 0 || !s.fishingCooldownClockValid(spot) ||
		s.Phase < 0 || s.Phase >= len(weatherDuration) || f.progress.CastSerial == math.MaxUint64 {
		return ErrFishingClock
	}
	if f.progress.coolingDown(s, spotID) {
		return ErrFishingCooldown
	}
	serial := f.progress.CastSerial + 1
	fish := f.choose(spot.Tag, s.Minutes, s.weather().rain() > 0, serial)
	if fish == "" {
		return ErrFishingNoFish
	}
	wait := int64(2*fishingTPS) + int64(fishingWord(f.seed, serial, 1)%(3*fishingTPS+1))
	f.progress.CastSerial = serial
	f.phase, f.tick, f.clockSet = FishingWaiting, tick, true
	// Cast came from an action edge. Even if alias handling changes during
	// the cast, a held button at bite must not register as another press.
	f.attempt = fishingAttempt{spot: spot, target: target, species: fish, mode: mode, deadline: tick + wait, minute: s.Minutes, held: input.ActionDown}
	return nil
}

func (f *fishingSession) View() FishingView {
	a := &f.attempt
	v := FishingView{Phase: f.phase, Spot: a.spot.ID, Tick: f.tick, Deadline: a.deadline, ReelRound: a.round, ReelHits: a.hits,
		Pending: copyFishingCatch(f.progress.Pending)}
	if f.phase == FishingPending {
		v.Spot = v.Pending.Spot
	}
	if f.phase == FishingReeling {
		v.ReelTargetStart, v.ReelTargetEnd = f.reelTarget()
	}
	return v
}

func (f *fishingSession) reelTarget() (int64, int64) {
	a := &f.attempt
	start := a.deadline - fishingReelTicks
	if a.mode == FishingAssist {
		return start + fishingReelTicks/5, start + 4*fishingReelTicks/5
	}
	return start + fishingReelTicks/3, start + 2*fishingReelTicks/3
}

// Cancel drops only an unlanded attempt. Pending remains until a successful
// B0 claim or an explicitly confirmed release with the matching CastID.
func (f *fishingSession) Cancel() bool {
	if f.phase == FishingIdle || f.phase == FishingPending {
		return false
	}
	f.phase, f.attempt = FishingIdle, fishingAttempt{}
	return true
}

// Advance observes current key-down state on one fixed Update. Drawing,
// paused modals, and the OS clock do not call it. Duplicate update ticks
// cannot consume, add, or carry another action edge.
func (f *fishingSession) Advance(s *State, tick int64, input FishingInput) error {
	if s != f.owner {
		return ErrFishingOwner
	}
	if f.phase == FishingIdle || f.phase == FishingPending {
		return nil
	}
	a := &f.attempt
	if tick < f.tick || s.Minutes < a.minute {
		return ErrFishingClock
	}
	if tick == f.tick {
		return nil
	}
	// A distinct active tick is consumed even if the context now cancels
	// this attempt. A second route cannot start another cast on that tick.
	f.tick = tick
	if !fishingStance(s, a.spot, input.Facing, input.Blocked) {
		f.Cancel()
		return nil
	}
	a.minute = s.Minutes
	pressed := input.ActionDown && !a.held
	a.held = input.ActionDown
	for tick >= a.deadline {
		switch f.phase {
		case FishingWaiting:
			f.phase = FishingBite
			if a.mode == FishingAssist {
				a.deadline += 5 * fishingTPS / 2
			} else {
				a.deadline += 3 * fishingTPS / 2
			}
		case FishingBite:
			f.Cancel()
			return nil
		case FishingReeling:
			if a.round == 3 {
				f.Cancel()
				return nil
			}
			a.round++
			a.spent = false
			a.deadline += fishingReelTicks
		}
	}
	if !pressed {
		return nil
	}
	switch f.phase {
	case FishingBite:
		if a.mode == FishingEasy {
			return f.land(s)
		}
		f.phase, a.round, a.deadline = FishingReeling, 1, tick+fishingReelTicks
	case FishingReeling:
		if a.spent {
			return nil
		}
		a.spent = true
		lo, hi := f.reelTarget()
		if tick >= lo && tick < hi {
			a.hits++
			if a.hits == 2 {
				return f.land(s)
			}
		}
	}
	return nil
}

func (f *fishingSession) land(s *State) error {
	a := &f.attempt
	if !s.fishingCooldownClockValid(a.spot) || !fishingCastClear(s, a.spot, a.target) {
		f.Cancel()
		return ErrFishingSpot
	}
	f.progress.Pending = &FishingCatch{CastID: f.progress.CastSerial, Spot: a.spot.ID, Species: a.species, Quantity: 1}
	f.progress.setCooldown(s, a.spot)
	f.phase, f.attempt = FishingPending, fishingAttempt{}
	return nil
}

// Claim uses only the cloned catalog bound at authority construction.
// No mapping means no transfer. A full/stale/invalid bag leaves the exact
// pending catch intact. Event consumption and durable save are the caller's
// responsibility in this same serialized domain update.
func (f *fishingSession) Claim(s *State, castID uint64) (EconomyEvent, error) {
	if s != f.owner {
		return EconomyEvent{}, ErrFishingOwner
	}
	p := f.progress.Pending
	if p == nil || p.CastID != castID || f.phase != FishingPending {
		return EconomyEvent{}, ErrFishingStale
	}
	item, ok := f.items[p.Species]
	if !ok {
		return EconomyEvent{}, ErrFishingSpecies
	}
	ticket, err := s.PreviewEconomyTransaction(EconomyTransaction{
		Outputs: []ItemAmount{{Item: item, Quantity: p.Quantity}}, EventKind: EventFishCaught,
		SourceID: "fishing:" + p.Spot + ":" + strconv.FormatUint(p.CastID, 10),
	})
	if err != nil {
		return EconomyEvent{}, err
	}
	event, err := s.CommitEconomyTransaction(ticket)
	if err != nil {
		return EconomyEvent{}, err
	}
	f.progress.Discovered[p.Species] = true
	f.progress.Pending, f.phase = nil, FishingIdle
	return event, nil
}

func (f *fishingSession) Release(castID uint64, confirmed bool) bool {
	if !confirmed || f.phase != FishingPending || f.progress.Pending == nil || f.progress.Pending.CastID != castID {
		return false
	}
	f.progress.Pending, f.phase = nil, FishingIdle
	return true
}
