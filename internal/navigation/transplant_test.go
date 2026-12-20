package navigation

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"math"
	"testing"
)

func transplantFarm() (g farm.State, b Board, m Marker) {
	g = farm.New()
	g.Level = 2
	g.Player = g.PlotPos(1)
	g.Plots[1] = farm.Plot{Crop: farm.CropBerry, Growth: math.Nextafter(.5, 1), Fertilized: true}
	b = Board{Filter: All, Plot: 1}
	m = Marker{Target: farm.Target{Kind: "plot", Index: 1}, Crop: farm.CropBerry}
	return
}
func TestTransplantPreciseAndNoOtherWorldMutation(t *testing.T) {
	g, b, m := transplantFarm()
	orig := g
	v := BeginTransplant(&g, b)
	if !v.Active || v.From != 1 || v.To != -1 || v.Commit(&g, &b, &m) || !v.Direction(&g, 1, 0) || v.To != 2 || g != orig {
		t.Fatal("review not read-only")
	}
	if !v.Commit(&g, &b, &m) || v.Active || b.Plot != 2 || m.Target.Kind != "" {
		t.Fatal("commit")
	}
	want := orig
	want.Plots[2], want.Plots[1] = orig.Plots[1], farm.Plot{}
	if g != want || v.Commit(&g, &b, &m) {
		t.Fatal("repeat, inventory or precision lost")
	}
}
func TestTransplantCancelsChangedWitness(t *testing.T) {
	for key, change := range map[string]func(*farm.State, *Board){"day": func(g *farm.State, b *Board) { g.Day++ }, "ripe": func(g *farm.State, b *Board) { g.Plots[1].Growth = 1 }, "fert": func(g *farm.State, b *Board) { g.Plots[1].Fertilized = false }, "distant": func(g *farm.State, b *Board) { g.Player.X += 33 }, "occupied": func(g *farm.State, b *Board) { g.Plots[2] = farm.Plot{Crop: farm.CropWheat} }, "town": func(g *farm.State, b *Board) { g.Area = farm.Town }, "other": func(g *farm.State, b *Board) { b.Plot = 3 }, "pens": func(g *farm.State, b *Board) { b.Filter = Pens }, "moved-slot": func(g *farm.State, b *Board) { world.SetFieldSlotID(&g.FieldCells, 2, world.FieldID(23, 28)) }} {
		t.Run(key, func(t *testing.T) {
			g, b, m := transplantFarm()
			v := BeginTransplant(&g, b)
			if !v.Pick(&g, 2) {
				t.Fatal("setup")
			}
			change(&g, &b)
			s := g
			if v.Commit(&g, &b, &m) || s != g {
				t.Fatal("stale changed game")
			}
		})
	}
}
func TestTransplantUsesRelocatedSlotsAndBothRadii(t *testing.T) {
	g, b, m := transplantFarm()
	world.SetFieldSlotID(&g.FieldCells, 1, world.FieldID(41, 31))
	world.SetFieldSlotID(&g.FieldCells, 4, world.FieldID(41, 32))
	g.Player = g.PlotPos(1)
	v := BeginTransplant(&g, b)
	if v.Available(&g, 2) || !v.Direction(&g, 0, 1) || v.To != 4 {
		t.Fatal("assumed array adjacency")
	}
	g.Player.Y -= 16
	if !v.Available(&g, 4) {
		t.Fatal("inclusive reach")
	}
	g.Player.Y -= .0001
	s := g
	if v.Commit(&g, &b, &m) || s != g {
		t.Fatal("outside second radius")
	}
}
