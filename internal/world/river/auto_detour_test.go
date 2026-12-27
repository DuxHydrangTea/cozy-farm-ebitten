package river

import (
	"encoding/json"
	"math"
	"testing"

	"cozyfarm.local/golang/internal/world"
)

type detourWitness struct{ position, direction world.Vec }

// Search only a fixture's small actual collision neighborhood for an
// off-center legal approach to its real registered art/collision geometry.
func findDetourWitness(t *testing.T, center world.Vec, radius int, sweep detourSweep) detourWitness {
	t.Helper()
	for y := -radius; y <= radius; y++ {
		for x := -radius; x <= radius; x++ {
			for _, frac := range []float64{0, .25, .5, .75} {
				p := center.Add(world.Vec{X: float64(x) + frac, Y: float64(y) + frac})
				if !sweep(p, p) {
					continue
				}
				for _, dir := range [...]world.Vec{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}} {
					if sweep(p, p.Add(dir.Scale(.35))) {
						continue
					}
					if _, d := detourPlan(p, dir, sweep); d > 0 {
						return detourWitness{p, dir}
					}
				}
			}
		}
	}
	t.Fatal("no actual collision edge witness found")
	return detourWitness{}
}

func testDetourSurface(t *testing.T, s *State, witness detourWitness, interior bool) {
	t.Helper()
	set := func(p world.Vec) {
		if interior {
			s.Interior.Visit.Position = p
		} else {
			s.Player = p
		}
	}
	position := func() world.Vec {
		if interior {
			return s.InteriorPosition()
		}
		return s.Player
	}
	fits := s.Fits
	if interior {
		fits = s.InteriorFits
	}
	step := func(v, in world.Vec, run, allowed bool, a *DetourAssist) (world.Vec, bool) {
		if interior {
			return s.MoveInteriorWithDetour(v, in, run, allowed, a)
		}
		return s.MoveWithDetour(v, in, run, false, allowed, a)
	}
	set(witness.position)
	var a DetourAssist
	v := world.Vec{}
	dir := witness.direction
	count := 0
	maxSpeed := 1.75
	for i := 0; i < 180; i++ {
		before := position()
		var sidestep bool
		v, sidestep = step(v, dir, false, true, &a)
		if sidestep {
			count++
		}
		if !fits(position()) || math.Sqrt(world.Dist2(before, position())) > maxSpeed+1e-8 {
			t.Fatalf("penetration/overspeed at tick %d: %v -> %v", i, before, position())
		}
		delta := position().Sub(witness.position)
		if count > 0 && delta.X*dir.X+delta.Y*dir.Y >= 8 && !a.Active() {
			t.Logf("actual edge %v dir %v, %d assist ticks, forward progress %v", witness.position, dir, count, delta)
			break
		}
		if i == 179 {
			t.Fatalf("failed to advance around edge: %d assist ticks at %v", count, position())
		}
	}
	// Release during an assisted step: no auto sideways coast or stale path.
	set(witness.position)
	a.Reset()
	v, assisted := step(world.Vec{}, dir, false, true, &a)
	if !assisted || !a.Active() {
		t.Fatal("expected assist on held input")
	}
	before := position()
	v, assisted = step(v, world.Vec{}, false, true, &a)
	if assisted || a.Active() || v != (world.Vec{}) || position() != before {
		t.Fatal("release continued automatic movement", v, position(), before)
	}
	// Reversal immediately cancels the synthetic lateral direction.
	set(witness.position)
	v, assisted = step(world.Vec{}, dir, false, true, &a)
	if !assisted {
		t.Fatal("expected assisted step before reversal")
	}
	before = position()
	v, assisted = step(v, dir.Scale(-1), false, true, &a)
	delta := position().Sub(before)
	if assisted || a.Active() || delta.X*dir.Y-delta.Y*dir.X != 0 {
		t.Fatal("reversal retained lateral assist", delta)
	}
	// Explicit action/build disable must use old wall behavior (no lurch).
	set(witness.position)
	a.Reset()
	v = world.Vec{}
	for range 10 {
		v, assisted = step(v, dir, false, false, &a)
		if assisted || a.Active() {
			t.Fatal("disabled assist moved")
		}
	}
	if position() != witness.position {
		t.Fatal("disabled still detoured")
	}
}

