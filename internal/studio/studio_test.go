package studio

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
	"math"
	"testing"
)

func TestFarmSubjectsMatchRipeStockAndMover(t *testing.T) {
	g := farm.New()
	g.Level = 4
	g.Animals = [20]farm.Animal{}
	a := Subjects(&g, -1)
	if a[0].Point != world.BedPos || a[3].Point != world.ProcessPos || a[2].EN != "Duck pond" {
		t.Fatal(a)
	}
	g.Plots[5] = farm.Plot{Crop: farm.CropBerry, Growth: .4}
	g.Plots[7] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	g.Inv[farm.Wheat] = farm.InventoryLimit
	g.FieldCells[7] = g.FieldCells[22]
	g.FieldCells[22] = 0
	if got := Subjects(&g, -1)[1]; got.EN != "Ripe crops" || got.Point != g.PlotPos(7) {
		t.Fatal(got, g.PlotPos(7))
	}
	g.Plots[7] = farm.Plot{}
	if Subjects(&g, -1)[1].Point != g.PlotPos(5) {
		t.Fatal("not planted bounds")
	}
	g.Animals[0] = farm.Animal{Kind: farm.Cow}
	g.Animals[1] = farm.Animal{Kind: farm.Cow}
	g.Animals[2] = farm.Animal{Kind: farm.Sheep, Progress: 1}
	before := g
	if got := Subjects(&g, -1)[2]; got.EN != "Sheep pen" || got.Point != world.PenPos(farm.Sheep) || g != before {
		t.Fatal(got)
	}
}
func TestTownFairTrackedSubjectDayBoundaries(t *testing.T) {
	g := farm.New()
	g.Area = farm.Town
	g.Day = 7
	g.Clock = 119
	if Subjects(&g, -1)[0].Point != world.FountainPos {
		t.Fatal("early fair")
	}
	g.Clock = 120
	p := town.Positions(g.Day, g.Clock)
	s := Subjects(&g, 1)
	if s[0].EN != "Festival guests" || s[0].Point != p[0].Add(p[1]).Scale(.5) || s[2].Point != p[1] {
		t.Fatal(s)
	}
	g.Clock = 420
	s = Subjects(&g, -1)
	if s[0].EN != "Fountain Plaza" || s[2].EN != "Seed Shop" {
		t.Fatal("late fair/stale favor")
	}
}
func TestStudioCameraOriginalBoundsAndPreviewNoGameWrite(t *testing.T) {
	g := farm.New()
	orig := g
	c := world.Camera{Target: world.Vec{X: 800, Y: 500}, Zoom: 1.5}
	v := Begin(c, 960, 600)
	v.Adjust(960, 600, 0, 0, 0, 0, 0, true, false)
	if math.Abs(v.Camera.Zoom-1.63) > .00001 {
		t.Fatal(v.Camera.Zoom)
	}
	v.CycleSubject(&g, -1, 960, 600)
	v.Adjust(960, 600, .2, 1, 0, 0, 0, false, false)
	if v.Anchor != -1 {
		t.Fatal("manual pan retained wrong subject")
	}
	for i := 0; i < 20; i++ {
		v.Adjust(960, 600, 1, 0, 0, 1, 1, true, false)
	}
	if v.Camera.Zoom != 2.8 {
		t.Fatal("zoom clamp")
	}
	v.Sky = 4
	v.Light = 3
	if v.LightClock(140) != 463 {
		t.Fatal("preview clock")
	}
	v.Reset(960, 600)
	if v.Anchor != -1 || v.Camera.Target != c.Target || v.Camera.Zoom != c.Zoom || v.Light != 3 || v.Sky != 4 || g != orig {
		t.Fatal(v.Camera, g)
	}
}
