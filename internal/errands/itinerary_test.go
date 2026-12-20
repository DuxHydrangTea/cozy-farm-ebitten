package errands

import (
	"math"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

func settle(t *testing.T, d *Plan, g *farm.State) int {
	t.Helper()
	for n := 0; n < 39; n++ {
		if !d.Pump(g) {
			return n
		}
	}
	t.Fatal("planner did not reach fixed point in 39 ticks")
	return -1
}
func TestErrandFarmMarketBedUsesRealGateSpawns(t *testing.T) {
	g := farm.New()
	before := g
	d := Plan{Back: Bed}
	d.Toggle(Seeds)
	d.Toggle(Market)
	d.Shift(Market, -1)
	d.Toggle(Seeds)
	if got := settle(t, &d, &g); got != 4 {
		t.Fatalf("expected four distinct legs, got %d", got)
	}
	v := d.Trip(&g)
	first := join(leg(world.Farm, g.Player, world.GateFarm), leg(world.Town, world.TownStart, node(&g, int(Market))))
	back := join(leg(world.Town, node(&g, int(Market)), world.GateTown), leg(world.Farm, world.FarmReturn, world.BedPos))
	if v.Arrivals[0] != first || v.Return != back || math.Abs(v.Total.Distance-first.Distance-back.Distance) > .001 || g != before {
		t.Fatal(v)
	}
	if settle(t, &d, &g) != 0 {
		t.Fatal("stable origin should not recompute")
	}
	g.Player.X++
	if settle(t, &d, &g) != 1 {
		t.Fatal("farm move should only recompute origin farm leg")
	}
	g.Area = farm.Town
	g.Player = world.TownStart
	if got := settle(t, &d, &g); got != 1 {
		t.Fatalf("area change must discard town start but not static routes, got %d", got)
	}
	stationary := d.cache
	g.Clock = 409
	if settle(t, &d, &g) != 0 || d.cache != stationary {
		t.Fatal("clock invalidated static geometry")
	}
}
func TestOptimalIsPreviewUntilApplyAndSkipsDone(t *testing.T) {
	g := farm.New()
	g.Area = farm.Town
	d := Plan{Shortest: true}
	d.Toggle(Market)
	d.Toggle(Animals)
	d.Toggle(Seeds)
	d.Mark(Animals)
	d.cache.town[0][Market] = Leg{Found, 50}
	d.cache.town[0][Seeds] = Leg{Found, 15}
	d.cache.town[Market][Seeds] = Leg{Found, 12}
	d.cache.town[Seeds][Market] = Leg{Found, 10}
	before := d.Progress
	cmp := d.Compare(&g)
	if !cmp.CanApply || cmp.Best.Distance != 25 || cmp.Order[0] != Seeds || d.Progress != before {
		t.Fatal(cmp, d.Progress)
	}
	d.Back = Farm
	d.cache.town[Seeds][gate] = Leg{Found, 5}
	d.cache.town[Market][gate] = Leg{Found, 100}
	if c := d.Compare(&g); c.CanApply || c.Order[0] != Market || c.Best.Distance != 67 {
		t.Fatal("return should change best last stop", c)
	}
	d.cache.town[Market][gate] = Leg{Found, 42}
	if c := d.Compare(&g); c.Order[0] != Seeds || c.CanApply {
		t.Fatal("tie must be deterministic, not propose reorder", c)
	}
	d.Back = Stay
	if !d.ApplyBest(&g) || d.Order != ([5]Stop{Seeds, Animals, Market}) || !d.Done[Animals] || d.ApplyBest(&g) {
		t.Fatal("apply must leave completed slot in place", d.Progress)
	}
	if !d.Mark(Animals) || d.Done[Animals] || d.Mark(Recipes) {
		t.Fatal("only selected stops can be toggled done")
	}
}
func TestClearRestoreDirectReturnAndTimeCap(t *testing.T) {
	g := farm.New()
	d := Plan{Back: Bed, Sprint: true, Shortest: true}
	d.Toggle(Seeds)
	d.Toggle(Market)
	d.Mark(Seeds)
	d.Focus = Seeds
	prior := d.Progress
	if !d.ClearOrRestore() || !d.CanRestore() || d.Next() != None || !d.Sprint || !d.Shortest || d.Back != Bed {
		t.Fatal("clear changed preferences")
	}
	settle(t, &d, &g)
	if d.Trip(&g).Total != leg(world.Farm, g.Player, world.BedPos) {
		t.Fatal("no town detour allowed")
	}
	if !d.ClearOrRestore() || d.Progress != prior || d.CanRestore() || d.Next() != Market {
		t.Fatal("restore discarded done/order/focus")
	}
	d.ClearOrRestore()
	d.Toggle(Tools)
	if d.CanRestore() || d.Next() != Tools {
		t.Fatal("cannot resurrect stale itinerary")
	}
	d.ClearOrRestore()
	g.Area = farm.Town
	g.Player = world.TownStart
	settle(t, &d, &g)
	home := join(leg(world.Town, g.Player, world.GateTown), leg(world.Farm, world.FarmReturn, world.BedPos))
	if d.Trip(&g).Return != home {
		t.Fatal("return-only town trip", d.Trip(&g))
	}
	step := Leg{Found, world.WalkingSpeed}
	d.Sprint = false
	if t0, dark := d.Arrival(farm.Dusk-1, step); t0 != farm.Dusk || !dark {
		t.Fatal(t0, dark)
	}
	d.Sprint = true
	if t0, dark := d.Arrival(farm.Dusk-1, step); t0 >= farm.Dusk || dark {
		t.Fatal(t0, dark)
	}
	if t0, _ := d.Arrival(farm.DayLength, step); t0 != farm.DayLength {
		t.Fatal(t0)
	}
	if d.Seconds(Leg{State: NoPath}) != -1 {
		t.Fatal("unreachable shouldn't look instantaneous")
	}
}
func TestAllFiveBoundedAndDirectionalFaults(t *testing.T) {
	g := farm.New()
	g.Area = farm.Town
	g.Player = world.TownStart
	before := g
	d := Plan{Back: Bed, Shortest: true}
	for s := Seeds; s <= Recipes; s++ {
		d.Toggle(s)
	}
	if n := settle(t, &d, &g); n != 31 {
		t.Fatalf("expected 5 entries + 20 directed pairs + 5 returns + bed = 31, got %d", n)
	}
	v := d.Trip(&g)
	c := d.Compare(&g)
	if v.Total.State != Found || c.Best.State != Found || c.Best.Distance > v.Total.Distance+.001 || g != before {
		t.Fatalf("bad preview %+v %+v", v, c)
	}
	cache := d.cache
	d.Sprint = true
	g.Clock += 1
	if d.Pump(&g) || d.cache != cache {
		t.Fatal("speed and clock should only change estimates")
	}
	g.Player = world.Vec{}
	settle(t, &d, &g)
	failed := d.Trip(&g)
	if failed.Total.State != NoPath || failed.Fault.Kind != "counter" || failed.Fault.To != Seeds || failed.Arrivals[1].State != NotReached || d.Compare(&g).CanApply {
		t.Fatal("invented or mislabelled inaccessible leg", failed)
	}
}

func TestUnreachableCurrentOrderIsNotAutoApplied(t *testing.T) {
	g := farm.New()
	g.Area = farm.Town
	d := Plan{Shortest: true}
	d.Toggle(Market)
	d.Toggle(Seeds)
	d.cache.town[0][Market] = Leg{State: NoPath}
	d.cache.town[0][Seeds] = Leg{Found, 3}
	d.cache.town[Seeds][Market] = Leg{Found, 4}
	d.cache.town[Market][Seeds] = Leg{Found, 5}
	before := d.Progress
	c := d.Compare(&g)
	if !c.Alternate || c.CanApply || c.Order[0] != Seeds || d.ApplyBest(&g) || d.Progress != before {
		t.Fatalf("unreachable current order should describe alternate without apply: %+v", c)
	}
}
