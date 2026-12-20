package plaza

import (
	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
	"math"
)

type FairPhase uint8

const (
	Invalid FairPhase = iota
	OffDay
	Before
	Open
	Closed
)

func Phase(g *farm.State) FairPhase {
	if g == nil || g.Day < 1 || g.Day > farm.LastDay || !(g.Clock >= 0 && g.Clock <= farm.DayLength) {
		return Invalid
	}
	if g.Day%7 != 0 {
		return OffDay
	}
	if g.Clock < town.FestivalOpen {
		return Before
	}
	if g.Clock < town.FestivalClose {
		return Open
	}
	return Closed
}
func Dates(g *farm.State) (d [4]int) {
	day, ok := town.NextFairDay(g.Day, g.Clock)
	if !ok {
		return
	}
	for i := range d {
		if day > farm.LastDay {
			break
		}
		d[i] = day
		day += 7
	}
	return
}
func Minute(t float64) int {
	if !(t >= 0) {
		return 360
	}
	if t >= farm.DayLength {
		return 1439
	}
	if t >= farm.Dusk {
		return min(1439, 1200+int((t-farm.Dusk)*2))
	}
	return 360 + int(t*1.75)
}
func Countdown(g *farm.State) int {
	switch Phase(g) {
	case Before:
		return max(1, Minute(town.FestivalOpen)-Minute(g.Clock))
	case Open:
		return max(1, Minute(town.FestivalClose)-Minute(g.Clock))
	}
	return -1
}

type Lore struct {
	Title [2]string
	Lines [2][2]string
}

var lore = [4]Lore{
	{Title: [2]string{"Creekblossom Fair", "Hội Hoa Ven Suối"}, Lines: [2][2]string{{"The first strawberries smell sweeter by the creek.", "Dâu đầu mùa thơm hơn bên bờ suối."}, {"After spring rain, I let the creek provide the music.", "Sau mưa xuân, tôi nghe tiếng suối như tiếng nhạc."}}},
	{Title: [2]string{"Sunwheel Social", "Hội Nắng Hè"}, Lines: [2][2]string{{"The sunflowers make the lane look brighter than the sky.", "Hướng dương làm con đường sáng hơn cả bầu trời."}, {"I cool my hands at the fountain after tending the flock.", "Chăm đàn xong, tôi ra đài phun nước làm mát tay."}}},
	{Title: [2]string{"Copperleaf Gathering", "Hội Lá Đồng"}, Lines: [2][2]string{{"A good pumpkin makes supper smell like the first cool night.", "Bí ngô khiến bữa tối thơm như đêm mát đầu mùa."}, {"The sheep track red leaves all the way back to their fold.", "Đàn cừu mang lá đỏ theo tận về chuồng."}}},
	{Title: [2]string{"Frostbell Jubilee", "Hội Chuông Tuyết"}, Lines: [2][2]string{{"Snow turnips look quite plain until you slice one open.", "Củ cải tuyết trông giản dị đến khi được bổ ra."}, {"On a still morning, even the flock sounds softer in the snow.", "Sáng tuyết lặng, ngay cả tiếng đàn cừu cũng dịu đi."}}},
}

func FairLore(day int) Lore { return lore[farm.Season(day)] }
func FieldCarry(g *farm.State) int {
	if g.Day < 1 || g.Day >= farm.LastDay || g.Day%7 != 0 {
		return 0
	}
	n := 0
	for i := 0; i < farm.PlotCapacity(g.Level); i++ {
		p := g.Plots[i]
		if p.Crop > 0 && p.Growth < 1 && farm.CanPlant(p.Crop, g.Day, g.Level) && !farm.CanPlant(p.Crop, g.Day+1, g.Level) {
			n++
		}
	}
	return n
}

type MarketStatus uint8

const (
	NoStock MarketStatus = iota
	SeedLevel
	PouchLimit
	SellReady
	ChestStock
)

type Quote struct {
	Item, Price, Bag, Chest, Level, Gap int
	Status                              MarketStatus
}

func Market(g *farm.State) (v Quote) {
	crop := [...]int{farm.CropBerry, farm.CropSunflower, farm.CropMoonPlum, farm.CropSnowTurnip}[farm.Season(g.Day)]
	r := farm.Rule(crop)
	item := r.Produce
	v = Quote{Item: item, Price: farm.MarketQuote(item, g.Day), Bag: g.Inv[item], Chest: g.Stash[item], Level: r.Level}
	v.Gap = max(0, v.Price-max(0, trade.CoinLimit-g.Coins))
	switch {
	case v.Bag <= 0:
		if v.Chest > 0 {
			v.Status = ChestStock
		} else if g.Level < v.Level {
			v.Status = SeedLevel
		}
	case v.Gap > 0 || g.Coins < 0:
		v.Status = PouchLimit
	default:
		v.Status = SellReady
	}
	return
}

type Distance struct {
	Ready, Reachable bool
	Units            float64
}

func measure(a world.Area, from, to world.Vec) (l Distance) {
	l.Ready = true
	r := nav.Find(a, from, to)
	l.Reachable = r.Found
	for _, p := range r.Points {
		l.Units += math.Hypot(p.X-from.X, p.Y-from.Y)
		from = p
	}
	return
}

type Visit struct {
	set        bool
	area       int
	origin     world.Vec
	Farm, Town Distance
}

func (v *Visit) valid(g *farm.State) bool { return v.set && v.area == g.Area && v.origin == g.Player }
func (v *Visit) Pump(g *farm.State) bool {
	ph := Phase(g)
	if ph != Before && ph != Open {
		return false
	}
	if !v.valid(g) {
		*v = Visit{set: true, area: g.Area, origin: g.Player}
		if g.Area == farm.Town {
			v.Farm = Distance{Ready: true, Reachable: true}
		}
	}
	if !v.Farm.Ready {
		v.Farm = measure(world.Farm, g.Player, world.GateFarm)
		return true
	}
	if !v.Farm.Reachable || v.Town.Ready {
		return false
	}
	start := g.Player
	if g.Area == farm.Farm {
		start = world.TownStart
	}
	v.Town = measure(world.Town, start, world.FestivalPos)
	return true
}

type Arrival struct {
	Clock float64
	Phase FairPhase
}
type Estimate struct {
	Ready, Reachable bool
	Walk, Run        Arrival
}

func (v Visit) Estimate(g *farm.State) (e Estimate) {
	if !v.valid(g) || !v.Farm.Ready {
		return
	}
	if !v.Farm.Reachable {
		return Estimate{Ready: true}
	}
	if !v.Town.Ready {
		return
	}
	if !v.Town.Reachable {
		return Estimate{Ready: true}
	}
	units := v.Farm.Units + v.Town.Units
	arrival := func(speed float64) Arrival {
		clock := g.Clock + units/speed
		p := Before
		if clock >= town.FestivalClose {
			p = Closed
		} else if clock >= town.FestivalOpen {
			p = Open
		}
		return Arrival{clock, p}
	}
	return Estimate{true, true, arrival(world.WalkingSpeed), arrival(world.SprintingSpeed)}
}
