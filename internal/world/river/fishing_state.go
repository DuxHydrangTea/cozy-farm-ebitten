package river

import (
	"cozyfarm.local/golang/internal/collection"
	"cozyfarm.local/golang/internal/world"
)

// Fishing is attached to the canonical River State, never the desktop panel
// or an independently saved scene. The public commands below are the only
// production entry into its single State-owned private runtime. The domain constructor
// is package-private and cannot be invoked by desktop UI.

const (
	FishingLakePier    = "lake-pier"
	FishingTownPond    = "town-pond"
	FishingRiverBridge = "river-bridge"
)

// Provisional P3.1 tuning for the first five-minute balance measurement. Only
// the coordinator-audited physical stances are registered. The three species
// are stable logical keys, weights 70/25/5, with half-open local-hour windows
// and rain bonuses. Travel/time/weather affect the accepted roll, not a UI
// frame. Do not silently change established keys or IDs on a later catalog.
func liveFishingConfig() FishingConfig {
	return FishingConfig{
		Spots: []FishingSpot{
			{ID: FishingLakePier, Tag: "lake", Site: FishingFarm, Stance: At(94, 145), Facing: FishNorth, Targets: []Cell{At(93, 145)}, CooldownMinutes: 7},
			{ID: FishingTownPond, Tag: "pond", Site: FishingTown, Stance: At(32, 119), Facing: FishNorth, Targets: []Cell{At(31, 119)}, CooldownMinutes: 7},
			{ID: FishingRiverBridge, Tag: "river", Site: FishingFarm, Stance: At(55, 170), Facing: FishNorth, Targets: []Cell{At(54, 170)}, CooldownMinutes: 7},
		},
		Species: []FishingSpecies{
			{ID: "common", SpotTags: []string{"lake", "pond", "river"}, Weight: 70},
			{ID: "river", SpotTags: []string{"river"}, Weight: 25, RainBonus: 5, FromMinute: 6 * 60, UntilMinute: 22 * 60},
			{ID: "rare", SpotTags: []string{"lake", "pond", "river"}, Weight: 5, RainBonus: 5, FromMinute: 12 * 60, UntilMinute: 22 * 60},
		},
	}
}

// FishingSpots returns a fresh detached list for guide/wayfinding and HUD.
// It does not promise a currently unobstructed ray or the player's reach.
func FishingSpots() []FishingSpot { return liveFishingConfig().Spots }

// FishingItemForSpecies is a read-only display lookup, never a caller-chosen
// reward resolver. Claim always uses the cloned approved map bound to State.
func FishingItemForSpecies(key string) (FarmItem, bool) {
	switch key {
	case "common":
		return CommonFishItem, true
	case "river":
		return RiverFishItem, true
	case "rare":
		return RareFishItem, true
	}
	return FarmItemCount, false
}

func liveFishingItems(cfg FishingConfig) (map[string]FarmItem, error) {
	items := make(map[string]FarmItem, len(cfg.Species))
	used := make(map[FarmItem]bool, len(cfg.Species))
	for _, fish := range cfg.Species {
		item, ok := FishingItemForSpecies(fish.ID)
		info, valid := FarmItemInfo(item)
		if !ok || !valid || used[item] || info.Category != CategoryFish || !info.Sellable || info.IconKey != "fish."+fish.ID {
			return nil, ErrFishingSpecies
		}
		items[fish.ID], used[item] = item, true
	}
	return items, nil
}

func (s *State) newFishingBinding() (*fishingLive, error) {
	cfg := liveFishingConfig()
	items, err := liveFishingItems(cfg)
	if err != nil {
		return nil, err
	}
	return s.fishingRuntime.bind(s, &s.Fishing, cfg, items)
}

// validateFishingState checks legacy absence without constructing an
// authority. A live binding checks both pointer and progress identity,
// including the exact staged intro during the synchronous atomic writer.
// An unbound present payload can only be activated by successful load
// validation on the newly decoded State, not by a panel or a renderer.
func (s *State) validateFishingState(loading bool) error {
	if f := s.fishingRuntime.live; f != nil {
		return f.validateForSave(s)
	}
	if s.Fishing == nil {
		return nil
	}
	if !loading {
		return ErrFishingStale // nonempty payload must have its own canonical binding
	}
	cfg := liveFishingConfig()
	items, err := liveFishingItems(cfg)
	if err != nil {
		return err
	}
	return validateFishingSave(s, s.Fishing, cfg, items)
}

func (s *State) bindLoadedFishing() error {
	if s.Fishing == nil || s.fishingRuntime.live != nil {
		return nil
	}
	_, err := s.newFishingBinding()
	return err
}

// fishingBound must not silently rebuild from another snapshot. A decoded
// State receives its one binding after ValidateLoaded. The only other
// construction site is a location-checked introduction with no prior data.
func (s *State) fishingBound() (*fishingLive, error) {
	if s == nil {
		return nil, ErrFishingOwner
	}
	if f := s.fishingRuntime.live; f != nil {
		if err := f.check(s); err != nil {
			return nil, err
		}
		return f, nil
	}
	if s.Fishing != nil {
		return nil, ErrFishingStale
	}
	return nil, nil
}

// FishingStatus returns the detached view and whether the rod is committed.
// It never constructs a session, generates randomness, mutates State, or
// advances time; it can be used by Draw. Legacy farms report locked/Idle.
func (s *State) FishingStatus() (FishingView, bool, error) {
	f, err := s.fishingBound()
	if err != nil {
		return FishingView{}, false, err
	}
	if f == nil {
		return FishingView{Phase: FishingIdle}, false, nil
	}
	v, err := f.view(s)
	return v, f.durable != nil && err == nil, err
}

