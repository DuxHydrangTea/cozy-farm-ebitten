package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"reflect"
	"testing"
)

func TestTownWeatherRealBodyAndFixedBasinLens(t *testing.T) {
	var prev world.Camera
	for _, scene := range []string{"weather-town-clear", "weather-lanterns", "town-lanes"} {
		g := testDesktop()
		g.opt.Smoke = true
		g.opt.SmokeScene = scene
		if e := g.prepareSmokeFrame(); e != nil {
			t.Fatal(e)
		}
		if g.state.Area != farm.Town || g.state.Player != townWeatherFoot() || g.camera.Target != world.FountainPos {
			t.Fatal(scene, g.state.Player, g.camera)
		}
		if world.Blocks(world.Town, world.FountainPos.Add(world.Vec{Y: 150}), g.state.Player) {
			t.Fatal("nonwalkable screenshot actor", scene)
		}
		if prev.Zoom != 0 && g.camera != prev {
			t.Fatal("change in comparison lens")
		}
		prev = g.camera
	}
}
func TestSeasonalTerrainFixturesShareNormalFarmhouseLens(t *testing.T) {
	var camera world.Camera
	for j, name := range []string{"terrain-spring", "terrain-summer", "terrain-autumn", "terrain-winter", "terrain-hc"} {
		g := testDesktop()
		g.opt.Smoke = true
		g.opt.SmokeScene = name
		if e := g.prepareSmokeFrame(); e != nil {
			t.Fatal(e)
		}
		if g.state.Clock != 180 || g.state.Day != []int{1, 8, 15, 22, 1}[j] || g.state.Area != farm.Farm || g.highContrast != (j == 4) {
			t.Fatal(name, g.state.Day, g.state.Clock)
		}
		if j > 0 && g.camera != camera {
			t.Fatal("changing season moved the comparison lens", name)
		}
		camera = g.camera
	}
}
func TestCultivatedDrawOrderDoesNotReassignPlotOrTarget(t *testing.T) {
	g := testDesktop()
	g.opt.Smoke = true
	g.opt.SmokeScene = "cultivated-field"
	if e := g.prepareSmokeFrame(); e != nil {
		t.Fatal(e)
	}
	before := g.state
	rows, n := fieldRenderOrder(&g.state)
	id := -1
	seen := map[int]bool{}
	for _, i := range rows[:n] {
		k := world.FieldSlotID(&g.state.FieldCells, i)
		if k <= id || seen[i] {
			t.Fatal("field overlap/order", i, k, id)
		}
		id = k
		seen[i] = true
	}
	if n != 20 || !reflect.DeepEqual(before, g.state) {
		t.Fatal("render order corrupted farm")
	}
}
