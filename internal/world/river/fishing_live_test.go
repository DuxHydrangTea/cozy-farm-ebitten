package river

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"testing"
)

// These lower-level binding fault-injection tests use a disposable envelope
// independent of the production State field. They exercise actual B0 and
// adapter invariants; the production observed writer and State field are
// tested separately in fishing_state_test.go and internal/save.
type fishingLiveFixtureSave struct {
	World   *State       `json:"world"`
	Fishing *FishingSave `json:"fishing,omitempty"`
}

func fishingLiveBytes(t *testing.T, w fishingLiveFixtureSave) []byte {
	t.Helper()
	b, err := json.Marshal(w)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func fishingLiveLoad(t *testing.T, b []byte) fishingLiveFixtureSave {
	t.Helper()
	var out fishingLiveFixtureSave
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if err := out.World.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	return out
}

func fishingLiveBind(t *testing.T, binding *fishingLiveBinding, saved *fishingLiveFixtureSave, cfg FishingConfig, items map[string]FarmItem) *fishingLive {
	t.Helper()
	f, err := binding.bind(saved.World, &saved.Fishing, cfg, items)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func fishingLiveView(t *testing.T, f *fishingLive, s *State) FishingView {
	t.Helper()
	v, err := f.view(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func fishingLiveIntro(t *testing.T, f *fishingLive, saved fishingLiveFixtureSave) {
	t.Helper()
	if changed, err := f.confirmIntroduction(saved.World, true, func() (uint64, error) { return 1234, nil }, func(s *State) error {
		return f.validateForSave(s)
	}); err != nil || !changed {
		t.Fatal("synthetic intro failed", changed, err)
	}
}

func fishingLiveCatch(t *testing.T, f *fishingLive, s *State, spot FishingSpot, target Cell, tick int64) FishingCatch {
	t.Helper()
	in := FishingInput{Facing: spot.Facing, ActionDown: true}
	if err := f.cast(s, spot.ID, target, in, FishingEasy, tick, true); err != nil {
		t.Fatal(err)
	}
	wait := fishingLiveView(t, f, s).Deadline
	if err := f.advance(s, tick+1, FishingInput{Facing: spot.Facing}); err != nil {
		t.Fatal(err)
	}
	if err := f.advance(s, wait, in); err != nil {
		t.Fatal(err)
	}
	pending := fishingLiveView(t, f, s).Pending
	if pending == nil {
		t.Fatal("catch did not land")
	}
	return *pending
}

func TestFishingLiveIntroFailedWriterNeverEnablesCastAndRetriesSameSeed(t *testing.T) {
	cfg, spot, target := fishingFixture()
	items := fishingFixtureItems(cfg)
	w := fishingLiveFixtureSave{World: New()}
	w.World.Player = spot.Stance.Center()
	var binding fishingLiveBinding
	f := fishingLiveBind(t, &binding, &w, cfg, items)
	before := fishingLiveBytes(t, w)
	if bytes.Contains(before, []byte(`"fishing":`)) || f.validateForSave(w.World) != nil {
		t.Fatal("absent legacy payload was invented")
	}
	if snap, err := f.snapshot(w.World); snap != nil || err != nil || fishingLiveView(t, f, w.World).Phase != FishingIdle {
		t.Fatal("legacy farm already has a live rod", snap, err)
	}
	seedCalls, saveCalls := 0, 0
	seed := func() (uint64, error) { seedCalls++; return 0xabc123 + uint64(seedCalls), nil }
	locked := FishingInput{Facing: spot.Facing, ActionDown: true}
	if changed, err := f.confirmIntroduction(w.World, false, seed, func(*State) error { saveCalls++; return nil }); changed || err != nil || seedCalls != 0 || saveCalls != 0 {
		t.Fatal("unconfirmed intro had side effects", changed, err)
	}
	fail := errors.New("synthetic observed writer failed")
	var stagedBytes []byte
	writer := func(owner *State) error {
		saveCalls++
		if owner != w.World || w.Fishing == nil || w.Fishing.Seed != 0xabc124 || !w.Fishing.Progress.Rod || f.validateForSave(owner) != nil {
			t.Fatal("writer did not see exact whole-payload introduction candidate")
		}
		if err := f.cast(owner, spot.ID, target, locked, FishingEasy, 0, true); !errors.Is(err, ErrFishingBusy) {
			t.Fatal("writer reentered live gameplay", err)
		}
		if event, err := f.claim(owner, 1); !errors.Is(err, ErrFishingBusy) || !reflect.DeepEqual(event, EconomyEvent{}) {
			t.Fatal("stage emitted event", event, err)
		}
		if _, err := f.snapshot(owner); !errors.Is(err, ErrFishingBusy) {
			t.Fatal("staged rod exposed to gameplay", err)
		}
		stagedBytes = fishingLiveBytes(t, w)
		if saveCalls == 1 {
			return fail
		}
		return nil
	}
	if changed, err := f.confirmIntroduction(w.World, true, seed, writer); changed || !errors.Is(err, fail) || w.Fishing != nil || !bytes.Equal(before, fishingLiveBytes(t, w)) {
		t.Fatal("failed writer changed durable state", changed, err)
	}
	if err := f.cast(w.World, spot.ID, target, locked, FishingEasy, 0, true); !errors.Is(err, ErrFishingNoRod) || f.authority != nil {
		t.Fatal("writer failure enabled casting", err)
	}
	if changed, err := f.confirmIntroduction(w.World, true, seed, writer); !changed || err != nil || seedCalls != 1 || saveCalls != 2 || w.Fishing.Seed != 0xabc124 {
		t.Fatal("retry rerolled seed or did not unlock", changed, err, seedCalls, saveCalls)
	}
	if changed, err := f.confirmIntroduction(w.World, true, seed, writer); changed || err != nil || seedCalls != 1 || saveCalls != 2 {
		t.Fatal("intro is not one-time", changed, err)
	}
	if w.World.Economy.TransactionSeq != 0 || !maps.Equal(w.World.Economy.Bag, New().Economy.Bag) {
		t.Fatal("free rod mutated economy")
	}
	loaded := fishingLiveLoad(t, stagedBytes)
	var newBinding fishingLiveBinding
	g := fishingLiveBind(t, &newBinding, &loaded, cfg, items)
	if loaded.Fishing.Seed != w.Fishing.Seed || !loaded.Fishing.Progress.Rod || g.authority == f.authority {
		t.Fatal("loaded owner did not get a distinct canonical authority and stable seed")
	}
	if changed, err := g.confirmIntroduction(loaded.World, true, seed, writer); changed || err != nil || seedCalls != 1 || saveCalls != 2 {
		t.Fatal("load repeated intro", changed, err)
	}
	if err := g.cast(loaded.World, spot.ID, target, locked, FishingEasy, 0, true); err != nil || loaded.Fishing.Progress.CastSerial != 1 {
		t.Fatal("restored committed intro was not playable", err)
	}
}

func TestFishingLiveIntroGenerationFailureAndTamperFailClosed(t *testing.T) {
	cfg, spot, target := fishingFixture()
	w := fishingLiveFixtureSave{World: New()}
	w.World.Player = spot.Stance.Center()
	var binding fishingLiveBinding
	f := fishingLiveBind(t, &binding, &w, cfg, fishingFixtureItems(cfg))
	called := 0
	writer := func(*State) error { called++; return nil }
	fail := errors.New("seed unavailable")
	for _, test := range []struct {
		seed fishingSeedFactory
		want error
	}{
		{func() (uint64, error) { return 0, fail }, fail},
		{func() (uint64, error) { return 0, nil }, ErrFishingConfig},
	} {
		if changed, err := f.confirmIntroduction(w.World, true, test.seed, writer); changed || !errors.Is(err, test.want) || called != 0 || w.Fishing != nil {
			t.Fatal("invalid seed staged introduction", changed, err)
		}
	}
	seedCalls := 0
	seed := func() (uint64, error) { seedCalls++; return uint64(444 + seedCalls), nil }
	if changed, err := f.confirmIntroduction(w.World, true, seed, func(owner *State) error {
		w.Fishing = cloneFishingSave(w.Fishing)
		if err := f.validateForSave(owner); !errors.Is(err, ErrFishingStale) {
			t.Fatal("staged payload identity replacement accepted", err)
		}
		return nil
	}); changed || !errors.Is(err, ErrFishingStale) || w.Fishing != nil || seedCalls != 1 {
		t.Fatal("tampered writer unlocked", changed, err)
	}
	if err := f.cast(w.World, spot.ID, target, FishingInput{Facing: spot.Facing, ActionDown: true}, FishingEasy, 0, true); !errors.Is(err, ErrFishingNoRod) {
		t.Fatal("tampered introduction enabled cast", err)
	}
	if changed, err := f.confirmIntroduction(w.World, true, seed, writer); !changed || err != nil || seedCalls != 1 || w.Fishing.Seed != 445 || called != 1 {
		t.Fatal("retry of same introduction changed seed", changed, err)
	}
}

func TestFishingLivePendingFullBagReloadOneClaimAcrossCanonicalAliases(t *testing.T) {
	for _, matchingRoom := range []bool{false, true} {
		name := "free-whole-slot"
		if matchingRoom {
			name = "matching-stack-room-with-full-slots"
		}
		t.Run(name, func(t *testing.T) {
			cfg, spot, target := fishingFixture()
			cfg.Species = cfg.Species[:1]
			items := fishingFixtureItems(cfg)
			item := items[cfg.Species[0].ID]
			w := fishingLiveFixtureSave{World: New()}
			w.World.Player = spot.Stance.Center()
			var binding fishingLiveBinding
			f := fishingLiveBind(t, &binding, &w, cfg, items)
			fishingLiveIntro(t, f, w)
			pending := fishingLiveCatch(t, f, w.World, spot, target, 0)
			if w.Fishing.Progress.Pending == nil || *w.Fishing.Progress.Pending != pending || w.World.Economy.TransactionSeq != 0 {
				t.Fatal("landing was not the same pending member or emitted event")
			}
			if matchingRoom {
				w.World.Economy.Bag = map[FarmItem]int{StoneItem: 35 * StackLimit, item: StackLimit}
			} else {
				w.World.Economy.Bag = map[FarmItem]int{StoneItem: BagSlots * StackLimit}
			}
			before := fishingLiveBytes(t, w)
			oldPtr := w.Fishing
			if event, err := f.claim(w.World, pending.CastID); !errors.Is(err, ErrEconomyCapacity) || !reflect.DeepEqual(event, EconomyEvent{}) || w.Fishing != oldPtr || !bytes.Equal(before, fishingLiveBytes(t, w)) {
				t.Fatal("full bag lost pending or emitted event", event, err)
			}
			if changed, err := f.cancel(w.World); changed || err != nil {
				t.Fatal("cancel discarded pending", changed, err)
			}
			if changed, err := f.release(w.World, pending.CastID, false); changed || err != nil || !bytes.Equal(before, fishingLiveBytes(t, w)) {
				t.Fatal("unconfirmed release changed pending", changed, err)
			}
			if err := f.validateForSave(w.World); err != nil {
				t.Fatal(err)
			}
			loaded := fishingLiveLoad(t, before)
			var loadedBinding fishingLiveBinding
			g := fishingLiveBind(t, &loadedBinding, &loaded, cfg, items)
			aliasBinding := loadedBinding
			alias := fishingLiveBind(t, &aliasBinding, &loaded, cfg, items)
			if g != alias || *fishingLiveView(t, alias, loaded.World).Pending != pending || loaded.Fishing.Seed != w.Fishing.Seed || loaded.World.Economy.TransactionSeq != 0 {
				t.Fatal("reopen or handle copy forked/changed pending")
			}
			if _, err := loadedBinding.bind(w.World, &w.Fishing, cfg, items); !errors.Is(err, ErrFishingOwner) {
				t.Fatal("binding allowed foreign owner", err)
			}
			otherSlot := cloneFishingSave(loaded.Fishing)
			if _, err := loadedBinding.bind(loaded.World, &otherSlot, cfg, items); !errors.Is(err, ErrFishingOwner) {
				t.Fatal("binding accepted foreign slot", err)
			}
			if changed, err := g.release(w.World, pending.CastID, true); changed || !errors.Is(err, ErrFishingOwner) {
				t.Fatal("foreign owner released catch", changed, err)
			}
			if matchingRoom {
				loaded.World.Economy.Bag[item]--
				if usedSlots(loaded.World.Economy.Bag) != BagSlots {
					t.Fatal("fixture did not keep all slots occupied")
				}
			} else {
				loaded.World.Economy.Bag[StoneItem] -= StackLimit
			}
			qty := loaded.World.BagQty(item)
			coins := loaded.World.Coins
			oldPending := cloneFishingSave(loaded.Fishing)
			event, err := alias.claim(loaded.World, pending.CastID)
			if err != nil || event.Sequence != 1 || event.Transaction.EventKind != EventFishCaught || event.Transaction.SourceID != "fishing:test-pier:1" ||
				!reflect.DeepEqual(event.Transaction.Outputs, []ItemAmount{{Item: item, Quantity: 1}}) || loaded.World.BagQty(item) != qty+1 || loaded.World.Coins != coins ||
				loaded.Fishing.Progress.Pending != nil || !loaded.Fishing.Progress.Discovered[pending.Species] || loaded.World.Economy.TransactionSeq != 1 || g.validateForSave(loaded.World) != nil {
				t.Fatalf("B0 grant and pending consumption did not share the new payload: %+v, %v", event, err)
			}
			after := fishingLiveBytes(t, loaded)
			current := loaded.Fishing
			for _, caller := range []*fishingLive{g, alias} {
				if event, err := caller.claim(loaded.World, pending.CastID); !errors.Is(err, ErrFishingStale) || !reflect.DeepEqual(event, EconomyEvent{}) || !bytes.Equal(after, fishingLiveBytes(t, loaded)) {
					t.Fatal("duplicate grant through alias", event, err)
				}
			}
			// Replacing even a structurally valid payload with an earlier copy
			// cannot reconstruct the authority on the current State or save it.
			loaded.Fishing = oldPending
			if _, err := loadedBinding.bind(loaded.World, &loaded.Fishing, cfg, items); !errors.Is(err, ErrFishingStale) || !errors.Is(g.validateForSave(loaded.World), ErrFishingStale) {
				t.Fatal("stale payload replacement was accepted", err)
			}
			if event, err := g.claim(loaded.World, pending.CastID); !errors.Is(err, ErrFishingStale) || !reflect.DeepEqual(event, EconomyEvent{}) || loaded.World.BagQty(item) != qty+1 {
				t.Fatal("stale payload duplicated claim", event, err)
			}
			loaded.Fishing = current
			// In-place edits are also detected; detached observations are safe.
			current.Progress.CastSerial++
			if err := g.validateForSave(loaded.World); !errors.Is(err, ErrFishingStale) {
				t.Fatal("in-place durable edit not detected", err)
			}
			current.Progress.CastSerial--
			if snap, err := g.snapshot(loaded.World); err != nil {
				t.Fatal(err)
			} else {
				snap.Seed++
				snap.Progress.Discovered[pending.Species] = false
			}
			if !bytes.Equal(after, fishingLiveBytes(t, loaded)) {
				t.Fatal("detached view changed canonical bytes")
			}
			reopened := fishingLiveLoad(t, after)
			var finalBinding fishingLiveBinding
			h := fishingLiveBind(t, &finalBinding, &reopened, cfg, items)
			if event, err := h.claim(reopened.World, pending.CastID); !errors.Is(err, ErrFishingStale) || !reflect.DeepEqual(event, EconomyEvent{}) || reopened.World.BagQty(item) != qty+1 || reopened.World.Economy.TransactionSeq != 1 {
				t.Fatal("reload after committed claim replayed reward", event, err)
			}
		})
	}
}

func TestFishingLiveActiveSerialSaveCancelReleaseAndOwnerTravel(t *testing.T) {
	cfg, spot, target := fishingFixture()
	items := fishingFixtureItems(cfg)
	w := fishingLiveFixtureSave{World: New()}
	w.World.Player = spot.Stance.Center()
	var binding fishingLiveBinding
	f := fishingLiveBind(t, &binding, &w, cfg, items)
	fishingLiveIntro(t, f, w)
	in := FishingInput{Facing: spot.Facing, ActionDown: true}
	before := fishingLiveBytes(t, w)
	if err := f.cast(w.World, spot.ID, target, in, FishingEasy, 0, false); !errors.Is(err, errFishingInputEdge) || !bytes.Equal(before, fishingLiveBytes(t, w)) {
		t.Fatal("held input consumed cast sequence", err)
	}
	if err := f.cast(w.World, spot.ID, target, in, FishingEasy, 0, true); err != nil || w.Fishing.Progress.CastSerial != 1 {
		t.Fatal("cast serial not published synchronously", err)
	}
	if err := f.advance(w.World, fishingLiveView(t, f, w.World).Deadline, in); err != nil || fishingLiveView(t, f, w.World).Phase != FishingBite || w.Fishing.Progress.Pending != nil {
		t.Fatal("held cast counted as fresh hook", err)
	}
	activeSave := fishingLiveBytes(t, w)
	if changed, err := f.cancel(w.World); !changed || err != nil || !bytes.Equal(activeSave, fishingLiveBytes(t, w)) {
		t.Fatal("cancel changed durable cast serial", changed, err)
	}
	loaded := fishingLiveLoad(t, activeSave)
	var nextBinding fishingLiveBinding
	g := fishingLiveBind(t, &nextBinding, &loaded, cfg, items)
	if fishingLiveView(t, g, loaded.World).Phase != FishingIdle || loaded.Fishing.Progress.CastSerial != 1 || loaded.Fishing.Progress.Pending != nil {
		t.Fatal("active attempt was replayed on load")
	}
	pending := fishingLiveCatch(t, g, loaded.World, spot, target, 0)
	if pending.CastID != 2 || loaded.Fishing.Progress.CastSerial != 2 {
		t.Fatal("canceled cast ID reused")
	}
	// Walk to the actual town portal and travel in-place: no new authority
	// and no pending loss when the zone-version changes from 1 to 2.
	walkFishingFarmTo(t, loaded.World, FarmTownGate())
	if !loaded.World.TryTravel() || loaded.World.Version != 2 || !loaded.World.InTown() || *fishingLiveView(t, g, loaded.World).Pending != pending {
		t.Fatal("real town travel lost pending or ownership")
	}
	townSaved := fishingLiveBytes(t, loaded)
	town := fishingLiveLoad(t, townSaved)
	var townBinding fishingLiveBinding
	h := fishingLiveBind(t, &townBinding, &town, cfg, items)
	if !town.World.InTown() || *fishingLiveView(t, h, town.World).Pending != pending {
		t.Fatal("town save changed pending")
	}
	walkTownTo(t, town.World, TownExit())
	if !town.World.TryTravel() || town.World.Version != 1 || town.World.InTown() || *fishingLiveView(t, h, town.World).Pending != pending {
		t.Fatal("return travel changed pending")
	}
	unchanged := fishingLiveBytes(t, town)
	if changed, err := h.release(town.World, pending.CastID+1, true); changed || err != nil || !bytes.Equal(unchanged, fishingLiveBytes(t, town)) {
		t.Fatal("stale release changed pending", changed, err)
	}
	if changed, err := h.release(town.World, pending.CastID, false); changed || err != nil || !bytes.Equal(unchanged, fishingLiveBytes(t, town)) {
		t.Fatal("unconfirmed release changed pending", changed, err)
	}
	bag := maps.Clone(town.World.Economy.Bag)
	cooldown := town.Fishing.Progress.CooldownUntil[spot.ID]
	if changed, err := h.release(town.World, pending.CastID, true); !changed || err != nil || town.Fishing.Progress.Pending != nil || town.Fishing.Progress.CooldownUntil[spot.ID] != cooldown || town.World.Economy.TransactionSeq != 0 || !maps.Equal(bag, town.World.Economy.Bag) {
		t.Fatal("explicit release wrong payload/economy", changed, err)
	}
	if event, err := h.claim(town.World, pending.CastID); !errors.Is(err, ErrFishingStale) || !reflect.DeepEqual(event, EconomyEvent{}) {
		t.Fatal("released fish could be claimed", event, err)
	}
}

func TestFishingLiveRejectsMalformedPayloadAndCatalogWithoutReset(t *testing.T) {
	cfg, spot, _ := fishingFixture()
	s := New()
	items := fishingFixtureItems(cfg)
	good := &FishingSave{Version: fishingSaveVersion, Seed: 1234, Progress: FishingProgress{Rod: true, CastSerial: 1,
		CooldownUntil: map[string]int{spot.ID: s.Minutes + spot.CooldownMinutes}, Pending: &FishingCatch{CastID: 1, Spot: spot.ID, Species: cfg.Species[0].ID, Quantity: 1}}}
	if err := validateFishingSave(s, good, cfg, items); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*FishingSave){
		"version": func(v *FishingSave) { v.Version++ }, "seed": func(v *FishingSave) { v.Seed = 0 },
		"rod": func(v *FishingSave) { v.Progress.Rod = false }, "quantity": func(v *FishingSave) { v.Progress.Pending.Quantity++ },
		"cast-id": func(v *FishingSave) { v.Progress.Pending.CastID++ }, "species": func(v *FishingSave) { v.Progress.Pending.Species = "unknown" },
		"spot": func(v *FishingSave) { v.Progress.Pending.Spot = "unknown" }, "cooldown": func(v *FishingSave) { v.Progress.CooldownUntil[spot.ID] = s.Minutes + 11 },
	} {
		t.Run(name, func(t *testing.T) {
			v := cloneFishingSave(good)
			mutate(v)
			w := fishingLiveFixtureSave{World: s, Fishing: v}
			before := fishingLiveBytes(t, w)
			var binding fishingLiveBinding
			if live, err := binding.bind(s, &w.Fishing, cfg, items); live != nil || !errors.Is(err, ErrFishingConfig) || w.Fishing != v || binding.live != nil || !bytes.Equal(before, fishingLiveBytes(t, w)) {
				t.Fatal("malformed pending reset or enabled gameplay", err)
			}
		})
	}
	for name, wrong := range map[string]map[string]FarmItem{
		"missing":   {cfg.Species[0].ID: EggItem},
		"duplicate": {cfg.Species[0].ID: EggItem, cfg.Species[1].ID: EggItem},
		"unknown":   {cfg.Species[0].ID: EggItem, "unknown": MilkItem},
		"invalid":   {cfg.Species[0].ID: EggItem, cfg.Species[1].ID: FarmItemCount},
	} {
		t.Run(name, func(t *testing.T) {
			w := fishingLiveFixtureSave{World: s, Fishing: cloneFishingSave(good)}
			before := fishingLiveBytes(t, w)
			var binding fishingLiveBinding
			if live, err := binding.bind(s, &w.Fishing, cfg, wrong); live != nil || err == nil || !bytes.Equal(before, fishingLiveBytes(t, w)) || binding.live != nil || s.Economy.TransactionSeq != 0 {
				t.Fatal("unapproved catalog enabled live fishing or lost pending", err)
			}
		})
	}
	w := fishingLiveFixtureSave{World: s, Fishing: cloneFishingSave(good)}
	var binding fishingLiveBinding
	f := fishingLiveBind(t, &binding, &w, cfg, items)
	items[cfg.Species[0].ID] = StoneItem // caller cannot change approved map
	cfg.Species[0].SpotTags[0] = "injected"
	if _, err := binding.bind(s, &w.Fishing, cfg, items); !errors.Is(err, ErrFishingConfig) {
		t.Fatal("existing authority allowed replaced configuration", err)
	}
	if event, err := f.claim(s, good.Progress.Pending.CastID); err != nil || !reflect.DeepEqual(event.Transaction.Outputs, []ItemAmount{{Item: EggItem, Quantity: 1}}) || s.BagQty(StoneItem) != 0 {
		t.Fatal("mutable input catalog redirected committed claim", event, err)
	}
}
