// Package farm contains deterministic Cozy Farm rules; it never opens files or creates a window.
package farm

import (
	"cozyfarm.local/golang/internal/quests"
	"cozyfarm.local/golang/internal/world"
	"math"
)

const (
	WorldW         = 1600
	WorldH         = 1000
	Dusk           = 480
	DayLength      = 600
	LastDay        = 1000000
	InventoryLimit = 999
	TileSize       = 16
)
const (
	Hands = iota
	WheatSeed
	BerrySeed
	MelonSeed
	PumpkinSeed
	Wheat
	Berry
	Melon
	Pumpkin
	Egg
	Milk
	Wool
	DuckEgg
	Honey
	Fertilizer
	Bread
	Cheese
	WoolCake
	SnowTurnipSeed
	SunflowerSeed
	MoonPlumSeed
	SnowTurnip
	Sunflower
	MoonPlum
	BerryTart
	SunflowerCrunch
	MoonPreserve
	NumItems
)
const (
	CropNone = iota
	CropWheat
	CropBerry
	CropMelon
	CropPumpkin
	CropSnowTurnip
	CropSunflower
	CropMoonPlum
)
const (
	Farm = iota
	Town
)
const (
	South = iota
	North
	West
	East
)

type Vec = world.Vec
type Plot struct {
	Crop       int
	Growth     float64
	Fertilized bool
}
type Animal struct {
	Kind           int
	Feed, Progress float64
}
type State struct {
	RosterRevision          uint64 // Session identity for exact animal reviews; not persisted.
	ToolPin                 int    // Session-only satchel selection; never serialized.
	Quests                  quests.Book
	MarketSupplyDay         int
	Day, Level, Coins, Slot int
	Clock                   float64
	Player                  Vec
	Area                    int
	Inv, Stash              [NumItems]int
	Plots                   [36]Plot
	FieldCells              [36]int
	Facing                  int
	Walking, BarCustom      bool
	BarLayout               [9]int
	Animals                 [20]Animal
	OrderClaimDay           int
}
type Target struct {
	Kind  string
	Index int
}

var (
	FarmStart    = Vec{X: 285, Y: 420}
	TownStart    = Vec{X: 225, Y: 510}
	BedPos       = Vec{X: 250, Y: 300}
	FarmGate     = Vec{X: 1450, Y: 510}
	TownGate     = Vec{X: 145, Y: 510}
	ProcessorPos = Vec{X: 1100, Y: 760}
)
var defaultBar = [9]int{Hands, WheatSeed, BerrySeed, MelonSeed, PumpkinSeed, Fertilizer, Wheat, Berry, Melon}
var itemNames = [NumItems]string{"Hands", "Wheat seed", "Berry seed", "Melon seed", "Pumpkin seed", "Wheat", "Berry", "Melon", "Pumpkin", "Egg", "Milk", "Wool", "Duck egg", "Honey", "Fertilizer", "Bread", "Cheese", "Wool cake", "Snow turnip seed", "Sunflower seed", "Moon plum seed", "Snow turnip", "Sunflower", "Moon plum", "Berry tart", "Sunflower Crunch", "Moon Preserve"}

func ItemName(i int) string {
	if i < 0 || i >= NumItems {
		return "Unknown"
	}
	return itemNames[i]
}
func New() State {
	g := State{Day: 1, Coins: 24, Player: FarmStart}
	g.Inv[WheatSeed] = 6
	return g
}
func (g *State) SelectedItem() int {
	if g.ToolPin == Fertilizer || SeedCrop(g.ToolPin) != 0 || produceCrop(g.ToolPin) != 0 {
		return g.ToolPin
	}
	if g.Slot <= 0 || g.Slot >= 9 {
		return Hands
	}
	if g.BarCustom && g.BarLayout[0] == Hands {
		valid := true
		for _, item := range g.BarLayout[1:] {
			if item != Fertilizer && SeedCrop(item) == 0 && produceCrop(item) == 0 {
				valid = false
				break
			}
		}
		if valid {
			return g.BarLayout[g.Slot]
		}
	}
	return defaultBar[g.Slot]
}
func Season(day int) int { return (max(1, day) - 1) / 7 % 4 }
func Rain(day int) bool {
	weekday := (max(1, day) - 1) % 7
	return (weekday == 2 || weekday == 4) && Season(day) != 3 && !(Season(day) == 1 && weekday == 4)
}
func PlotCapacity(level int) int { return [...]int{6, 12, 20, 28, 36}[min(4, max(0, level))] }
func (g *State) Give(item, n int) bool {
	if item <= 0 || item >= NumItems || n < 0 || n > InventoryLimit-g.Inv[item] {
		return false
	}
	g.Inv[item] += n
	return true
}
func (g *State) Spend(item, n int) bool {
	if item <= 0 || item >= NumItems || n < 0 || g.Inv[item] < n {
		return false
	}
	g.Inv[item] -= n
	return true
}
func (g *State) Step(dt float64) {
	if !(dt > 0 && dt < 1e8) {
		return
	}
	g.Quests.Refresh(g.Day, g.Level)
	light := min(dt, max(0, Dusk-g.Clock))
	if light > 0 {
		for i := 0; i < PlotCapacity(g.Level); i++ {
			p := &g.Plots[i]
			if p.Crop <= 0 || p.Crop >= len(cropRules) || p.Growth >= 1 {
				continue
			}
			p.Growth = min(1, p.Growth+light*growRate(g.Level, p.Fertilized)/cropRules[p.Crop].Seconds)
		}
		for i := range g.Animals {
			a := &g.Animals[i]
			if a.Kind <= 0 || a.Kind >= len(beasts) || a.Progress >= 1 {
				continue
			}
			if a.Feed <= 0 {
				if a.Progress > .999 {
					a.Progress = 1
				}
				continue
			}
			a.Feed = max(0, a.Feed-light)
			a.Progress = max(a.Progress, 1-a.Feed/beasts[a.Kind].seconds)
			if a.Feed <= 0 || a.Progress >= 1 {
				a.Progress = 1
				a.Feed = 0
			}
		}
	}
	g.Clock = min(DayLength, g.Clock+dt)
}
func (g *State) Sleep() bool { return g.SleepAtBed(false) }

