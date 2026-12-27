package river

import (
	"errors"
	"maps"
	"reflect"
	"slices"
)

// FishingSave is the optional member of the *same* saved State as the
// farm economy. Nil means a legacy/never-introduced farm. It is not a
// separate file. Only the State-owned adapter publishes this member;
// callers receive copies.
type FishingSave struct {
	Version  uint8           `json:"version"`
	Seed     uint64          `json:"seed"`
	Progress FishingProgress `json:"progress"`
}

const fishingSaveVersion = 1

var errFishingInputEdge = errors.New("fishing cast requires a fresh merged input edge")

func cloneFishingSave(saved *FishingSave) *FishingSave {
	if saved == nil {
		return nil
	}
	return &FishingSave{Version: saved.Version, Seed: saved.Seed, Progress: copyFishingProgress(saved.Progress)}
}

func fishingProgressEqual(a, b FishingProgress) bool {
	return a.Rod == b.Rod && a.CastSerial == b.CastSerial &&
		maps.Equal(a.CooldownUntil, b.CooldownUntil) && maps.Equal(a.CooldownUntilUTC, b.CooldownUntilUTC) && maps.Equal(a.Discovered, b.Discovered) &&
		(a.Pending == nil && b.Pending == nil || a.Pending != nil && b.Pending != nil && *a.Pending == *b.Pending)
}

// A save with no fishing member remains valid without invention of a seed.
// A present member was published only by the confirmed introduction, so it
// must contain a version, nonzero stable seed and the unlocked rod. Unknown
// spot/species, malformed pending or impossible future cooldowns fail closed.
func validateFishingSave(owner *State, saved *FishingSave, cfg FishingConfig, approvedItems map[string]FarmItem) error {
	if owner == nil {
		return ErrFishingOwner
	}
	if saved == nil {
		return nil
	}
	if saved.Version != fishingSaveVersion || saved.Seed == 0 || !saved.Progress.Rod || owner.Minutes < 0 {
		return ErrFishingConfig
	}
	for _, until := range saved.Progress.CooldownUntil {
		if until > owner.Minutes && until-owner.Minutes > 10 {
			return ErrFishingConfig
		}
	}
	if err := owner.validateRealtimeFishingCooldowns(saved.Progress); err != nil {
		return err
	}
	_, err := newFishingAuthority(owner, saved.Seed, cfg, saved.Progress, approvedItems)
	return err
}

func cloneFishingConfig(cfg FishingConfig) FishingConfig {
	out := FishingConfig{Spots: slices.Clone(cfg.Spots), Species: slices.Clone(cfg.Species)}
	for i := range out.Spots {
		out.Spots[i].Targets = slices.Clone(out.Spots[i].Targets)
	}
	for i := range out.Species {
		out.Species[i].SpotTags = slices.Clone(out.Species[i].SpotTags)
	}
	return out
}

// fishingLiveBinding is the private runtime field owned by each canonical
// State. Bind once to that State's actual FishingSave pointer slot, never a
// UI panel's copy. A binding cannot be repointed to a different owner or
// slot. Repeated binding aliases the private authority and preserves its
// approved catalog. Production has one State-owned field; pure tests can
// construct isolated bindings. No global registry is introduced.
type fishingLiveBinding struct{ live *fishingLive }