func TestAutoDetourActualFarmTreeAndFence(t *testing.T) {
	s := New()
	// Use a legally placed fence away from the starter work area.
	s.Stock[Fence] += 1
	p := At(72, 100)
	if why := s.Place(Object{Kind: Fence, Foot: p}, -1, true); why != "" {
		t.Fatal("fixture fence placement", why)
	}
	testDetourSurface(t, s, findDetourWitness(t, p.Center(), 24, s.activeSweep), false)
	// Existing tree/house geometry is real (not a synthetic pixel mask).
	for _, o := range s.Objects {
		if o.IsTree() && o.Foot.Row > 100 && o.Foot.Col < 100 {
			testDetourSurface(t, s, findDetourWitness(t, o.Foot.Center(), 24, s.activeSweep), false)
			return
		}
	}
	t.Fatal("missing existing tree fixture")
}

func TestAutoDetourActualTownAndInterior(t *testing.T) {
	town := New()
	enterVillage(t, town)
	for r := 6; r < 18; r++ {
		for c := 4; c < 50; c++ {
			p := At(r, c).Center()
			if !town.Fits(p) {
				continue
			}
			for _, dir := range [...]world.Vec{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}} {
				if town.activeSweep(p, p.Add(dir.Scale(1))) {
					continue
				}
				if _, d := detourPlan(p, dir, town.activeSweep); d > 0 {
					// Find subpixel contact nearby for the first-step release regression.
					w := findDetourWitness(t, p, 8, town.activeSweep)
					testDetourSurface(t, town, w, false)
					goto room
				}
			}
		}
	}
	t.Fatal("no town fixture edge")
room:
	s := enterTestInterior(t)
	commitInterior(t, s, InteriorRequest{Operation: InteriorBuy, Decor: "test.bed"})
	commitInterior(t, s, InteriorRequest{Operation: InteriorPlace, Decor: "test.bed", X: 48, Y: 64})
	sweep := func(a, b world.Vec) bool { return interiorSweep(ActiveInteriorRoom(), s.Interior.Placements, a, b) }
	testDetourSurface(t, s, findDetourWitness(t, world.Vec{X: 56, Y: 72}, 24, sweep), true)
}

func TestAutoDetourBoundedWallAndSweptLeg(t *testing.T) {
	// A vertical wall across the entire allowed detour range must not
	// induce the side-walk of a distant wall follower.
	wall := func(a, b world.Vec) bool {
		return max(a.X, b.X) < 1 || min(a.X, b.X) > 5
	}
	if _, d := detourPlan(world.Vec{}, world.Vec{X: 1}, wall); d != 0 {
		t.Fatal("followed long wall")
	}
	// An open forward lane on the far side of a lateral barrier must
	// never count as a route: the actual lateral sweep crosses it.
	block := func(a, b world.Vec) bool {
		if min(a.Y, b.Y) < 3 && max(a.Y, b.Y) >= 3 {
			return false
		}
		return max(a.X, b.X) < 1 || min(a.Y, b.Y) >= 4
	}
	if _, d := detourPlan(world.Vec{}, world.Vec{X: 1}, block); d != 0 {
		t.Fatal("jumped lateral barrier")
	}
}

