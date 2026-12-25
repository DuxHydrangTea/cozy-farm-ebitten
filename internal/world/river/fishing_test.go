package river

import (
	"encoding/json"
	"errors"
	"image"
	"maps"
	"math"
	"reflect"
	"slices"
	"testing"

	"cozyfarm.local/golang/internal/world"
)

func fishingFixture() (FishingConfig, FishingSpot, Cell) {
	// Existing real deck/water exercised by lake_pier_walk_test; this is a
	// test fixture, not a player-facing registration or approved asset.
	spot := FishingSpot{ID: "test-pier", Tag: "lake", Site: FishingFarm, Stance: At(95, 147),
		Facing: FishEast, Targets: []Cell{At(95, 148), At(95, 149)}, CooldownMinutes: 7}
	return FishingConfig{
		Spots: []FishingSpot{spot},
		Species: []FishingSpecies{
			{ID: "fixture-common", SpotTags: []string{"lake"}, Weight: 70},
			{ID: "fixture-rain", SpotTags: []string{"lake"}, Weight: 25, RainBonus: 35},
		},
	}, spot, spot.Targets[0]
}

func fishingSession(t *testing.T, s *State, cfg FishingConfig, save FishingProgress) *FishingSession {
	t.Helper()
	f, err := NewFishingSession(s, 1234, cfg, save)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func fishingAt(t *testing.T, f *FishingSession, s *State, tick int64, face FishingFacing, down bool) {
	t.Helper()
	if err := f.Advance(s, tick, FishingInput{Facing: face, ActionDown: down}); err != nil {
		t.Fatal(err)
	}
}

func fishingCast(t *testing.T, f *FishingSession, s *State, p FishingSpot, target Cell, mode FishingMode, tick int64, down bool) {
	t.Helper()
	if err := f.Cast(s, p.ID, target, FishingInput{Facing: p.Facing, ActionDown: down}, mode, tick); err != nil {
		t.Fatal(err)
	}
}

func fishingEasyCatch(t *testing.T, f *FishingSession, s *State, p FishingSpot, target Cell, tick int64) FishingCatch {
	t.Helper()
	fishingCast(t, f, s, p, target, FishingEasy, tick, true)
	wait := f.View().Deadline
	fishingAt(t, f, s, tick+1, p.Facing, false)
	fishingAt(t, f, s, wait, p.Facing, true)
	if v := f.View(); v.Phase != FishingPending || v.Pending == nil {
		t.Fatalf("never landed: %+v", v)
	}
	return *f.View().Pending
}

func TestFishingStanceAndRayUseRealSurface(t *testing.T) {
	cfg, spot, target := fishingFixture()
	s := New()
	f := fishingSession(t, s, cfg, FishingProgress{})
	s.Player = spot.Stance.Center()
	if Land(spot.Stance) != Dock || !s.Fits(s.Player) || Land(target) != Water || s.Fits(target.Center()) {
		t.Fatal("fixture must use real deck and real blocked water")
	}
	if err := f.Cast(s, spot.ID, target, FishingInput{Facing: FishEast}, FishingEasy, 0); !errors.Is(err, ErrFishingNoRod) {
		t.Fatal(err)
	}
	if !f.UnlockRod() || f.UnlockRod() {
		t.Fatal("rod must only unlock once")
	}
	for _, b := range []struct {
		player world.Vec
		face   FishingFacing
		block  bool
		target Cell
	}{
		{s.Player, FishWest, false, target},
		{s.Player, FishEast, true, target},
		{target.Center(), FishEast, false, target},
		{At(95, 145).Center(), FishEast, false, target},
		{s.Player, FishEast, false, At(95, 150)}, // wet, not an authored target
		{world.Vec{X: math.NaN(), Y: 5}, FishEast, false, target},
	} {
		s.Player = b.player
		if err := f.Cast(s, spot.ID, b.target, FishingInput{Facing: b.face, Blocked: b.block}, FishingEasy, 0); !errors.Is(err, ErrFishingSpot) {
			t.Fatalf("accepted invalid cast %+v, %v", b, err)
		}
	}
	if f.Progress().CastSerial != 0 {
		t.Fatal("invalid cast changed RNG sequence")
	}
	// A synthetic right-offset physical lamp blocks the line at the near
	// edge without touching the character's real sole at the stance.
	s.Player = spot.Stance.Center()
	s.Objects = append(s.Objects, Object{Kind: Lamp, Foot: spot.Stance.Add(-1, 0), SubRow: 3, SubCol: 2})
	s.mark(len(s.Objects) - 1)
	if !s.Fits(s.Player) {
		t.Fatal("synthetic ray blocker moved onto player sole")
	}
	if err := f.Cast(s, spot.ID, target, FishingInput{Facing: FishEast}, FishingEasy, 0); !errors.Is(err, ErrFishingSpot) {
		t.Fatalf("through real collision rectangle: %v", err)
	}
}

func TestFishingUsesTownPondAndCurrentScene(t *testing.T) {
	s := New()
	enterVillage(t, s)
	// This explicit pair is based on the bundled residential pond patch,
	// not a decorative fountain or blue tile chosen from the renderer.
	p := FishingSpot{ID: "pond-fixture", Tag: "pond", Site: FishingTown, Stance: At(32, 119),
		Facing: FishNorth, Targets: []Cell{At(31, 119)}, CooldownMinutes: 5}
	cfg := FishingConfig{Spots: []FishingSpot{p}, Species: []FishingSpecies{{ID: "fixture", SpotTags: []string{"pond"}, Weight: 1}}}
	f := fishingSession(t, s, cfg, FishingProgress{Rod: true})
	s.Player = p.Stance.Center()
	fishingCast(t, f, s, p, p.Targets[0], FishingEasy, 0, false)
	if !f.Cancel() {
		t.Fatal("cannot cancel active town cast")
	}
	s.TownVisit = nil
	if err := f.Cast(s, p.ID, p.Targets[0], FishingInput{Facing: p.Facing}, FishingEasy, 1); !errors.Is(err, ErrFishingSpot) {
		t.Fatalf("town cast out of scene: %v", err)
	}
	if !fishingSegmentHits(world.Vec{X: 0, Y: 5}, world.Vec{X: 10, Y: 5}, image.Rect(2, 4, 4, 6)) ||
		fishingSegmentHits(world.Vec{X: 0, Y: 8}, world.Vec{X: 10, Y: 8}, image.Rect(2, 4, 4, 6)) ||
		fishingSegmentHits(world.Vec{X: 10, Y: 5}, world.Vec{X: 8, Y: 5}, image.Rect(2, 4, 4, 6)) {
		t.Fatal("cast segment missed physical intersection or included extension")
	}
}

func TestFishingBiteEdgesAndWindowBoundaries(t *testing.T) {
	cfg, spot, target := fishingFixture()
	for _, mode := range []FishingMode{FishingStandard, FishingAssist, FishingEasy} {
		s := New()
		s.Player = spot.Stance.Center()
		f := fishingSession(t, s, cfg, FishingProgress{Rod: true})
		fishingCast(t, f, s, spot, target, mode, 0, true)
		wait := f.View().Deadline
		if wait < 120 || wait > 300 {
			t.Fatal("wait outside 2–5 seconds", wait)
		}
		fishingAt(t, f, s, wait-1, spot.Facing, true)
		if f.View().Phase != FishingWaiting {
			t.Fatal("bite opened before first legal tick")
		}
		fishingAt(t, f, s, wait, spot.Facing, true)
		if f.View().Phase != FishingBite {
			t.Fatal("held cast hooked fish")
		}
		close := f.View().Deadline
		wantWindow := int64(90)
		if mode == FishingAssist {
			wantWindow = 150
		}
		if close-wait != wantWindow {
			t.Fatalf("mode %v window %v", mode, close-wait)
		}
		// Two input routes reporting this same simulation tick cannot
		// manufacture a release/repress inside it.
		fishingAt(t, f, s, wait, spot.Facing, false)
		fishingAt(t, f, s, wait, spot.Facing, true)
		if f.View().Phase != FishingBite {
			t.Fatal("same tick sources became two edges")
		}
		fishingAt(t, f, s, close-2, spot.Facing, false)
		fishingAt(t, f, s, close-1, spot.Facing, true)
		wantPhase := FishingReeling
		if mode == FishingEasy {
			wantPhase = FishingPending
		}
		if f.View().Phase != wantPhase {
			t.Fatal("last tick inside bite was refused")
		}
		g := fishingSession(t, s, cfg, FishingProgress{Rod: true})
		fishingCast(t, g, s, spot, target, mode, 0, false)
		fishingAt(t, g, s, close, spot.Facing, true)
		if g.View().Phase != FishingIdle || len(g.Progress().CooldownUntil) != 0 {
			t.Fatal("exclusive close or nonpunitive timeout failed")
		}
	}
}

func TestFishingReelTwoOfThreeHoldsAndTimeout(t *testing.T) {
	cfg, spot, target := fishingFixture()
	s := New()
	s.Player = spot.Stance.Center()
	for _, mode := range []FishingMode{FishingStandard, FishingAssist} {
		f := fishingSession(t, s, cfg, FishingProgress{Rod: true})
		fishingCast(t, f, s, spot, target, mode, 0, false)
		now := f.View().Deadline
		fishingAt(t, f, s, now, spot.Facing, true)
		v := f.View()
		if v.ReelRound != 1 || (v.ReelTargetEnd-v.ReelTargetStart > fishingReelTicks/2) != (mode == FishingAssist) {
			t.Fatalf("wrong target: %+v", v)
		}
		fishingAt(t, f, s, now+1, spot.Facing, false)
		fishingAt(t, f, s, v.ReelTargetStart-1, spot.Facing, true) // miss consumes round only
		fishingAt(t, f, s, v.ReelTargetStart, spot.Facing, false)
		fishingAt(t, f, s, v.ReelTargetStart+1, spot.Facing, true)
		if f.View().ReelHits != 0 {
			t.Fatal("a second press rescued already-spent round")
		}
		fishingAt(t, f, s, v.Deadline, spot.Facing, true) // hold over round transition
		v = f.View()
		fishingAt(t, f, s, v.ReelTargetStart-1, spot.Facing, false)
		fishingAt(t, f, s, v.ReelTargetStart, spot.Facing, true) // inclusive green start
		if f.View().ReelHits != 1 {
			t.Fatal("first target did not count")
		}
		fishingAt(t, f, s, v.Deadline, spot.Facing, true)
		v = f.View()
		fishingAt(t, f, s, v.ReelTargetEnd-2, spot.Facing, false)
		fishingAt(t, f, s, v.ReelTargetEnd-1, spot.Facing, true) // last legal green tick
		if f.View().Phase != FishingPending {
			t.Fatal("second of three did not land")
		}
	}
	f := fishingSession(t, s, cfg, FishingProgress{Rod: true})
	fishingCast(t, f, s, spot, target, FishingStandard, 0, false)
	first := f.View().Deadline
	fishingAt(t, f, s, first, spot.Facing, true)
	fishingAt(t, f, s, first+3*fishingReelTicks, spot.Facing, true)
	if f.View().Phase != FishingIdle || f.Progress().Pending != nil || s.Economy.TransactionSeq != 0 {
		t.Fatal("held or expired reel earned fish")
	}
}

func TestFishingDeterministicAcrossSamplingRhythms(t *testing.T) {
	cfg, p, target := fishingFixture()
	run := func(spaced bool) FishingProgress {
		s := New()
		s.Player = p.Stance.Center()
		f := fishingSession(t, s, cfg, FishingProgress{Rod: true})
		fishingCast(t, f, s, p, target, FishingStandard, 0, true)
		bite := f.View().Deadline
		witness := map[int64]bool{1: false, bite: true, bite + 1: false,
			bite + fishingReelTicks/3: true, bite + fishingReelTicks/3 + 1: false,
			bite + fishingReelTicks + fishingReelTicks/3: true}
		end := bite + fishingReelTicks + fishingReelTicks/3
		held := true
		for now := int64(1); now <= end; now++ {
			down, edge := witness[now]
			if edge {
				held = down
			}
			if !spaced || edge {
				fishingAt(t, f, s, now, p.Facing, held)
			}
		}
		if v := f.View(); v.Phase != FishingPending || v.Pending == nil {
			t.Fatal(v)
		}
		return f.Progress()
	}
	if a, b := run(false), run(true); !reflect.DeepEqual(a, b) {
		t.Fatalf("same simulation commands depend on cadence: %+v %+v", a, b)
	}
}

func TestFishingPendingCapacityAtomicClaimAndSyntheticReload(t *testing.T) {
	cfg, p, target := fishingFixture()
	s := New()
	s.Player = p.Stance.Center()
	f := fishingSession(t, s, cfg, FishingProgress{Rod: true})
	pending := fishingEasyCatch(t, f, s, p, target, 0)
	// Existing Item ID used solely to exercise B0 in this synthetic test;
	// no fishing inventory species is registered or aliased in production.
	fixtureItem := func(string) (FarmItem, bool) { return EggItem, true }
	s.Economy.Bag = map[FarmItem]int{StoneItem: 35 * StackLimit, EggItem: StackLimit}
	before := maps.Clone(s.Economy.Bag)
	snap := f.Progress()
	if f.Cancel() || f.Release(pending.CastID, false) || f.Release(pending.CastID+1, true) {
		t.Fatal("pending fish was discarded without exact confirmed command")
	}
	if _, err := f.Claim(s, pending.CastID+1, fixtureItem); !errors.Is(err, ErrFishingStale) {
		t.Fatal(err)
	}
	if _, err := f.Claim(s, pending.CastID, nil); !errors.Is(err, ErrFishingSpecies) {
		t.Fatal(err)
	}
	if _, err := f.Claim(s, pending.CastID, fixtureItem); !errors.Is(err, ErrEconomyCapacity) ||
		!maps.Equal(before, s.Economy.Bag) || s.Economy.TransactionSeq != 0 ||
		!reflect.DeepEqual(snap, f.Progress()) {
		t.Fatalf("capacity failure modified pending or economy: %v", err)
	}
	type bundle struct {
		World   *State
		Fishing FishingProgress
	}
	data, err := json.Marshal(bundle{s, snap})
	if err != nil {
		t.Fatal(err)
	}
	var saved bundle
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if err := saved.World.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	g := fishingSession(t, saved.World, cfg, saved.Fishing)
	if c := g.View().Pending; c == nil || *c != pending {
		t.Fatal("exact pending catch changed on reload")
	}
	g.View().Pending.Species = "injected"
	g.Progress().CooldownUntil[p.ID] = -1
	if g.View().Pending.Species != pending.Species || g.Progress().CooldownUntil[p.ID] != s.Minutes+p.CooldownMinutes {
		t.Fatal("returned snapshots alias internal state")
	}
	// Still 36 occupied slots, but its matching last stack has one space.
	saved.World.Economy.Bag[EggItem]--
	if usedSlots(saved.World.Economy.Bag) != BagSlots {
		t.Fatal("fixture unexpectedly freed a whole slot")
	}
	event, err := g.Claim(saved.World, pending.CastID, fixtureItem)
	if err != nil || event.Sequence != 1 || event.Transaction.EventKind != EventFishCaught ||
		event.Transaction.SourceID != "fishing:test-pier:1" || saved.World.BagQty(EggItem) != StackLimit ||
		!g.Progress().Discovered[pending.Species] || g.View().Phase != FishingIdle {
		t.Fatalf("claim failed: %+v, %v", event, err)
	}
	if _, err := g.Claim(saved.World, pending.CastID, fixtureItem); !errors.Is(err, ErrFishingStale) ||
		saved.World.Economy.TransactionSeq != 1 || saved.World.BagQty(EggItem) != StackLimit {
		t.Fatalf("duplicate claim mutated state: %v", err)
	}
	last := fishingSession(t, saved.World, cfg, g.Progress())
	if _, err := last.Claim(saved.World, pending.CastID, fixtureItem); !errors.Is(err, ErrFishingStale) {
		t.Fatal("reload replayed consumed offer", err)
	}
}

func TestFishingCancelCooldownAndWeightedCatalog(t *testing.T) {
	cfg, spot, target := fishingFixture()
	s := New()
	f := fishingSession(t, s, cfg, FishingProgress{Rod: true})
	s.Player = spot.Stance.Center()
	fishingCast(t, f, s, spot, target, FishingEasy, 0, true)
	origin := s.Player
	s.Player = At(95, 146).Center()
	fishingAt(t, f, s, 1, spot.Facing, false)
	if f.View().Phase != FishingIdle || len(f.Progress().CooldownUntil) != 0 || s.Economy.TransactionSeq != 0 {
		t.Fatal("walking away emitted event or cooldown")
	}
	s.Player = origin
	p := fishingEasyCatch(t, f, s, spot, target, 2)
	if p.CastID != 2 || !f.Release(p.CastID, true) || f.Release(p.CastID, true) ||
		len(f.Progress().Discovered) != 0 || s.Economy.TransactionSeq != 0 {
		t.Fatal("confirmed release awarded an item/discovery or reused cast ID")
	}
	if err := f.Cast(s, spot.ID, target, FishingInput{Facing: spot.Facing}, FishingEasy, 1100); !errors.Is(err, ErrFishingCooldown) {
		t.Fatal(err)
	}
	s.Minutes += spot.CooldownMinutes // at exact cutoff; no day cap
	fishingCast(t, f, s, spot, target, FishingEasy, 1100, false)
	if f.Progress().CastSerial != 3 {
		t.Fatal("monotonic casts across cooldown")
	}
	slices.Reverse(cfg.Species)
	g := fishingSession(t, s, cfg, FishingProgress{})
	w := FishingSpecies{ID: "window", SpotTags: []string{"lake"}, Weight: 3, RainBonus: 4, FromMinute: 1380, UntilMinute: 60}
	for _, v := range []struct {
		minute int
		rain   bool
		tag    string
		want   uint64
	}{{1379, true, "lake", 0}, {1380, true, "lake", 7}, {1499, false, "lake", 3}, {1500, true, "lake", 0}, {1380, true, "river", 0}} {
		if got := w.weight(v.tag, v.minute, v.rain); got != v.want {
			t.Fatalf("weight %+v yielded %v", v, got)
		}
	}
	rain, dry := 0, 0
	for id := uint64(1); id <= 2048; id++ {
		if f.choose("lake", 360, true, id) != g.choose("lake", 360, true, id) {
			t.Fatal("catalog ordering changed seeded result")
		}
		if f.choose("lake", 360, true, id) == "fixture-rain" {
			rain++
		}
		if f.choose("lake", 360, false, id) == "fixture-rain" {
			dry++
		}
	}
	if rain <= dry || dry == 0 {
		t.Fatalf("weighted weather effect absent: %d <= %d", rain, dry)
	}
}

func TestFishingRejectsInvalidConfigAndSnapshot(t *testing.T) {
	for _, mutate := range []func(*FishingConfig, *FishingProgress){
		func(c *FishingConfig, _ *FishingProgress) { c.Spots = append(c.Spots, c.Spots[0]) },
		func(c *FishingConfig, _ *FishingProgress) { c.Spots[0].Targets = []Cell{At(96, 148)} },
		func(c *FishingConfig, _ *FishingProgress) { c.Species[0].Weight = 0 },
		func(c *FishingConfig, _ *FishingProgress) { c.Species[0].SpotTags = []string{"foreign"} },
		func(_ *FishingConfig, p *FishingProgress) { p.CastSerial = 1 },
		func(_ *FishingConfig, p *FishingProgress) {
			p.Rod, p.CastSerial = true, 1
			p.Pending = &FishingCatch{1, "test-pier", "fixture-common", 1}
		},
		func(_ *FishingConfig, p *FishingProgress) {
			p.Rod, p.CastSerial = true, 2
			p.CooldownUntil = map[string]int{"test-pier": 400}
			p.Pending = &FishingCatch{1, "test-pier", "fixture-common", 1}
		},
	} {
		cfg, _, _ := fishingFixture()
		var p FishingProgress
		mutate(&cfg, &p)
		if _, err := NewFishingSession(New(), 9, cfg, p); !errors.Is(err, ErrFishingConfig) {
			t.Fatal("invalid configuration/snapshot accepted", err)
		}
	}
}

func TestFishingCancellationContextsAndDurableCastSequence(t *testing.T) {
	cfg, spot, target := fishingFixture()
	for _, tc := range []struct {
		name   string
		mutate func(*State, *FishingInput)
	}{
		{"modal or tool context", func(_ *State, in *FishingInput) { in.Blocked = true }},
		{"facing", func(_ *State, in *FishingInput) { in.Facing = FishNorth }},
		{"scene leave", func(s *State, _ *FishingInput) {
			s.TownVisit = &TownVisit{Zone: activeTownID()}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New()
			s.Player = spot.Stance.Center()
			f := fishingSession(t, s, cfg, FishingProgress{Rod: true})
			fishingCast(t, f, s, spot, target, FishingStandard, 10, true)
			in := FishingInput{Facing: spot.Facing}
			tc.mutate(s, &in)
			if err := f.Advance(s, 11, in); err != nil {
				t.Fatal(err)
			}
			p := f.Progress()
			if f.View().Phase != FishingIdle || p.CastSerial != 1 || p.Pending != nil ||
				len(p.CooldownUntil) != 0 || s.Economy.TransactionSeq != 0 {
				t.Fatalf("context cancel mutated rewards: %+v", p)
			}
		})
	}
	s := New()
	s.Player = spot.Stance.Center()
	f := fishingSession(t, s, cfg, FishingProgress{Rod: true})
	before := maps.Clone(s.Economy.Bag)
	fishingCast(t, f, s, spot, target, FishingStandard, 10, true)
	if !f.Cancel() {
		t.Fatal("cannot cancel cast")
	}
	if err := f.Cast(s, spot.ID, target, FishingInput{Facing: spot.Facing}, FishingStandard, 10); !errors.Is(err, ErrFishingClock) {
		t.Fatal("same tick cast after cancellation: ", err)
	}
	fishingCast(t, f, s, spot, target, FishingStandard, 11, true)
	fishingAt(t, f, s, f.View().Deadline+90, spot.Facing, true) // timed out
	if f.View().Phase != FishingIdle || s.Economy.TransactionSeq != 0 || !maps.Equal(before, s.Economy.Bag) {
		t.Fatal("failed attempt mutated rewards")
	}
	// Synthetic reload after a real cancellation and a failed bite retains
	// both accepted casts. Timing and outcome of the next cast are identical
	// to uninterrupted play, regardless of resetting the local tick epoch.
	raw, err := json.Marshal(f.Progress())
	if err != nil {
		t.Fatal(err)
	}
	var saved FishingProgress
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	s2 := New()
	s2.Player = spot.Stance.Center()
	g := fishingSession(t, s2, cfg, saved)
	t1 := f.View().Tick + 1
	fishingCast(t, f, s, spot, target, FishingEasy, t1, false)
	fishingCast(t, g, s2, spot, target, FishingEasy, 0, false)
	a, b := f.View().Deadline, g.View().Deadline
	if a-t1 != b {
		t.Fatalf("wait rerolled or used prior frame epoch: %v != %v", a-t1, b)
	}
	fishingAt(t, f, s, a, spot.Facing, true)
	fishingAt(t, g, s2, b, spot.Facing, true)
	if f.Progress().CastSerial != 3 || !reflect.DeepEqual(f.Progress(), g.Progress()) {
		t.Fatalf("next durable cast differs across reload: %+v %+v", f.Progress(), g.Progress())
	}
}

func TestFishingRejectsForeignStateWithoutMutation(t *testing.T) {
	cfg, p, target := fishingFixture()
	if _, err := NewFishingSession(nil, 9, cfg, FishingProgress{}); !errors.Is(err, ErrFishingOwner) {
		t.Fatal("unbound owner accepted")
	}
	a, b := New(), New()
	a.Player, b.Player = p.Stance.Center(), p.Stance.Center()
	f := fishingSession(t, a, cfg, FishingProgress{Rod: true})
	in := FishingInput{Facing: p.Facing}
	if err := f.Cast(b, p.ID, target, in, FishingEasy, 0); !errors.Is(err, ErrFishingOwner) || f.Progress().CastSerial != 0 {
		t.Fatal("foreign cast changed session", err)
	}
	fishingCast(t, f, a, p, target, FishingEasy, 0, false)
	wait, old := f.View().Deadline, f.Progress()
	in.ActionDown = true
	if err := f.Advance(b, wait, in); !errors.Is(err, ErrFishingOwner) || f.View().Phase != FishingWaiting ||
		!reflect.DeepEqual(old, f.Progress()) {
		t.Fatal("foreign advance mutated", err)
	}
	fishingAt(t, f, a, wait, p.Facing, true)
	want, oldBag := f.Progress(), maps.Clone(b.Economy.Bag)
	resolverCalled := false
	mapper := func(string) (FarmItem, bool) { resolverCalled = true; return EggItem, true }
	if _, err := f.Claim(b, f.View().Pending.CastID, mapper); !errors.Is(err, ErrFishingOwner) ||
		resolverCalled || !maps.Equal(oldBag, b.Economy.Bag) || b.Economy.TransactionSeq != 0 ||
		!reflect.DeepEqual(want, f.Progress()) {
		t.Fatal("foreign claim invoked resolver or wrote", err)
	}
}

func TestFishingRejectsMalformedPendingPayload(t *testing.T) {
	cfg, p, target := fishingFixture()
	s := New()
	s.Player = p.Stance.Center()
	f := fishingSession(t, s, cfg, FishingProgress{Rod: true})
	fishingEasyCatch(t, f, s, p, target, 0)
	for _, mutate := range []func(*FishingProgress){
		func(s *FishingProgress) { s.Pending.Quantity = 0 },
		func(s *FishingProgress) { s.Pending.Quantity = 2 },
		func(s *FishingProgress) { s.Pending.Spot = "unknown" },
		func(s *FishingProgress) { s.Pending.Species = "unknown" },
		func(s *FishingProgress) { delete(s.CooldownUntil, p.ID) },
	} {
		corrupt := f.Progress()
		mutate(&corrupt)
		if _, err := NewFishingSession(s, 9, cfg, corrupt); !errors.Is(err, ErrFishingConfig) {
			t.Fatal("malformed pending was accepted", err)
		}
	}
}