func (b *fishingLiveBinding) bind(owner *State, slot **FishingSave, cfg FishingConfig, approvedItems map[string]FarmItem) (*fishingLive, error) {
	if b == nil || owner == nil || slot == nil {
		return nil, ErrFishingOwner
	}
	if b.live != nil {
		f := b.live
		if owner != f.owner || slot != f.slot {
			return nil, ErrFishingOwner
		}
		if !reflect.DeepEqual(cfg, f.cfg) || !maps.Equal(approvedItems, f.items) {
			return nil, ErrFishingConfig
		}
		if err := f.check(owner); err != nil {
			return nil, err
		}
		return f, nil
	}
	// Domain loading accepts a partial map so no pending data needs to be
	// discarded. Live activation additionally requires every configured
	// species to have a unique approved item. The State production catalog
	// verifies fish category/tag before calling this seam; Egg/Milk in the
	// isolated tests are synthetic tokens only, not a production mapping.
	if len(approvedItems) != len(cfg.Species) {
		return nil, ErrFishingSpecies
	}
	f := &fishingLive{owner: owner, slot: slot, durable: *slot, cfg: cloneFishingConfig(cfg), items: maps.Clone(approvedItems)}
	if err := validateFishingSave(owner, f.durable, f.cfg, f.items); err != nil {
		return nil, err
	}
	if f.durable != nil {
		a, err := newFishingAuthority(owner, f.durable.Seed, f.cfg, f.durable.Progress, f.items)
		if err != nil {
			return nil, err
		}
		f.authority = a
	} else {
		// Validate the locked configuration now without retaining a runtime
		// authority or generating a live seed. The real one is constructed at
		// the committed introduction, and never replaced afterward.
		if _, err := newFishingAuthority(owner, 1, f.cfg, FishingProgress{}, f.items); err != nil {
			return nil, err
		}
	}
	b.live = f
	return f, nil
}

// Whole-State writer contract: nil means the staged member and all current
// State fields were atomically published by the existing observed writer.
// Production provides that writer and the one-shot random seed source; tests
// inject deterministic sources. Never call this seam from Draw or a replay.
type fishingIntroWriter func(*State) error
type fishingSeedFactory func() (uint64, error)

type fishingLive struct {
	owner     *State
	slot      **FishingSave
	durable   *FishingSave
	cfg       FishingConfig
	items     map[string]FarmItem
	authority *FishingAuthority
	// Candidate seed survives a failed intro write in this runtime. No
	// gameplay session is enabled by the failure; retry uses the same seed.
	introSeed  uint64
	staged     *FishingAuthority
	stagedSave *FishingSave
}

func fishingSaveMatches(saved *FishingSave, authority *FishingAuthority) bool {
	if authority == nil || authority.session.fishingSession == nil {
		return saved == nil
	}
	f := authority.session.fishingSession
	return saved != nil && saved.Version == fishingSaveVersion && saved.Seed == f.seed &&
		fishingProgressEqual(saved.Progress, f.progress)
}

func (f *fishingLive) check(owner *State) error {
	if f == nil || owner == nil || owner != f.owner || f.slot == nil {
		return ErrFishingOwner
	}
	if f.staged != nil {
		return ErrFishingBusy
	}
	if *f.slot != f.durable || !fishingSaveMatches(f.durable, f.authority) {
		return ErrFishingStale
	}
	return nil
}

// State.Validate uses this check. During the synchronous intro
// writer only the exact staged candidate is valid, never an arbitrary
// replacement or in-place edit. All gameplay commands remain blocked until
// the writer returns. Old saves still validate with no fishing member.
func (f *fishingLive) validateForSave(owner *State) error {
	if f == nil || owner == nil || owner != f.owner || f.slot == nil {
		return ErrFishingOwner
	}
	if f.staged != nil {
		if *f.slot != f.stagedSave || !fishingSaveMatches(*f.slot, f.staged) {
			return ErrFishingStale
		}
	} else if err := f.check(owner); err != nil {
		return err
	}
	return validateFishingSave(owner, *f.slot, f.cfg, f.items)
}