func (s *State) FishingSnapshot() (*FishingSave, error) {
	f, err := s.fishingBound()
	if err != nil || f == nil {
		return nil, err
	}
	return f.snapshot(s)
}

// FishingSpotAt requires the actual current scene, facing, physical dry sole
// and center-to-water ray. It is not a generic blue-tile interaction.
func (s *State) FishingSpotAt(facing FishingFacing) (FishingSpot, bool) {
	if s == nil {
		return FishingSpot{}, false
	}
	return s.FishingSpotAtPosition(s.Player, facing)
}

// FishingSpotAtPosition is the read-only geometry query for explicit feet in
// the current scene; it never changes the persisted player or fishing binding.
func (s *State) FishingSpotAtPosition(position world.Vec, facing FishingFacing) (FishingSpot, bool) {
	if s == nil || s.InInterior() {
		return FishingSpot{}, false
	}
	for _, spot := range FishingSpots() {
		if !validFishingSpot(spot) || !fishingStanceAt(s, position, spot, facing, false) {
			continue
		}
		if fishingCastClearAt(s, position, spot, spot.Targets[0]) {
			return spot, true
		}
	}
	return FishingSpot{}, false
}

// FishingCanIntroduce: the free rod is introduced only at the reviewed
// residential pond's dry south bank, looking north over the water. It has
// no effect on ambient resident conversation or the merchant/travel paths.
func (s *State) FishingCanIntroduce(in FishingInput) bool {
	if s == nil || in.Blocked || s.Fishing != nil {
		return false
	}
	if _, err := s.fishingBound(); err != nil {
		return false
	}
	spot, ok := s.FishingSpotAt(in.Facing)
	return ok && spot.ID == FishingTownPond
}

// FishingIntroduce stages the optional member in the same canonical State
// that the existing observed writer serializes. The writer must complete
// the whole-State atomic publish before returning nil. A failed write
// restores the locked state and retains this attempt's seed privately for
// retry. The caller must explicitly tell the player this introduction saves
// progress; no hidden intro from Draw, loading, E/X, or approach.
// A no-save QA fixture is an explicitly separate deterministic path.
func (s *State) FishingIntroduce(confirmed bool, in FishingInput, seed func() (uint64, error), write func(*State) error) (bool, error) {
	f, err := s.fishingBound()
	if err != nil {
		return false, err
	}
	if !confirmed || f != nil && f.durable != nil {
		return false, nil
	}
	if !s.FishingCanIntroduce(in) {
		return false, ErrFishingSpot
	}
	if f == nil {
		f, err = s.newFishingBinding()
		if err != nil {
			return false, err
		}
	}
	return f.confirmIntroduction(s, true, seed, write)
}

func (s *State) fishingReady() (*fishingLive, error) {
	f, err := s.fishingBound()
	if err != nil {
		return nil, err
	}
	if f == nil || f.durable == nil {
		return nil, ErrFishingNoRod
	}
	return f, nil
}

// FishingCast consumes a single fresh merged down-edge, using the dedicated
// 60 Hz active simulation counter. The caller disarms on UI/focus/tool
// transitions before forwarding any input. Successful cast serials and
// landed results write through to the canonical payload immediately.
func (s *State) FishingCast(spotID string, target Cell, in FishingInput, mode FishingMode, tick int64, fresh bool) error {
	f, err := s.fishingReady()
	if err != nil {
		return err
	}
	return f.cast(s, spotID, target, in, mode, tick, fresh)
}

func (s *State) FishingAdvance(tick int64, in FishingInput) error {
	f, err := s.fishingReady()
	if err != nil {
		return err
	}
	return f.advance(s, tick, in)
}

func (s *State) FishingCancel() (bool, error) {
	f, err := s.fishingBound()
	if err != nil || f == nil {
		return false, err
	}
	return f.cancel(s)
}

// FishingClaim is the only live grant command. The returned B0 event is
// available for ordinary event consumers only after the persisted member no
// longer contains the pending catch. The owner handles save at its existing
// observed whole-State boundary; no second grant journal is added.
func (s *State) FishingClaim(castID uint64) (EconomyEvent, error) {
	f, err := s.fishingReady()
	if err != nil {
		return EconomyEvent{}, err
	}
	session, err := f.session(s)
	if err != nil {
		return EconomyEvent{}, err
	}
	v := session.View()
	if v.Pending == nil || v.Pending.CastID != castID || v.Phase != FishingPending {
		return EconomyEvent{}, ErrFishingStale
	}
	item, ok := f.items[v.Pending.Species]
	if !ok {
		return EconomyEvent{}, ErrFishingSpecies
	}
	next, err := s.planCollectionAcquisition(collection.Fishing, []ItemAmount{{item, v.Pending.Quantity}})
	if err != nil {
		return EconomyEvent{}, err
	}
	event, err := f.claim(s, castID)
	if err != nil {
		return EconomyEvent{}, err
	}
	s.installCollection(next)
	s.AwardXP(XPFor(XPFish, 0))
	return event, nil
}

func (s *State) FishingRelease(castID uint64, confirmed bool) (bool, error) {
	f, err := s.fishingReady()
	if err != nil {
		return false, err
	}
	return f.release(s, castID, confirmed)
}
