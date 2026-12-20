package navigation

import (
	"math"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

// Chore targets are stable production IDs, not their position in a filtered list.
type Filter int

const (
	All Filter = iota
	Ready
	Growing
	Blocked
	Pens
)

type Status int

const (
	Locked Status = iota
	Empty
	InProgress
	Ripe
	NoRoom
)

type Marker struct {
	Target farm.Target
	Crop   int
}
type Stock struct{ Ready, Room, Collectible int }
type Survey struct {
	Plots                                                                [36]Status
	Pens                                                                 [6]Stock
	Ready, Growing, Blocked, Collectible, AnimalReady, AnimalCollectible int
}

func room(g *farm.State, i int) int {
	return max(0, min(farm.InventoryLimit, farm.InventoryLimit-g.Inv[i]))
}
func plotStatus(g *farm.State, i int) Status {
	if i < 0 || i >= farm.PlotCapacity(g.Level) {
		return Locked
	}
	p := g.Plots[i]
	if p.Crop == farm.CropNone || p.Crop > farm.CropMoonPlum || p.Crop < 0 {
		return Empty
	}
	if p.Growth < 1 {
		return InProgress
	}
	if room(g, farm.Rule(p.Crop).Produce) == 0 {
		return NoRoom
	}
	return Ripe
}
func penStock(g *farm.State, b int) Stock {
	if b < 1 || b > farm.Bee || g.Level < b-1 {
		return Stock{}
	}
	items := [...]int{0, farm.Egg, farm.DuckEgg, farm.Milk, farm.Wool, farm.Honey}
	ready := 0
	for _, a := range g.Animals {
		if a.Kind == b && a.Progress >= 1 {
			ready++
		}
	}
	space := min(room(g, items[b]), room(g, farm.Fertilizer))
	return Stock{ready, space, min(ready, space)}
}
func Inspect(g *farm.State) (v Survey) {
	var counts [farm.NumItems]int
	for i := range v.Plots {
		st := plotStatus(g, i)
		v.Plots[i] = st
		switch st {
		case Ripe, NoRoom:
			v.Ready++
			counts[farm.Rule(g.Plots[i].Crop).Produce]++
			if st == NoRoom {
				v.Blocked++
			}
		case InProgress:
			v.Growing++
		}
	}
	for item, n := range counts {
		v.Collectible += min(n, room(g, item))
	}
	for b := 1; b <= farm.Bee; b++ {
		x := penStock(g, b)
		v.Pens[b] = x
		v.AnimalReady += x.Ready
		v.AnimalCollectible += x.Collectible
	}
	v.AnimalCollectible = min(v.AnimalCollectible, room(g, farm.Fertilizer))
	return
}
func (f Filter) Match(s Status) bool {
	switch f {
	case All:
		return true
	case Ready:
		return s == Ripe || s == NoRoom
	case Growing:
		return s == InProgress
	case Blocked:
		return s == NoRoom
	}
	return false
}

type Board struct {
	Filter    Filter
	Plot, Pen int
}

func (b *Board) Normalize(v *Survey) {
	if b.Filter < All || b.Filter > Pens {
		b.Filter = All
	}
	if b.Pen < 1 || b.Pen > farm.Bee {
		b.Pen = 1
	}
	if b.Filter == Pens {
		return
	}
	if b.Plot >= 0 && b.Plot < len(v.Plots) && b.Filter.Match(v.Plots[b.Plot]) {
		return
	}
	b.Plot = -1
	for i, s := range v.Plots {
		if b.Filter.Match(s) {
			b.Plot = i
			return
		}
	}
}
func (b *Board) Cycle(v *Survey) { b.Filter = (b.Filter + 1) % (Pens + 1); b.Normalize(v) }
func (b *Board) Move(v *Survey, dx, dy int) {
	b.Normalize(v)
	if b.Filter == Pens {
		b.Pen = max(1, min(farm.Bee, b.Pen+dx+dy))
		return
	}
	if b.Plot < 0 || dx == 0 && dy == 0 {
		return
	}
	const width = 9
	x, y := b.Plot%width, b.Plot/width
	for xx, yy := x+dx, y+dy; xx >= 0 && xx < width && yy >= 0 && yy < 4; xx, yy = xx+dx, yy+dy {
		idx := yy*width + xx
		if b.Filter.Match(v.Plots[idx]) {
			b.Plot = idx
			return
		}
	}
	if b.Filter == All {
		return
	}
	best := 1000
	next := b.Plot
	for i, s := range v.Plots {
		rx, ry := i%width-x, i/width-y
		d := rx*rx + ry*ry
		if b.Filter.Match(s) && rx*dx+ry*dy > 0 && d < best {
			best, next = d, i
		}
	}
	b.Plot = next
}
func (m Marker) Point(g *farm.State) (Vec, bool) {
	if g.Area != farm.Farm {
		return Vec{}, false
	}
	i := m.Target.Index
	switch m.Target.Kind {
	case "plot":
		if i >= 0 && i < farm.PlotCapacity(g.Level) && m.Crop != 0 && g.Plots[i].Crop == m.Crop {
			return g.PlotPos(i), true
		}
	case "pen":
		if penStock(g, i).Ready > 0 {
			return world.PenPos(i), true
		}
	}
	return Vec{}, false
}
func (b Board) Selected(g *farm.State) (m Marker) {
	if b.Filter == Pens {
		m.Target = farm.Target{Kind: "pen", Index: b.Pen}
	} else if s := plotStatus(g, b.Plot); s != Empty && s != Locked && b.Filter.Match(s) {
		m = Marker{farm.Target{Kind: "plot", Index: b.Plot}, g.Plots[b.Plot].Crop}
	}
	if _, ok := m.Point(g); !ok {
		return Marker{}
	}
	return m
}
func (b *Board) Nearest(g *farm.State) bool {
	if g.Area != farm.Farm {
		return false
	}
	best := math.Inf(1)
	id := -1
	if b.Filter == Pens {
		for i := 1; i <= farm.Bee; i++ {
			if penStock(g, i).Collectible == 0 {
				continue
			}
			d := world.Dist2(g.Player, world.PenPos(i))
			if d < best {
				best, id = d, i
			}
		}
		if id < 0 {
			return false
		}
		b.Pen = id
		return true
	}
	for i := 0; i < farm.PlotCapacity(g.Level); i++ {
		if plotStatus(g, i) != Ripe {
			continue
		}
		d := world.Dist2(g.Player, g.PlotPos(i))
		if d < best {
			best, id = d, i
		}
	}
	if id < 0 {
		return false
	}
	b.Filter, b.Plot = Ready, id
	return true
}

type Visit struct {
	Mark       Marker
	Approach   Vec
	Route      Route
	Candidates int
}

func eligible(g *farm.State, t farm.Target, pens bool) Marker {
	if t.Kind == "plot" && !pens && plotStatus(g, t.Index) == Ripe {
		return Marker{t, g.Plots[t.Index].Crop}
	}
	if t.Kind == "pen" && pens && penStock(g, t.Index).Collectible > 0 {
		return Marker{Target: t}
	}
	return Marker{}
}
func PlanVisit(g *farm.State, pens bool) (v Visit) {
	if g == nil || g.Area != farm.Farm || !bounded(g.Player, inset) {
		return
	}
	if m := eligible(g, g.TargetAt(g.Player, false), pens); m.Target.Kind != "" && open(world.Farm, g.Player) {
		v.Mark, v.Approach, v.Route = m, g.Player, Route{Found: true}
		return
	}
	targets := make([]Vec, 0, 45)
	add := func(t farm.Target, offsets []Vec, one bool) {
		m := eligible(g, t, pens)
		p, ok := m.Point(g)
		if !ok {
			return
		}
		for _, d := range offsets {
			q := p.Add(d)
			if open(world.Farm, q) && g.TargetAt(q, false) == t {
				targets = append(targets, q)
				if one {
					break
				}
			}
		}
	}
	if pens {
		for i := 1; i <= farm.Bee; i++ {
			add(farm.Target{Kind: "pen", Index: i}, []Vec{{}, {Y: 48}, {Y: -48}, {X: -48}, {X: 48}, {X: -34, Y: -34}, {X: -34, Y: 34}, {X: 34, Y: -34}, {X: 34, Y: 34}}, false)
		}
	} else {
		for i := 0; i < farm.PlotCapacity(g.Level); i++ {
			add(farm.Target{Kind: "plot", Index: i}, []Vec{{}, {Y: 14}, {Y: -14}, {X: 14}, {X: -14}}, true)
		}
	}
	v.Candidates = len(targets)
	v.Route = search(world.Farm, g.Player, targets)
	if !v.Route.Found {
		return
	}
	v.Approach = v.Route.Points[len(v.Route.Points)-1]
	v.Mark = eligible(g, g.TargetAt(v.Approach, false), pens)
	if v.Mark.Target.Kind == "" {
		v.Route = Route{}
	}
	return
}

// FlagHit uses the actual raised diamond/stem only, never the adjacent interaction radius.
func FlagHit(target, click Vec) bool {
	a := target.Add(Vec{Y: -18})
	b := target.Add(Vec{X: 24, Y: -39})
	d := click.Sub(b)
	if math.Abs(d.X)+math.Abs(d.Y) <= 12 {
		return true
	}
	ab, ac := b.Sub(a), click.Sub(a)
	t := max(0., min(1., (ac.X*ab.X+ac.Y*ab.Y)/world.Dist2(a, b)))
	return world.Dist2(click, a.Add(ab.Scale(t))) <= 7
}