func TestAutoDetourAnalogAimAndNoSaveState(t *testing.T) {
	s := New()
	w := findDetourWitness(t, s.Objects[0].Door().Center(), 40, s.activeSweep)
	s.Player = w.position
	var a DetourAssist
	var v world.Vec
	n := 0
	for range 160 {
		before := s.Player
		var assisted bool
		v, assisted = s.MoveWithDetour(v, w.direction.Scale(.5), false, false, true, &a)
		if assisted {
			n++
		}
		if math.Sqrt(world.Dist2(before, s.Player)) > .875+1e-8 {
			t.Fatal("half stick exceeded speed")
		}
		if n > 3 {
			break
		}
	}
	if n == 0 {
		t.Fatal("proportional analogue did not assist")
	}
	// Save output only contains existing game state, not the controller.
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	a.Reset()
	again, err := json.Marshal(s)
	if err != nil || string(b) != string(again) {
		t.Fatal("assist reset changed saved state")
	}
	s.Player = w.position
	v = world.Vec{}
	for range 12 {
		var assisted bool
		v, assisted = s.MoveWithDetour(v, w.direction, false, true, true, &a)
		if assisted || a.Active() {
			t.Fatal("aiming initiated automatic detour")
		}
	}
}

func TestAutoDetourBridgeAndWaterStaySwept(t *testing.T) {
	s := new(State)
	sole := currentSole()
	start := world.Vec{X: 167*Tile + 8.5, Y: 55*Tile - float64(sole.Top) + .25}
	s.Player = start
	baseline := new(State)
	baseline.Player = start
	var a DetourAssist
	var v, bv world.Vec
	for range 40 {
		var assisted bool
		v, assisted = s.MoveWithDetour(v, world.Vec{X: 1}, true, false, true, &a)
		bv = baseline.MoveWithInertia(bv, world.Vec{X: 1}, true, false)
		if assisted || s.Player != baseline.Player || v != bv || !s.Fits(s.Player) {
			t.Fatal("ordinary bridge movement changed", s.Player, baseline.Player)
		}
	}
	// Probe the real north tip of the lake. Repeated held movement may
	// find a short legal sidestep or stop, but every swept step stays dry.
	p := At(80, 163)
	found := false
	for y := 2; y < Tile; y++ {
		q := world.Vec{X: float64((p.Col-2)*Tile) + .2345, Y: float64(p.Row*Tile+y) + .3789}
		if !s.Fits(q) || s.activeSweep(q, q.Add(world.Vec{X: 5 * Tile})) {
			continue
		}
		s.Player = q
		found = true
		break
	}
	if !found {
		t.Fatal("missing lake witness")
	}
	a.Reset()
	v = world.Vec{}
	for range 240 {
		old := s.Player
		v, _ = s.MoveWithDetour(v, world.Vec{X: 1}, true, false, true, &a)
		if !s.Fits(s.Player) || math.Sqrt(world.Dist2(old, s.Player)) > 2.9+1e-8 {
			t.Fatal("crossed water/overspeed", old, s.Player)
		}
		k := world.Vec{X: s.Player.X, Y: old.Y}
		if !s.activeSweep(old, k) || !s.activeSweep(k, s.Player) {
			t.Fatal("tunnelled through bank", old, s.Player)
		}
	}
}

func TestAutoDetourSeveralPixelsAndStableSide(t *testing.T) {
	s := New()
	s.Stock[Fence]++
	p := At(72, 100)
	if why := s.Place(Object{Kind: Fence, Foot: p}, -1, true); why != "" {
		t.Fatal(why)
	}
	center := p.Center()
	var witness detourWitness
	found := false
	for y := -20; y <= 20 && !found; y++ {
		for x := -20; x <= 20 && !found; x++ {
			for _, frac := range []float64{0, .25, .5, .75} {
				q := center.Add(world.Vec{X: float64(x) + frac, Y: float64(y) + frac})
				if !s.Fits(q) {
					continue
				}
				for _, dir := range [...]world.Vec{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}} {
					if s.activeSweep(q, q.Add(dir.Scale(.35))) {
						continue
					}
					if _, d := detourPlan(q, dir, s.activeSweep); d >= 5 {
						witness = detourWitness{q, dir}
						found = true
						break
					}
				}
				if found {
					break
				}
			}
		}
	}
	if !found {
		t.Fatal("missing several-pixel fence detour")
	}
	t.Logf("multi-pixel witness %v toward %v", witness.position, witness.direction)
	s.Player = witness.position
	var a DetourAssist
	var v world.Vec
	sign := 0.
	assistTicks := 0
	for i := 0; i < 120; i++ {
		before := s.Player
		var helped bool
		v, helped = s.MoveWithDetour(v, witness.direction, false, false, true, &a)
		if helped {
			assistTicks++
			d := s.Player.Sub(before)
			cross := d.X*witness.direction.Y - d.Y*witness.direction.X
			if cross == 0 || sign*cross < 0 {
				t.Fatal("oscillated near rail", cross, sign)
			}
			sign = cross
		}
		if !s.Fits(s.Player) {
			t.Fatal("penetrated rail")
		}
		d := s.Player.Sub(witness.position)
		if d.X*witness.direction.X+d.Y*witness.direction.Y >= 8 && !a.Active() {
			break
		}
		if i == 119 {
			t.Fatal("no forward progress")
		}
	}
	if assistTicks < 3 {
		t.Fatal("expected multiple safe sidesteps", assistTicks)
	}
}

