package navigation

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
)

type Place int

const (
	NoPin Place = iota
	Field
	Bed
	Enclosures
	Kitchen
	Hive
	EastGate
	WestGate
	Seeds
	Animals
	Tools
	Market
	Recipes
	Mira
	Theo
	Plaza
	FountainNook
	SouthFlowers
)

var placeNames = [...][2]string{
	{"No pin", "Chưa ghim"}, {"Field", "Cánh đồng"}, {"Bed", "Giường"}, {"Pens", "Chuồng"}, {"Kitchen", "Bếp"}, {"Hive", "Tổ ong"}, {"East gate", "Cổng đông"}, {"West gate", "Cổng tây"},
	{"Seeds", "Hạt giống"}, {"Animals", "Vật nuôi"}, {"Tools", "Dụng cụ"}, {"Market", "Chợ"}, {"Recipes", "Công thức"}, {"Mira", "Mira"}, {"Theo", "Theo"}, {"Fountain Plaza", "Quảng trường"}, {"Fountain nook", "Góc đài nước"}, {"South flowers", "Góc hoa phía nam"},
}

func (p Place) Label(vi bool) string {
	if p < 0 || p > SouthFlowers {
		p = NoPin
	}
	if vi {
		return placeNames[p][1]
	}
	return placeNames[p][0]
}

type Pin struct {
	Place Place
	Exact farm.Target
}

func (p Pin) Landmark(g *farm.State) (Area, Vec, bool) {
	switch p.Place {
	case Field:
		cap := farm.PlotCapacity(g.Level)
		i := p.Exact.Index
		if p.Exact.Kind == "plot" && i >= 0 && i < cap {
			return world.Farm, g.PlotPos(i), true
		}
		for i := 0; i < cap; i++ {
			if plotStatus(g, i) == Ripe {
				return world.Farm, g.PlotPos(i), true
			}
		}
		for i := 0; i < cap; i++ {
			if g.Plots[i].Crop == 0 {
				return world.Farm, g.PlotPos(i), true
			}
		}
		return world.Farm, g.PlotPos(0), true
	case Bed:
		if p.Exact.Kind == "chest" {
			return world.Farm, world.ChestPos, true
		}
		return world.Farm, world.BedPos, true
	case Enclosures:
		if p.Exact.Kind == "pen" && p.Exact.Index >= 1 && p.Exact.Index <= farm.Bee {
			return world.Farm, world.PenPos(p.Exact.Index), true
		}
		for _, a := range g.Animals {
			if a.Kind > 0 && a.Kind < farm.Bee && a.Progress >= 1 && penStock(g, a.Kind).Collectible > 0 {
				return world.Farm, world.PenPos(a.Kind), true
			}
		}
		for _, a := range g.Animals {
			if a.Kind > 0 && a.Kind < farm.Bee {
				return world.Farm, world.PenPos(a.Kind), true
			}
		}
		return world.Farm, world.PenPos(farm.Chicken), true
	case Kitchen:
		return world.Farm, world.ProcessPos, true
	case Hive:
		return world.Farm, world.PenPos(farm.Bee), true
	case EastGate:
		return world.Farm, world.GateFarm, true
	case WestGate:
		return world.Town, world.GateTown, true
	case Seeds, Animals, Tools, Market, Recipes:
		return world.Town, world.Stalls[p.Place-Seeds], true
	case Mira, Theo:
		return world.Town, town.Positions(g.Day, g.Clock)[p.Place-Mira], true
	case Plaza:
		return world.Town, world.FestivalPos, true
	case FountainNook:
		return world.Town, Vec{X: 720, Y: 432}, true
	case SouthFlowers:
		return world.Town, Vec{X: 1168, Y: 656}, true
	}
	return Area(g.Area), Vec{}, false
}

// Target returns the current-area destination; a gate is guidance, not a teleport.
func (p Pin) Target(g *farm.State) (Vec, Place, bool) {
	a, v, ok := p.Landmark(g)
	if !ok || !areaOK(Area(g.Area)) {
		return Vec{}, NoPin, false
	}
	if int(a) != g.Area {
		if g.Area == farm.Farm {
			return world.GateFarm, EastGate, true
		}
		return world.GateTown, WestGate, true
	}
	return v, p.Place, true
}

type Guidance struct {
	Pin          Pin
	Mark         Marker
	WalkLine     bool
	Path         Route
	cached       Pin
	area         Area
	origin, goal Vec
	cooldown     float64
}

func (n *Guidance) SetPin(p Pin) {
	if p.Place <= NoPin || p.Place > SouthFlowers {
		p = Pin{}
	}
	if n.Pin != p {
		n.Pin = p
		n.Path = Route{}
		n.cached = Pin{}
		n.cooldown = 0
	}
}
func (n *Guidance) ToggleLine() {
	n.WalkLine = !n.WalkLine
	n.cached = Pin{}
	n.cooldown = 0
	if !n.WalkLine {
		n.Path = Route{}
	}
}
func (n *Guidance) ToggleMark(g *farm.State, b Board) bool {
	m := b.Selected(g)
	if m.Target.Kind == "" {
		return false
	}
	if n.Mark == m {
		n.Mark = Marker{}
	} else {
		n.Mark = m
	}
	return true
}
func (n *Guidance) ApplyVisit(g *farm.State, b *Board) bool {
	v := PlanVisit(g, b.Filter == Pens)
	if !v.Route.Found {
		return false
	}
	if _, ok := v.Mark.Point(g); !ok {
		return false
	}
	n.Mark = v.Mark
	if v.Mark.Target.Kind == "pen" {
		b.Pen = v.Mark.Target.Index
	} else {
		b.Plot, b.Filter = v.Mark.Target.Index, Ready
	}
	return true
}
func (n *Guidance) Refresh(g *farm.State, dt float64, modal bool) {
	if n.Mark.Target.Kind != "" {
		if _, ok := n.Mark.Point(g); !ok {
			n.Mark = Marker{}
		}
	}
	spot, place, ok := n.Pin.Target(g)
	if !n.WalkLine || !ok {
		n.cached = Pin{}
		n.Path = Route{}
		n.cooldown = 0
		return
	}
	if modal {
		return
	}
	if place >= Seeds && place <= Recipes {
		spot.Y += 52
	}
	n.cooldown = max(0., n.cooldown-max(0., dt))
	a := Area(g.Area)
	if n.cached == n.Pin && n.area == a && (n.cooldown > 0 || world.Dist2(n.origin, g.Player) < 17*17 && world.Dist2(n.goal, spot) < 17*17) {
		return
	}
	n.Path = Find(a, g.Player, spot)
	n.cached, n.area, n.origin, n.goal, n.cooldown = n.Pin, a, g.Player, spot, .30
}
