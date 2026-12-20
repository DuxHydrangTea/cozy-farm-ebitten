package farm

import (
	"cozyfarm.local/golang/internal/world"
	"math"
	"testing"
)

func TestDefaultReference(t *testing.T) {
	g := New()
	if g.Day != 1 || g.Clock != 0 || g.Coins != 24 || g.Player != (Vec{X: 285, Y: 420}) || g.SelectedItem() != Hands || g.Inv[WheatSeed] != 6 {
		t.Fatalf("bad fresh state: %+v", g)
	}
	for i, n := range []int{6, 12, 20, 28, 36} {
		if PlotCapacity(i) != n {
			t.Fatal(i)
		}
	}
	for i, r := range []float64{0, 84, 102, 114, 110, 96, 112, 118} {
		if Rule(i).Seconds != r {
			t.Fatal(i)
		}
	}
}
func TestFarmDayThroughWorld(t *testing.T) {
	g := New()
	g.Player = g.PlotPos(0)
	g.Slot = 1
	if g.Target().Kind != "plot" || g.Target().Index != 0 || g.Interact(false) != "Seed planted." {
		t.Fatal("no keyboard plot at original spot")
	}
	if g.Inv[WheatSeed] != 5 || g.Plots[0].Crop != CropWheat {
		t.Fatal("seed once")
	}
	g.Step(84)
	if g.Plots[0].Growth != 1 {
		t.Fatal(g.Plots[0])
	}
	g.Interact(false)
	if g.Inv[Wheat] != 1 || g.Plots[0] != (Plot{}) {
		t.Fatal("harvest")
	}
	g.Player = BedPos
	if g.Sleep() {
		t.Fatal("daytime sleep")
	}
	g.Step(600)
	g.Player.X += 90
	if g.Sleep() {
		t.Fatal("remote sleep")
	}
	g.Player = BedPos
	if !g.Sleep() || g.Day != 2 || g.Clock != 0 || g.Inv[Wheat] != 1 {
		t.Fatal("night")
	}
}
func TestDaylightBoundaryAndLastDay(t *testing.T) {
	g := New()
	g.Clock = 479
	g.Plots[0] = Plot{Crop: CropWheat}
	g.Step(500)
	if math.Abs(g.Plots[0].Growth-1./84) > 1e-8 || g.Clock != 600 {
		t.Fatal(g)
	}
	g.Day = LastDay
	g.Player = BedPos
	old := g
	if g.Sleep() || g != old {
		t.Fatal("terminal night mutated")
	}
}
func TestRelocatableFieldAndRollback(t *testing.T) {
	for id := 0; id < 592; id++ {
		g := New()
		p := g.PlotPos(36 + id)
		tgt := g.TargetAt(p, true)
		if tgt.Kind != "plot" {
			t.Fatal(id)
		}
		g.FieldWork(tgt.Index, WheatSeed, false)
		if g.Inv[WheatSeed] != 5 {
			t.Fatal(id)
		}
		slot := g.TargetAt(p, true).Index
		if slot >= 6 || g.Plots[slot].Crop != CropWheat || g.PlotPos(slot) != p {
			t.Fatal(id, slot)
		}
	}
	g := New()
	target := 36 + world.FieldID(39, 33)
	g.Inv[WheatSeed] = 4
	before := g
	g.FieldWork(target, WheatSeed, true)
	if g != before {
		t.Fatal("batch shortfall relocated slots or spent items")
	}
	g.Inv[WheatSeed] = 5
	g.FieldWork(target, WheatSeed, true)
	planted := 0
	for _, p := range g.Plots {
		if p.Crop != 0 {
			planted++
		}
	}
	if planted != 5 || g.Inv[WheatSeed] != 0 {
		t.Fatal("batch plant")
	}
	g.Step(84)
	g.Inv[Wheat] = 998
	before = g
	g.FieldWork(target, Hands, true)
	if g != before {
		t.Fatal("capacity spill")
	}
	g.Inv[Wheat] = 994
	g.FieldWork(target, Hands, true)
	if g.Inv[Wheat] != 999 {
		t.Fatal("aggregate exact harvest")
	}
}
func TestSeasonAndCompanion(t *testing.T) {
	g := New()
	g.Inv[BerrySeed] = 1
	g.Day = 8
	old := g
	g.FieldWork(0, BerrySeed, false)
	if g != old {
		t.Fatal("out-of-season")
	}
	g.Day = 1
	g.Level = 2
	g.Plots[0] = Plot{Crop: CropWheat, Growth: .4}
	g.FieldWork(1, BerrySeed, false)
	if g.Plots[1].Growth != .1 {
		t.Fatal("companion")
	}
	g.Plots[1] = Plot{Crop: CropBerry, Growth: 1, Fertilized: true}
	g.FieldWork(1, Hands, false)
	if g.Plots[1] != (Plot{Crop: CropBerry, Growth: .35}) || g.Inv[Berry] != 1 {
		t.Fatal("fertilized berry regrowth")
	}
	g.Plots[1] = Plot{Crop: CropWheat, Growth: 1, Fertilized: true}
	n := g.Inv[WheatSeed]
	g.FieldWork(1, Hands, false)
	if g.Inv[WheatSeed] != n+1 {
		t.Fatal("wheat seed refund")
	}
}
func TestEmergencySeedHonorsChestAndFunds(t *testing.T) {
	g := New()
	g.Coins = 0
	g.Inv[WheatSeed] = 0
	g.Stash[BerrySeed] = 1
	if g.EmergencySeed() {
		t.Fatal("chest ignored")
	}
	g.Stash[BerrySeed] = 0
	g.Inv[Fertilizer] = 1
	if g.EmergencySeed() {
		t.Fatal("sale revenue ignored")
	}
	g.Inv[Fertilizer] = 0
	if !g.EmergencySeed() {
		t.Fatal("seed recovery")
	}
	g.FieldWork(0, WheatSeed, false)
	if g.Plots[0].Crop != CropWheat || g.Inv[WheatSeed] != 0 || g.EmergencySeed() {
		t.Fatal("recovery spent or repeated")
	}
}
func TestPenStockAndPending(t *testing.T) {
	g := New()
	g.AddAnimal(Chicken)
	g.AddAnimal(Chicken)
	if g.AddAnimal(Chicken) {
		t.Fatal("level zero limit")
	}
	g.Inv[Wheat] = 1
	old := g
	g.WorkPen(Chicken, Hands, true)
	if g != old {
		t.Fatal("partial batch")
	}
	g.Inv[Wheat] = 2
	g.WorkPen(Chicken, Hands, true)
	if g.Inv[Wheat] != 0 || g.Animals[0].Feed != 64 {
		t.Fatal("ration")
	}
	g.Clock = 479
	g.Step(600)
	if g.Animals[0].Feed != 63 {
		t.Fatal("grew overnight")
	}
	g.Player = BedPos
	g.Sleep()
	g.Step(63)
	g.Inv[Fertilizer] = 998
	old = g
	g.WorkPen(Chicken, Hands, true)
	if g != old {
		t.Fatal("bulk needs both slots")
	}
	g.WorkPen(Chicken, Hands, false)
	if g.Inv[Egg] != 1 || g.Inv[Fertilizer] != 999 || g.Animals[0].Progress != 0 || g.Animals[1].Progress != 1 {
		t.Fatal("exact paired reward")
	}
}
func TestMotionAndTargets(t *testing.T) {
	g := New()
	g.Player = Vec{X: 800, Y: 500}
	g.Move(1, 1, .1, false, false)
	if math.Abs(math.Hypot(g.Player.X-800, g.Player.Y-500)-23) > 1e-5 || !g.Walking {
		t.Fatal("normalized diagonal")
	}
	g.Player = Vec{X: 250, Y: 325}
	g.Move(0, -1, 1, false, false)
	if g.Player.Y < 299 || g.Target().Kind != "bed" {
		t.Fatal("house collision")
	}
	g.Player = FarmGate
	g.Interact(false)
	if g.Area != Town || g.Player != TownStart {
		t.Fatal("town arrival")
	}
	g.Player = TownGate
	g.Interact(false)
	if g.Area != Farm || g.Player != (Vec{X: 1355, Y: 510}) {
		t.Fatal("farm arrival")
	}
}