func TestAutoDetourDoesNotRearmWithoutForwardProgress(t *testing.T) {
	// The first short flank is legal, but a second obstacle appears
	// beyond it before completion. A continual hold cannot chain a
	// second lateral plan without actual forward movement.
	s := new(State)
	p := world.Vec{}
	threshold := 6.
	sweep := func(a, b world.Vec) bool {
		return math.Max(a.X, b.X) < 1 || math.Min(a.Y, b.Y) >= threshold
	}
	var a DetourAssist
	var v world.Vec
	dir := world.Vec{X: 1}
	step := func() (world.Vec, bool) {
		return s.moveDetour(v, dir, false, true, false, &a, func() world.Vec { return p }, sweep, nil,
			func(x, y float64) { p = p.Add(world.Vec{X: x, Y: y}) }, func(world.Vec) world.Vec { return world.Vec{} })
	}
	v, helped := step()
	if !helped || !a.Active() {
		t.Fatal("first flank didn't start")
	}
	threshold = 16
	for range 180 {
		v, _ = step()
	}
	if p.X != 0 || p.Y > 6+1e-8 || p.Y < 5.9 || a.Active() {
		t.Fatal("chained a second sidestep without forward progress", p)
	}
}

func TestAutoDetourPreservesOrdinaryDiagonalSlide(t *testing.T) {
	a, b := New(), New()
	p := a.Objects[0].Door().Center()
	p.Y -= 8
	a.Player, b.Player = p, p
	v := world.Vec{X: 1, Y: -1}
	var assist DetourAssist
	got, helped := a.MoveWithDetour(v, v, false, false, true, &assist)
	ref := b.MoveWithInertia(v, v, false, false)
	if helped || assist.Active() || got != ref || a.Player != b.Player {
		t.Fatal("changed normal diagonal wall slide")
	}
}

// Reproduce the fishing guide's real town shoreline overshoot exactly,
// with and without assist. Water is not a prop to steer around.
func TestAutoDetourPreservesFishingShoreOvershoot(t *testing.T) {
	a, b := New(), New()
	enterVillage(t, a)
	enterVillage(t, b)
	start := At(35, 119).Center()
	a.Player, b.Player = start, start
	var assist DetourAssist
	var v, bv world.Vec
	for i := 0; i < 60; i++ {
		var helped bool
		v, helped = a.MoveWithDetour(v, world.Vec{Y: -1}, false, false, true, &assist)
		bv = b.MoveWithInertia(bv, world.Vec{Y: -1}, false, false)
		if helped || a.Player != b.Player || v != bv || assist.Active() {
			t.Fatal("shoreline movement changed at tick", i, a.Player, b.Player)
		}
	}
	if Locate(a.Player) != At(31, 119) || a.FishingCanIntroduce(FishingInput{Facing: FishNorth}) {
		t.Fatal("fishing guide no longer overshoots reliably", a.Player)
	}
}