// SleepAtBed repeats physical reach at commit. A mouse click may reach the
// farmhouse from 100 units; keyboard/focus proximity remains 75.
func (g *State) SleepAtBed(pointer bool) bool {
	reach := 75.
	if pointer {
		reach = 100
	}
	if g.Area != Farm || math.Hypot(g.Player.X-BedPos.X, g.Player.Y-BedPos.Y) > reach || g.Clock < Dusk || g.Day < 1 || g.Day >= LastDay {
		return false
	}
	g.Day++
	g.Quests.Refresh(g.Day, g.Level)
	g.Clock = 0
	return true
}
func (g *State) Move(dx, dy, dt float64, sprint, slow bool) {
	g.Walking = false
	if !(dt > 0 && dt <= 10) || math.IsInf(dx, 0) || math.IsInf(dy, 0) || math.IsNaN(dx) || math.IsNaN(dy) {
		return
	}
	n := math.Hypot(dx, dy)
	if n == 0 {
		return
	}
	if n > 1 {
		dx /= n
		dy /= n
	}
	speed := world.RainRoadSpeed(world.Area(g.Area), g.Player, world.WalkSpeed(slow, sprint), Rain(g.Day))
	old := g.Player
	g.Player = world.Slide(world.Area(g.Area), old, Vec{X: dx * dt * speed, Y: dy * dt * speed})
	dx = g.Player.X - old.X
	dy = g.Player.Y - old.Y
	g.Walking = dx*dx+dy*dy > .001
	if g.Walking {
		if math.Abs(dx) > math.Abs(dy) {
			if dx > 0 {
				g.Facing = East
			} else {
				g.Facing = West
			}
		} else if dy > 0 {
			g.Facing = South
		} else {
			g.Facing = North
		}
	}
}
func (g *State) PlotPos(i int) Vec { return world.PlotPos(i, &g.FieldCells) }
func (g *State) Target() Target    { return g.TargetAt(g.Player, false) }
func (g *State) TargetAt(point Vec, pointer bool) Target {
	t := world.TargetAt(world.Area(g.Area), point, &g.FieldCells, PlotCapacity(g.Level), pointer)
	k := [...]string{"none", "gate", "bed", "processor", "plot", "pen", "stall", "npc", "festival"}
	if int(t.Kind) < 0 || int(t.Kind) >= len(k) {
		return Target{Kind: "none"}
	}
	return Target{Kind: k[t.Kind], Index: t.Index}
}
func (g *State) Interact(batch bool) string {
	t := g.Target()
	switch t.Kind {
	case "plot":
		return g.FieldWork(t.Index, g.SelectedItem(), batch)
	case "bed":
		if g.Clock < Dusk {
			return "Come back after dusk to sleep."
		}
		if g.Day >= LastDay {
			return "You have reached the final playable day."
		}
		return "Sleep after dusk"
	case "gate":
		if g.Area == Farm {
			g.Area = Town
			g.Player = TownStart
			return "Visit Shop Town"
		}
		g.Area = Farm
		g.Player = Vec{X: 1355, Y: 510}
		return "Return to the farm"
	case "pen":
		return g.WorkPen(t.Index, g.SelectedItem(), batch)
	case "processor":
		return "Use the workshop"
	case "stall":
		return "Open stall"
	}
	return "Move closer to an object."
}
