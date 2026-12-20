package navigation

import (
	"math"
	"reflect"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

func replay(t *testing.T, a Area, start Vec, r Route) Vec {
	t.Helper()
	if !r.Found || r.Expanded > cells {
		t.Fatalf("no usable route: %+v", r)
	}
	pos := start
	for _, p := range r.Points {
		if !Clear(a, pos, p) {
			t.Fatalf("blocked segment %v -> %v", pos, p)
		}
		n := int(math.Ceil(length(pos, p)/6)) + 1
		origin := pos
		for i := 1; i <= n; i++ {
			want := origin.Add(p.Sub(origin).Scale(float64(i) / float64(n)))
			pos = world.Slide(a, pos, want.Sub(pos))
			if length(pos, want) > .002 {
				t.Fatalf("route clipped solid %v vs %v", pos, want)
			}
		}
	}
	return pos
}
func TestObstacleDetoursAndBounds(t *testing.T) {
	for _, c := range []struct {
		name string
		area Area
		a, b Vec
	}{
		{"farmhouse", world.Farm, world.BedPos.Add(Vec{Y: -100}), world.BedPos.Add(Vec{Y: 38})},
		{"stall", world.Town, world.Stalls[0].Add(Vec{Y: -65}), world.Stalls[0].Add(Vec{Y: 52})},
		{"fountain", world.Town, world.FountainPos.Add(Vec{X: -95}), world.FountainPos.Add(Vec{X: 95})},
	} {
		t.Run(c.name, func(t *testing.T) {
			if Clear(c.area, c.a, c.b) {
				t.Fatal("fixture did not cross solid")
			}
			r := Find(c.area, c.a, c.b)
			if len(r.Points) < 2 {
				t.Fatal(r)
			}
			if p := replay(t, c.area, c.a, r); length(p, c.b) > .001 {
				t.Fatal(p)
			}
			if r2 := Find(c.area, c.a, c.b); !reflect.DeepEqual(r, r2) {
				t.Fatal("nondeterministic path")
			}
		})
	}
	for _, p := range []Vec{{}, {X: math.NaN(), Y: 100}, {X: math.Inf(1), Y: 100}} {
		if Find(world.Farm, p, world.GateFarm).Found || Find(world.Farm, world.GateFarm, p).Found && p != (Vec{}) {
			t.Fatal(p)
		}
	}
	if Find(75, world.GateFarm, world.GateFarm).Found {
		t.Fatal("invalid area")
	}
}
func TestGatePinAndStallFront(t *testing.T) {
	g := farm.New()
	s := g
	var n Guidance
	n.SetPin(Pin{Place: Seeds})
	n.ToggleLine()
	n.Refresh(&g, 0, false)
	if n.goal != world.GateFarm || g != s {
		t.Fatal("routing must target gate without side effects")
	}
	replay(t, world.Farm, g.Player, n.Path)
	g.Area = farm.Town
	g.Player = world.GateTown
	n.Refresh(&g, 0, false)
	p := world.Stalls[0].Add(Vec{Y: 52})
	if n.goal != p || n.Pin.Place != Seeds {
		t.Fatal("wrong current leg")
	}
	replay(t, world.Town, g.Player, n.Path)
	if next, pl, ok := n.Pin.Target(&g); !ok || pl != Seeds || next != world.Stalls[0] {
		t.Fatal("pin dot is stall, not entrance")
	}
	g.Player = p
	n.Refresh(&g, .31, false)
	if _, reached, ok := n.Path.Estimate(world.Town, g.Player); !ok || !reached {
		t.Fatal("standing at counter should be reached")
	}
	n.SetPin(Pin{})
	n.Refresh(&g, 0, false)
	if n.Path.Found || !n.WalkLine {
		t.Fatal("clearing pin must not switch off user setting")
	}
}
func TestVisitExactAndSeparateFromPin(t *testing.T) {
	g := farm.New()
	g.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	g.Plots[2] = farm.Plot{Crop: farm.CropBerry, Growth: 1}
	g.Inv[farm.Wheat] = farm.InventoryLimit
	before := g
	n := Guidance{Pin: Pin{Place: Mira}}
	b := Board{Filter: All, Plot: 4}
	v := PlanVisit(&g, false)
	if !v.Route.Found || v.Mark.Target != (farm.Target{Kind: "plot", Index: 2}) || g.TargetAt(v.Approach, false) != v.Mark.Target || v.Candidates > 36 {
		t.Fatalf("wrong visit: %+v", v)
	}
	replay(t, world.Farm, g.Player, v.Route)
	if !n.ApplyVisit(&g, &b) || b.Filter != Ready || b.Plot != 2 || n.Pin.Place != Mira || g != before {
		t.Fatal("visit must only set session selection+mark")
	}
	g.Player = v.Approach
	v = PlanVisit(&g, false)
	if !v.Route.Found || len(v.Route.Points) != 0 || v.Approach != g.Player {
		t.Fatal("already at exact interaction")
	}
	g.Inv[farm.Berry] = farm.InventoryLimit
	mark := n.Mark
	b0 := b
	if n.ApplyVisit(&g, &b) || mark != n.Mark || b != b0 {
		t.Fatal("failed visit changed prior choice")
	}
	n.Refresh(&g, 0, false)
	if n.Mark != mark {
		t.Fatal("still valid when bag is full")
	}
	g.Plots[2].Crop = farm.CropMelon
	n.Refresh(&g, 0, false)
	if n.Mark.Target.Kind != "" || n.Pin.Place != Mira {
		t.Fatal("changed crop invalidates only temporary marker")
	}
	g.Area = farm.Town
	if v := PlanVisit(&g, false); v.Route.Found {
		t.Fatal("farm read-only board cannot visit from town")
	}
}
func TestMovedPlotAndExactMarkerHit(t *testing.T) {
	g := farm.New()
	g.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	m := Marker{farm.Target{Kind: "plot", Index: 0}, farm.CropWheat}
	old, _ := m.Point(&g)
	for cell := 1; cell <= 592; cell++ {
		g.FieldCells[0] = cell
		p, _ := m.Point(&g)
		if p != old && g.TargetAt(p, false) == m.Target && open(world.Farm, p) {
			break
		}
	}
	p, ok := m.Point(&g)
	if !ok || p == old {
		t.Fatal("test fixture did not move plot")
	}
	v := PlanVisit(&g, false)
	if !v.Route.Found || v.Mark != m || g.TargetAt(v.Approach, false) != m.Target {
		t.Fatal("did not follow actual live layout", p, v)
	}
	if !FlagHit(p, p.Add(Vec{X: 24, Y: -39})) || !FlagHit(p, p.Add(Vec{X: 12, Y: -28})) || FlagHit(p, p) || FlagHit(p, p.Add(Vec{X: 38, Y: -39})) {
		t.Fatal("overbroad or missing flag hit")
	}
}
func TestPensAndSharedBagSpace(t *testing.T) {
	g := farm.New()
	g.Level = 4
	g.Animals[0] = farm.Animal{Kind: farm.Chicken, Progress: 1}
	g.Animals[1] = farm.Animal{Kind: farm.Duck, Progress: 1}
	g.Inv[farm.Fertilizer] = 998
	v := Inspect(&g)
	if v.AnimalReady != 2 || v.AnimalCollectible != 1 {
		t.Fatal(v)
	}
	g.Inv[farm.Egg] = 999
	visit := PlanVisit(&g, true)
	if !visit.Route.Found || visit.Mark.Target != (farm.Target{Kind: "pen", Index: farm.Duck}) || g.TargetAt(visit.Approach, false) != visit.Mark.Target || visit.Candidates > 45 {
		t.Fatal(visit)
	}
	replay(t, world.Farm, g.Player, visit.Route)
	n := Guidance{Pin: Pin{Place: Mira}}
	b := Board{Filter: Pens, Pen: 1}
	if !b.Nearest(&g) || b.Pen != 2 || n.Mark.Target.Kind != "" {
		t.Fatal("nearest only selects")
	}
	if !n.ApplyVisit(&g, &b) {
		t.Fatal()
	}
	g.Inv[farm.Fertilizer] = 999
	if n.ApplyVisit(&g, &b) {
		t.Fatal("fertilizer must also fit")
	}
	if _, ok := n.Mark.Point(&g); !ok {
		t.Fatal("ready but blocked mark must last")
	}
	g.Animals[1] = farm.Animal{Kind: farm.Duck}
	n.Refresh(&g, 0, false)
	if n.Mark.Target.Kind != "" {
		t.Fatal("stale pen mark")
	}
}
func TestFiltersAndSameItemSpace(t *testing.T) {
	g := farm.New()
	g.Level = 4
	for _, i := range []int{0, 12, 27} {
		g.Plots[i] = farm.Plot{Crop: farm.CropBerry, Growth: 1}
	}
	g.Inv[farm.Berry] = 998
	g.Plots[10] = farm.Plot{Crop: farm.CropWheat, Growth: .4}
	v := Inspect(&g)
	if v.Ready != 3 || v.Collectible != 1 || v.Growing != 1 {
		t.Fatal(v)
	}
	b := Board{Filter: Ready}
	b.Move(&v, 1, 0)
	if b.Plot != 12 {
		t.Fatal("filtered fallback needs nearest on requested side", b)
	}
	b.Filter = Growing
	b.Normalize(&v)
	if b.Plot != 10 {
		t.Fatal(b)
	}
	b.Filter = Blocked
	b.Normalize(&v)
	if b.Plot != -1 {
		t.Fatal("no results must not select hidden item")
	}
}
