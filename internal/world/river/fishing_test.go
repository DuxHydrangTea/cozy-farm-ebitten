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
	// The older east-facing deck/water pair is retained for collision and
	// timing regressions only. It is NOT the reviewed live fishing stance;
	// the north-facing alternatives are tested separately below.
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

// Only synthetic test tokens exercise existing B0 inventory. No production
// fish species is assigned to an existing non-fish item.
func fishingFixtureItems(cfg FishingConfig) map[string]FarmItem {
	m := make(map[string]FarmItem)
	for _, species := range cfg.Species {
		switch species.ID {
		case "fixture-common", "fixture":
			m[species.ID] = EggItem
		case "fixture-rain":
			m[species.ID] = MilkItem
		}
	}
	return m
}

func fishingFixtureSession(t *testing.T, s *State, cfg FishingConfig, save FishingProgress) FishingSession {
	t.Helper()
	a, err := newFishingAuthority(s, 1234, cfg, save, fishingFixtureItems(cfg))
	if err != nil {
		t.Fatal(err)
	}
	f, err := a.Session(s)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func fishingAt(t *testing.T, f FishingSession, s *State, tick int64, face FishingFacing, down bool) {
	t.Helper()
	if err := f.Advance(s, tick, FishingInput{Facing: face, ActionDown: down}); err != nil {
		t.Fatal(err)
	}
}

func fishingCast(t *testing.T, f FishingSession, s *State, p FishingSpot, target Cell, mode FishingMode, tick int64, down bool) {
	t.Helper()
	if err := f.Cast(s, p.ID, target, FishingInput{Facing: p.Facing, ActionDown: down}, mode, tick); err != nil {
		t.Fatal(err)
	}
}

func fishingEasyCatch(t *testing.T, f FishingSession, s *State, p FishingSpot, target Cell, tick int64) FishingCatch {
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
	f := fishingFixtureSession(t, s, cfg, FishingProgress{})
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
	f := fishingFixtureSession(t, s, cfg, FishingProgress{Rod: true})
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

// Reach the farm's already-tested western pier approach from the normal
// starter location. Use the same cardinal swept sole as farm routing, then
// actually walk every edge through State.Move instead of assigning Player.
func walkFishingFarmTo(t *testing.T, s *State, goal Cell) int {
	t.Helper()
	start := Locate(s.Player)
	if s.InTown() || s.Player != start.Center() || !s.Fits(s.Player) {
		t.Fatalf("invalid farm route start: %v", s.Player)
	}
	parent := map[Cell]Cell{start: start}
	queue := []Cell{start}
	for head := 0; head < len(queue); head++ {
		p := queue[head]
		if p == goal {
			break
		}
		for _, d := range [...]Cell{{0, 1}, {-1, 0}, {0, -1}, {1, 0}} {
			q := p.Add(d.Row, d.Col)
			if !q.Valid() {
				continue
			}
			if _, found := parent[q]; found || !s.routeEdge(p.Center(), q.Center()) {
				continue
			}
			parent[q] = p
			queue = append(queue, q)
		}
	}
	if _, ok := parent[goal]; !ok {
		t.Fatalf("no native swept farm route from %v to %v", start, goal)
	}
	var path []Cell
	for at := goal; at != start; at = parent[at] {
		path = append(path, at)
	}
	for i := len(path) - 1; i >= 0; i-- {
		want := path[i].Center()
		d := want.Sub(s.Player).Scale(1.0 / 8)
		for range 8 {
			s.Move(d.X, d.Y)
			if !s.Fits(s.Player) {
				t.Fatal("farm route crossed a native obstacle at", s.Player)
			}
		}
		if s.Player != want {
			t.Fatalf("farm route stopped at %v en route to %v", s.Player, want)
		}
	}
	return len(path)
}

// Walk one reviewed cardinal road/deck segment through native movement,
// checking the center and sole at every cell. This deliberately cannot
// route around a damaged bridge or teleport past a blocked crossing.
func walkFishingFarmLine(t *testing.T, s *State, goal Cell) int {
	t.Helper()
	start := Locate(s.Player)
	if s.InTown() || s.Player != start.Center() || !s.Fits(s.Player) || !goal.Valid() ||
		start.Row != goal.Row && start.Col != goal.Col {
		t.Fatalf("invalid reviewed cardinal route %v -> %v", start, goal)
	}
	dr, dc := goal.Row-start.Row, goal.Col-start.Col
	steps := abs(dr) + abs(dc)
	for i := 1; i <= steps; i++ {
		want := start.Add(dr*i/steps, dc*i/steps)
		if !fishingDryCell(FishingFarm, want) {
			t.Fatal("reviewed cardinal route entered wet cell", want)
		}
		d := want.Center().Sub(s.Player).Scale(1.0 / 8)
		for range 8 {
			s.Move(d.X, d.Y)
			if !s.Fits(s.Player) {
				t.Fatal("reviewed cardinal route crossed a physical obstacle", s.Player)
			}
		}
		if s.Player != want.Center() {
			t.Fatalf("native cardinal traversal stopped at %v before %v", s.Player, want)
		}
	}
	return steps
}

func fishingReviewedBridge() FishingSpot {
	return FishingSpot{ID: "river-bridge-fixture", Tag: "river", Site: FishingFarm, Stance: At(55, 170),
		Facing: FishNorth, Targets: []Cell{At(54, 170)}, CooldownMinutes: 5}
}

func walkFishingReviewedBridge(t *testing.T, s *State, p FishingSpot) {
	t.Helper()
	start := Locate(s.Player)
	if start != StarterPosition() {
		t.Fatal("bridge route must start at normal farm spawn", start)
	}
	for _, cell := range []Cell{At(56, 168), At(56, 169), At(56, 170), p.Stance} {
		if Land(cell) != Bridge {
			t.Fatal("reviewed native bridge deck changed at", cell)
		}
	}
	steps := walkFishingFarmLine(t, s, At(56, 93))
	steps += walkFishingFarmLine(t, s, At(56, 170))
	steps += walkFishingFarmLine(t, s, p.Stance)
	if steps != 81 || Land(p.Targets[0]) != Water {
		t.Fatal("reviewed bridge route length or wet endpoint changed", steps, p.Targets[0])
	}
	t.Logf("farm starter %v -> lane [56,93] -> bridge [56,170] -> stance %v in %d cardinal cells via Move", start, p.Stance, steps)
}

func TestFishingReviewedNorthSpotsReachCastAndLand(t *testing.T) {
	// Mai/Dot-On-reviewed design coordinates in native row/column order.
	// These are physical test fixtures, never a live spot registration.
	for _, p := range []FishingSpot{
		{ID: "pier-north-fixture", Tag: "lake", Site: FishingFarm, Stance: At(94, 145),
			Facing: FishNorth, Targets: []Cell{At(93, 145)}, CooldownMinutes: 7},
		{ID: "pond-fixture", Tag: "pond", Site: FishingTown, Stance: At(32, 119),
			Facing: FishNorth, Targets: []Cell{At(31, 119)}, CooldownMinutes: 5},
		fishingReviewedBridge(),
	} {
		t.Run(p.ID, func(t *testing.T) {
			s := New()
			start := Locate(s.Player)
			target := p.Targets[0]
			switch p.Tag {
			case "lake":
				// Existing starter path joins the west edge of the six-by-two
				// plank deck. Walk through that approach before the four
				// eastward deck cells, not into the moored boat on its east.
				approach := At(94, 141)
				steps := walkFishingFarmTo(t, s, approach)
				for col := approach.Col + 1; col <= p.Stance.Col; col++ {
					want := At(p.Stance.Row, col)
					if Land(want) != Dock {
						t.Fatal("reviewed pier route left actual deck at", want)
					}
					for range Tile * 2 {
						s.Move(.5, 0)
					}
					if s.Player != want.Center() || !s.Fits(s.Player) {
						t.Fatal("native deck traversal stopped before", want)
					}
				}
				if Land(p.Stance) != Dock || Land(target) != Water {
					t.Fatal("reviewed pier stance/target changed terrain")
				}
				t.Logf("farm starter %v -> west approach %v in %d cardinal cells -> deck %v via Move", start, approach, steps, p.Stance)
			case "river":
				walkFishingReviewedBridge(t, s, p)
			case "pond":
				enterVillage(t, s)
				arrival := Locate(s.Player)
				walkTownTo(t, s, p.Stance)
				t.Logf("farm starter %v -> actual town gate -> town arrival %v -> pond %v via Move", start, arrival, p.Stance)
			}
			// The same ground footprints and water mesh that physically
			// prevent a player from standing in the water permit a rod
			// line across the dry bank. No art pixels or canopy bounds.
			if !validFishingSpot(p) || s.Player != p.Stance.Center() || !fishingDryCell(p.Site, p.Stance) ||
				!s.Fits(s.Player) || !fishingStance(s, p, FishNorth, false) || fishingDryCell(p.Site, target) ||
				!fishingWater(p.Site, target) || s.Fits(target.Center()) ||
				s.activeSweep(s.Player, target.Center()) || !fishingCastClear(s, p, target) {
				t.Fatal("reviewed stance, native wet target or unobstructed ray does not match physical map")
			}
			old := s.Player
			s.Move(0, -Tile)
			if s.Player != old {
				t.Fatal("player entered the approved wet cast target")
			}
			cfg := FishingConfig{Spots: []FishingSpot{p}, Species: []FishingSpecies{{ID: "fixture", SpotTags: []string{p.Tag}, Weight: 1}}}
			// Geometry and reward staging require no production fish item
			// mapping. The synthetic pending result does not touch B0.
			a, err := newFishingAuthority(s, 1234, cfg, FishingProgress{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			f, err := a.Session(s)
			if err != nil || !f.UnlockRod() {
				t.Fatal("cannot construct the isolated fixture", err)
			}
			bag, seq := maps.Clone(s.Economy.Bag), s.Economy.TransactionSeq
			if err := f.Cast(s, p.ID, target.Add(0, 1), FishingInput{Facing: FishNorth, ActionDown: true}, FishingEasy, 0); !errors.Is(err, ErrFishingSpot) {
				t.Fatal("cast accepted an unaudited neighbouring target", err)
			}
			pending := fishingEasyCatch(t, f, s, p, target, 0)
			progress := f.Progress()
			if pending != (FishingCatch{CastID: 1, Spot: p.ID, Species: "fixture", Quantity: 1}) ||
				progress.CooldownUntil[p.ID] != s.Minutes+p.CooldownMinutes || len(progress.Discovered) != 0 ||
				!maps.Equal(s.Economy.Bag, bag) || s.Economy.TransactionSeq != seq || !fishingCastClear(s, p, target) {
				t.Fatalf("landing mutated B0 or did not preserve the exact staged result: %+v", progress)
			}
			// Leave the stance by physical movement after landing. All
			// three locations remain accessible and pending is not lost.
			switch p.Tag {
			case "lake":
				walkFishingFarmTo(t, s, At(94, 141))
			case "river":
				walkFishingFarmLine(t, s, At(56, 170))
				walkFishingFarmLine(t, s, At(56, 93))
			case "pond":
				walkTownTo(t, s, TownExit())
			}
			if f.Cancel() || !reflect.DeepEqual(progress, f.Progress()) || s.Economy.TransactionSeq != seq {
				t.Fatal("moving away after landing consumed a pending catch or emitted an event")
			}
		})
	}
}

func TestFishingReviewedBridgeRejectsShiftedFootprintAtCastAndLanding(t *testing.T) {
	p := fishingReviewedBridge()
	target := p.Targets[0]
	s := New()
	walkFishingReviewedBridge(t, s, p)
	cfg := FishingConfig{Spots: []FishingSpot{p}, Species: []FishingSpecies{{ID: "fixture", SpotTags: []string{p.Tag}, Weight: 1}}}
	f := fishingFixtureSession(t, s, cfg, FishingProgress{Rod: true})
	// Fault injection only, never a buildable prop or a live map edit:
	// bridge/water placement is normally forbidden. A shifted native lamp
	// footprint on the adjacent wet cell reaches the north-pointing line
	// before the target, without intersecting the player's standing sole.
	blocker := Object{Kind: Lamp, Foot: target.Add(0, -1), SubCol: 3}
	if s.Index(blocker.Foot) >= 0 || !fishingCastClear(s, p, target) {
		t.Fatal("bridge blocker fixture conflicts with actual shipped world")
	}
	inject := func() {
		t.Helper()
		i := len(s.Objects)
		s.Objects = append(s.Objects, blocker)
		s.mark(i)
		hits := false
		s.CollisionRects(i, func(r image.Rectangle) bool {
			hits = hits || fishingSegmentHits(s.Player, target.Center(), r)
			return true
		})
		if !hits || !fishingWater(p.Site, target) || !s.Fits(s.Player) || fishingCastClear(s, p, target) {
			t.Fatal("shifted native footprint failed to isolate bridge cast ray obstruction")
		}
	}
	remove := func() {
		t.Helper()
		s.grid[blocker.Foot.ID()] = 0
		s.Objects = s.Objects[:len(s.Objects)-1]
		if !fishingCastClear(s, p, target) || !s.Fits(s.Player) {
			t.Fatal("removing synthetic footprint did not restore physical ray")
		}
	}
	in := FishingInput{Facing: p.Facing, ActionDown: true}
	bag, seq := maps.Clone(s.Economy.Bag), s.Economy.TransactionSeq
	inject()
	if err := f.Cast(s, p.ID, target, in, FishingEasy, 0); !errors.Is(err, ErrFishingSpot) || f.Progress().CastSerial != 0 {
		t.Fatal("bridge cast through synthetic physical footprint changed sequence", err)
	}
	remove()
	fishingCast(t, f, s, p, target, FishingEasy, 0, true)
	wait := f.View().Deadline
	fishingAt(t, f, s, 1, p.Facing, false)
	inject()
	if err := f.Advance(s, wait, in); !errors.Is(err, ErrFishingSpot) || f.View().Phase != FishingIdle ||
		f.Progress().CastSerial != 1 || f.Progress().Pending != nil || len(f.Progress().CooldownUntil) != 0 ||
		!maps.Equal(bag, s.Economy.Bag) || s.Economy.TransactionSeq != seq {
		t.Fatal("bridge landing through a newly obstructed native ray changed rewards", err)
	}
	remove()
	if pending := fishingEasyCatch(t, f, s, p, target, wait+1); pending.CastID != 2 || pending.Quantity != 1 ||
		!maps.Equal(bag, s.Economy.Bag) || s.Economy.TransactionSeq != seq {
		t.Fatal("restored bridge ray did not permit an exact next pending result", pending)
	}
}

func TestFishingBiteEdgesAndWindowBoundaries(t *testing.T) {
	cfg, spot, target := fishingFixture()
	for _, mode := range []FishingMode{FishingStandard, FishingAssist, FishingEasy} {
		s := New()
		s.Player = spot.Stance.Center()
		f := fishingFixtureSession(t, s, cfg, FishingProgress{Rod: true})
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
		g := fishingFixtureSession(t, s, cfg, FishingProgress{Rod: true})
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
		f := fishingFixtureSession(t, s, cfg, FishingProgress{Rod: true})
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
	f := fishingFixtureSession(t, s, cfg, FishingProgress{Rod: true})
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
		f := fishingFixtureSession(t, s, cfg, FishingProgress{Rod: true})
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
	f := fishingFixtureSession(t, s, cfg, FishingProgress{Rod: true})
	pending := fishingEasyCatch(t, f, s, p, target, 0)
	// Existing Item ID used solely to exercise B0 in this synthetic test;
	// no fishing inventory species is registered or aliased in production.
	fixtureItem := fishingFixtureItems(cfg)[pending.Species]
	s.Economy.Bag = map[FarmItem]int{StoneItem: 35 * StackLimit, fixtureItem: StackLimit}
	before := maps.Clone(s.Economy.Bag)
	snap := f.Progress()
	if f.Cancel() || f.Release(pending.CastID, false) || f.Release(pending.CastID+1, true) {
		t.Fatal("pending fish was discarded without exact confirmed command")
	}
	if _, err := f.Claim(s, pending.CastID+1); !errors.Is(err, ErrFishingStale) {
		t.Fatal(err)
	}
	if _, err := f.Claim(s, pending.CastID); !errors.Is(err, ErrEconomyCapacity) ||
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
	g := fishingFixtureSession(t, saved.World, cfg, saved.Fishing)
	if c := g.View().Pending; c == nil || *c != pending {
		t.Fatal("exact pending catch changed on reload")
	}
	g.View().Pending.Species = "injected"
	g.Progress().CooldownUntil[p.ID] = -1
	if g.View().Pending.Species != pending.Species || g.Progress().CooldownUntil[p.ID] != s.Minutes+p.CooldownMinutes {
		t.Fatal("returned snapshots alias internal state")
	}
	// Still 36 occupied slots, but its matching last stack has one space.
	saved.World.Economy.Bag[fixtureItem]--
	if usedSlots(saved.World.Economy.Bag) != BagSlots {
		t.Fatal("fixture unexpectedly freed a whole slot")
	}
	event, err := g.Claim(saved.World, pending.CastID)
	if err != nil || event.Sequence != 1 || event.Transaction.EventKind != EventFishCaught ||
		event.Transaction.SourceID != "fishing:test-pier:1" || saved.World.BagQty(fixtureItem) != StackLimit ||
		!g.Progress().Discovered[pending.Species] || g.View().Phase != FishingIdle {
		t.Fatalf("claim failed: %+v, %v", event, err)
	}
	if _, err := g.Claim(saved.World, pending.CastID); !errors.Is(err, ErrFishingStale) ||
		saved.World.Economy.TransactionSeq != 1 || saved.World.BagQty(fixtureItem) != StackLimit {
		t.Fatalf("duplicate claim mutated state: %v", err)
	}
	last := fishingFixtureSession(t, saved.World, cfg, g.Progress())
	if _, err := last.Claim(saved.World, pending.CastID); !errors.Is(err, ErrFishingStale) {
		t.Fatal("reload replayed consumed offer", err)
	}
}

func TestFishingCancelCooldownAndWeightedCatalog(t *testing.T) {
	cfg, spot, target := fishingFixture()
	s := New()
	f := fishingFixtureSession(t, s, cfg, FishingProgress{Rod: true})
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
	g := fishingFixtureSession(t, s, cfg, FishingProgress{})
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
		if _, err := newFishingAuthority(New(), 9, cfg, p, nil); !errors.Is(err, ErrFishingConfig) {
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
			f := fishingFixtureSession(t, s, cfg, FishingProgress{Rod: true})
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
			// Correcting context must not allow a second action route to
			// start another cast on this same simulation tick.
			s.TownVisit = nil
			in = FishingInput{Facing: spot.Facing, ActionDown: true}
			if err := f.Cast(s, spot.ID, target, in, FishingEasy, 11); !errors.Is(err, ErrFishingClock) {
				t.Fatal("context cancellation allowed same-tick recast", err)
			}
			fishingCast(t, f, s, spot, target, FishingEasy, 12, false)
		})
	}
	s := New()
	s.Player = spot.Stance.Center()
	f := fishingFixtureSession(t, s, cfg, FishingProgress{Rod: true})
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
	g := fishingFixtureSession(t, s2, cfg, saved)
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
	if _, err := newFishingAuthority(nil, 9, cfg, FishingProgress{}, nil); !errors.Is(err, ErrFishingOwner) {
		t.Fatal("unbound owner accepted")
	}
	a, b := New(), New()
	a.Player, b.Player = p.Stance.Center(), p.Stance.Center()
	f := fishingFixtureSession(t, a, cfg, FishingProgress{Rod: true})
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
	if event, err := f.Claim(b, f.View().Pending.CastID); !errors.Is(err, ErrFishingOwner) ||
		!reflect.DeepEqual(event, EconomyEvent{}) || !maps.Equal(oldBag, b.Economy.Bag) || b.Economy.TransactionSeq != 0 ||
		!reflect.DeepEqual(want, f.Progress()) {
		t.Fatal("foreign claim emitted event or wrote", err)
	}
}

func TestFishingRejectsMalformedPendingPayload(t *testing.T) {
	cfg, p, target := fishingFixture()
	s := New()
	s.Player = p.Stance.Center()
	f := fishingFixtureSession(t, s, cfg, FishingProgress{Rod: true})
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
		if _, err := newFishingAuthority(s, 9, cfg, corrupt, nil); !errors.Is(err, ErrFishingConfig) {
			t.Fatal("malformed pending was accepted", err)
		}
	}
}

func TestFishingAuthorityAliasesOnePendingAcrossCallers(t *testing.T) {
	cfg, p, target := fishingFixture()
	s := New()
	s.Player = p.Stance.Center()
	a, err := newFishingAuthority(s, 1234, cfg, FishingProgress{Rod: true}, fishingFixtureItems(cfg))
	if err != nil {
		t.Fatal(err)
	}
	first, err := a.Session(s)
	if err != nil {
		t.Fatal(err)
	}
	pending := fishingEasyCatch(t, first, s, p, target, 0)
	second, err := a.Session(s)
	if err != nil || second != first || second.View().Pending == nil || *second.View().Pending != pending {
		t.Fatal("a UI reopen requested a new session or changed the catch", err)
	}
	if _, err := a.Session(New()); !errors.Is(err, ErrFishingOwner) {
		t.Fatal("authority accepted foreign State", err)
	}
	// Value copies of both the handle and its authority must also preserve
	// session identity rather than copy the outstanding grant.
	alias := second
	authorityAlias := *a
	third, err := authorityAlias.Session(s)
	if err != nil || third != first {
		t.Fatal("authority copy forked the session", err)
	}
	item := fishingFixtureItems(cfg)[pending.Species]
	before := s.BagQty(item)
	event, err := second.Claim(s, pending.CastID)
	if err != nil || event.Sequence != 1 || event.Transaction.EventKind != EventFishCaught ||
		!reflect.DeepEqual(event.Transaction.Outputs, []ItemAmount{{Item: item, Quantity: 1}}) ||
		s.BagQty(item) != before+1 {
		t.Fatalf("first claim did not transfer exactly one item/event: %+v %v", event, err)
	}
	for _, handle := range []FishingSession{first, alias, third} {
		event, err = handle.Claim(s, pending.CastID)
		if !errors.Is(err, ErrFishingStale) || !reflect.DeepEqual(event, EconomyEvent{}) ||
			handle.Progress().Pending != nil || s.BagQty(item) != before+1 || s.Economy.TransactionSeq != 1 {
			t.Fatalf("duplicate claim through same authority granted or emitted: %+v %v", event, err)
		}
	}
}

func TestFishingImmutableApprovedCatalogAndUnavailableClaim(t *testing.T) {
	cfg, p, target := fishingFixture()
	source := New()
	source.Player = p.Stance.Center()
	f := fishingFixtureSession(t, source, cfg, FishingProgress{Rod: true})
	pending := fishingEasyCatch(t, f, source, p, target, 0)
	saved := f.Progress()
	for name, invalid := range map[string]map[string]FarmItem{
		"unknown species": {"unregistered": EggItem},
		"negative item":   {pending.Species: FarmItem(-1)},
		"item beyond ID":  {pending.Species: FarmItemCount},
		"unassigned ID":   {pending.Species: FarmItem(cropCount)},
		"two species same item": {
			"fixture-common": EggItem, "fixture-rain": EggItem,
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := New()
			bag := maps.Clone(s.Economy.Bag)
			a, err := newFishingAuthority(s, 1234, cfg, saved, invalid)
			if a != nil || !errors.Is(err, ErrFishingConfig) || s.Economy.TransactionSeq != 0 || !maps.Equal(bag, s.Economy.Bag) {
				t.Fatal("invalid mapping provided a claim authority or changed economy", err)
			}
		})
	}
	partial := fishingFixtureItems(cfg)
	delete(partial, pending.Species)
	for name, catalog := range map[string]map[string]FarmItem{
		"absent catalog":  nil,
		"empty catalog":   {},
		"missing species": partial,
	} {
		t.Run(name, func(t *testing.T) {
			s := New()
			bag := maps.Clone(s.Economy.Bag)
			a, err := newFishingAuthority(s, 1234, cfg, saved, catalog)
			if err != nil {
				t.Fatal("pending must load unchanged when a mapping is unavailable", err)
			}
			f, err := a.Session(s)
			if err != nil {
				t.Fatal(err)
			}
			event, err := f.Claim(s, pending.CastID)
			if !errors.Is(err, ErrFishingSpecies) || !reflect.DeepEqual(event, EconomyEvent{}) ||
				!reflect.DeepEqual(f.Progress(), saved) || s.Economy.TransactionSeq != 0 || !maps.Equal(bag, s.Economy.Bag) {
				t.Fatalf("unavailable mapping lost or granted catch: %+v %v", event, err)
			}
		})
	}
	s := New()
	catalog := fishingFixtureItems(cfg)
	want := catalog[pending.Species]
	a, err := newFishingAuthority(s, 1234, cfg, saved, catalog)
	if err != nil {
		t.Fatal(err)
	}
	// Subsequent UI/adapter mutation of the original map cannot retarget a
	// catch, remove its availability, or add a new grant to this session.
	catalog[pending.Species] = FlourItem
	clear(catalog)
	f, err = a.Session(s)
	if err != nil {
		t.Fatal(err)
	}
	before, flour := s.BagQty(want), s.BagQty(FlourItem)
	event, err := f.Claim(s, pending.CastID)
	if err != nil || event.Sequence != 1 || event.Transaction.EventKind != EventFishCaught ||
		!reflect.DeepEqual(event.Transaction.Outputs, []ItemAmount{{Item: want, Quantity: 1}}) ||
		s.BagQty(want) != before+1 || s.BagQty(FlourItem) != flour {
		t.Fatalf("caller map mutation changed authoritative catalog: %+v %v", event, err)
	}
}

func TestFishingNoEligibleSpeciesDoesNotConsumeCastOrClock(t *testing.T) {
	cfg, p, target := fishingFixture()
	for i := range cfg.Species {
		cfg.Species[i].FromMinute, cfg.Species[i].UntilMinute = 400, 410
	}
	for _, minute := range []int{399, 410, Day + 410} {
		s := New()
		s.Player, s.Minutes = p.Stance.Center(), minute
		f := fishingFixtureSession(t, s, cfg, FishingProgress{Rod: true, CastSerial: 3})
		progress, view, bag := f.Progress(), f.View(), maps.Clone(s.Economy.Bag)
		if err := f.Cast(s, p.ID, target, FishingInput{Facing: p.Facing, ActionDown: true}, FishingEasy, 7); !errors.Is(err, ErrFishingNoFish) ||
			!reflect.DeepEqual(progress, f.Progress()) || !reflect.DeepEqual(view, f.View()) ||
			!maps.Equal(bag, s.Economy.Bag) || s.Economy.TransactionSeq != 0 {
			t.Fatalf("ineligible minute %d altered sequence, clock or rewards: %v", minute, err)
		}
		// Start is inclusive. A rejected cast at the same tick did not
		// consume the clock, RNG serial or change the eventual roll.
		s.Minutes = 400
		fishingCast(t, f, s, p, target, FishingEasy, 7, true)
		pristine := New()
		pristine.Player, pristine.Minutes = s.Player, s.Minutes
		g := fishingFixtureSession(t, pristine, cfg, progress)
		fishingCast(t, g, pristine, p, target, FishingEasy, 7, true)
		if f.Progress().CastSerial != 4 || f.View().Deadline != g.View().Deadline || f.attempt.species != g.attempt.species {
			t.Fatal("rejected eligibility attempt changed next valid cast")
		}
	}
}

func TestFishingViewAndProgressDoNotChangeAnyPhase(t *testing.T) {
	cfg, p, target := fishingFixture()
	s := New()
	s.Player = p.Stance.Center()
	f := fishingFixtureSession(t, s, cfg, FishingProgress{Rod: true})
	observe := func(want FishingPhase) {
		t.Helper()
		beforeView, beforeProgress := f.View(), f.Progress()
		if beforeView.Phase != want {
			t.Fatalf("phase %v, wanted %v", beforeView.Phase, want)
		}
		beforeAttempt := f.attempt
		beforeWorld, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 20; i++ {
			view, progress := f.View(), f.Progress()
			if !reflect.DeepEqual(view, beforeView) || !reflect.DeepEqual(progress, beforeProgress) {
				t.Fatal("reading changed view, RNG serial or persistent data")
			}
			if view.Pending != nil {
				view.Pending.Quantity = 777
			}
			if progress.Pending != nil {
				progress.Pending.Species = "injected"
			}
			progress.CastSerial++
			progress.CooldownUntil[p.ID] = -10
			for id := range progress.Discovered {
				delete(progress.Discovered, id)
			}
			progress.Discovered["injected"] = true
		}
		afterWorld, err := json.Marshal(s)
		if err != nil || !slices.Equal(beforeWorld, afterWorld) || !reflect.DeepEqual(f.attempt, beforeAttempt) ||
			!reflect.DeepEqual(f.View(), beforeView) || !reflect.DeepEqual(f.Progress(), beforeProgress) {
			t.Fatalf("observation or snapshot mutation altered phase %v", want)
		}
	}
	observe(FishingIdle)
	fishingCast(t, f, s, p, target, FishingStandard, 10, true)
	observe(FishingWaiting)
	start := f.View().Deadline
	fishingAt(t, f, s, 11, p.Facing, false)
	fishingAt(t, f, s, start, p.Facing, false)
	observe(FishingBite)
	fishingAt(t, f, s, start+1, p.Facing, true)
	observe(FishingReeling)
	v := f.View()
	fishingAt(t, f, s, start+2, p.Facing, false)
	fishingAt(t, f, s, v.ReelTargetStart, p.Facing, true)
	fishingAt(t, f, s, v.Deadline, p.Facing, false)
	fishingAt(t, f, s, f.View().ReelTargetStart, p.Facing, true)
	observe(FishingPending)
	if _, err := f.Claim(s, f.View().Pending.CastID); err != nil {
		t.Fatal(err)
	}
	observe(FishingIdle)
}

func TestFishingLandRejectsRayNewlyObstructedAfterCast(t *testing.T) {
	cfg, p, target := fishingFixture()
	s := New()
	s.Player = p.Stance.Center()
	f := fishingFixtureSession(t, s, cfg, FishingProgress{Rod: true})
	fishingCast(t, f, s, p, target, FishingEasy, 0, true)
	wait := f.View().Deadline
	fishingAt(t, f, s, 1, p.Facing, false)
	// Simulate a real physical footprint appearing after cast; the stance
	// must still fit, so only the landing's fresh ray check rejects it.
	s.Objects = append(s.Objects, Object{Kind: Lamp, Foot: p.Stance.Add(-1, 0), SubRow: 3, SubCol: 2})
	s.mark(len(s.Objects) - 1)
	if !s.Fits(s.Player) || fishingCastClear(s, p, target) {
		t.Fatal("fixture did not isolate the native cast ray obstruction")
	}
	bag, seq := maps.Clone(s.Economy.Bag), s.Economy.TransactionSeq
	if err := f.Advance(s, wait, FishingInput{Facing: p.Facing, ActionDown: true}); !errors.Is(err, ErrFishingSpot) ||
		f.View().Phase != FishingIdle || f.Progress().CastSerial != 1 || f.Progress().Pending != nil ||
		len(f.Progress().CooldownUntil) != 0 || !maps.Equal(s.Economy.Bag, bag) || s.Economy.TransactionSeq != seq {
		t.Fatalf("landing through blocked ray gave a reward or consumed cooldown: %v", err)
	}
}