// confirmIntroduction is called only by an approved, location-checked,
// explicit interaction. The UI must say that receiving the free rod saves
// progress. A failed write restores the old absent member, never enables
// casting and does not roll a new seed on a subsequent confirmation. If a
// write outcome is uncertain, the existing observed revision/reload policy
// remains authoritative. A no-save QA fixture supplies a clearly separate
// synthetic writer; production must never pass a no-op writer for a live save.
func (f *fishingLive) confirmIntroduction(owner *State, confirmed bool, seed fishingSeedFactory, write fishingIntroWriter) (bool, error) {
	if err := f.check(owner); err != nil {
		return false, err
	}
	if !confirmed || f.authority != nil {
		return false, nil
	}
	if seed == nil || write == nil {
		return false, ErrFishingConfig
	}
	if f.introSeed == 0 {
		candidate, err := seed()
		if err != nil {
			return false, err
		}
		if candidate == 0 {
			return false, ErrFishingConfig
		}
		f.introSeed = candidate
	}
	a, err := newFishingAuthority(owner, f.introSeed, f.cfg, FishingProgress{}, f.items)
	if err != nil {
		return false, err
	}
	session, err := a.Session(owner)
	if err != nil || !session.UnlockRod() {
		return false, ErrFishingConfig
	}
	candidate := &FishingSave{Version: fishingSaveVersion, Seed: f.introSeed, Progress: session.Progress()}
	f.staged, f.stagedSave = a, candidate
	*f.slot = candidate
	committed := false
	defer func() {
		f.staged, f.stagedSave = nil, nil
		if !committed {
			*f.slot = f.durable
		}
	}()
	if err := f.validateForSave(owner); err != nil {
		return false, err
	}
	if err := write(owner); err != nil {
		return false, err
	}
	if *f.slot != candidate || !fishingSaveMatches(candidate, a) {
		return false, ErrFishingStale
	}
	f.authority, f.durable, f.introSeed = a, candidate, 0
	committed = true
	return true, nil
}

func (f *fishingLive) session(owner *State) (FishingSession, error) {
	if err := f.check(owner); err != nil {
		return FishingSession{}, err
	}
	if f.authority == nil {
		return FishingSession{}, ErrFishingNoRod
	}
	return f.authority.Session(owner)
}

// publishProgress is synchronous and non-fallible after a successful domain
// mutation. In particular there is no writer, UI callback, secondary journal
// or fallible operation between B0 claim, pending consumption, publication
// of the matching save member and returning the one event to the owner.
func (f *fishingLive) publishProgress(session FishingSession) {
	f.durable = &FishingSave{Version: fishingSaveVersion, Seed: session.seed, Progress: session.Progress()}
	*f.slot = f.durable
}

func (f *fishingLive) snapshot(owner *State) (*FishingSave, error) {
	if err := f.check(owner); err != nil {
		return nil, err
	}
	return cloneFishingSave(f.durable), nil
}

func (f *fishingLive) view(owner *State) (FishingView, error) {
	if err := f.check(owner); err != nil {
		return FishingView{}, err
	}
	if f.authority == nil {
		return FishingView{Phase: FishingIdle}, nil
	}
	return f.authority.session.View(), nil
}

func (f *fishingLive) cast(owner *State, spotID string, target Cell, in FishingInput, mode FishingMode, tick int64, fresh bool) error {
	session, err := f.session(owner)
	if err != nil {
		return err
	}
	if !fresh || !in.ActionDown {
		return errFishingInputEdge
	}
	if err := session.Cast(owner, spotID, target, in, mode, tick); err != nil {
		return err
	}
	f.publishProgress(session) // already-consumed serial is durable state
	return nil
}

func (f *fishingLive) advance(owner *State, tick int64, in FishingInput) error {
	session, err := f.session(owner)
	if err != nil {
		return err
	}
	before := session.phase
	err = session.Advance(owner, tick, in)
	if before != FishingPending && session.phase == FishingPending {
		f.publishProgress(session) // exact pending result + cooldown
	}
	return err
}

func (f *fishingLive) cancel(owner *State) (bool, error) {
	if err := f.check(owner); err != nil {
		return false, err
	}
	if f.authority == nil {
		return false, nil
	}
	// The cast serial was published at Cast. Cancel has no durable change
	// and must never clear the pending catch.
	return f.authority.session.Cancel(), nil
}

func (f *fishingLive) claim(owner *State, castID uint64) (EconomyEvent, error) {
	session, err := f.session(owner)
	if err != nil {
		return EconomyEvent{}, err
	}
	event, err := session.Claim(owner, castID)
	if err != nil {
		return EconomyEvent{}, err
	}
	f.publishProgress(session)
	return event, nil
}

func (f *fishingLive) release(owner *State, castID uint64, confirmed bool) (bool, error) {
	session, err := f.session(owner)
	if err != nil {
		return false, err
	}
	if !session.Release(castID, confirmed) {
		return false, nil
	}
	f.publishProgress(session)
	return true, nil
}
