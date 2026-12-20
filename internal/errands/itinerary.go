// Package errands models the session-only five-counter Town Errand notebook.
// A plan is read-only guidance: nothing here moves, shops or marks visits automatically.
package errands

import (
	"math"

	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/world"
)

type Stop int

const (
	None Stop = iota
	Seeds
	Animals
	Tools
	Market
	Recipes
)

func (s Stop) Valid() bool { return s >= Seeds && s <= Recipes }
func (s Stop) Place() nav.Place {
	if !s.Valid() {
		return nav.NoPin
	}
	return nav.Seeds + nav.Place(s-1)
}

type Return int

const (
	Stay Return = iota
	Farm
	Bed
)

type Status int

const (
	Pending Status = iota
	Found
	NoPath
	NotReached
)

type Leg struct {
	State    Status
	Distance float64
}
type Fault struct {
	From, To Stop
	Kind     string
}
type Trip struct {
	Legs, Arrivals [5]Leg
	Return, Total  Leg
	Fault          Fault
}
type Progress struct {
	Order [5]Stop
	Count int
	Done  [6]bool
	Focus Stop
}
type Plan struct {
	Progress
	Back             Return
	Sprint, Shortest bool
	cache            cache
	undo             Progress
	canUndo          bool
}
type cache struct {
	originSet                 bool
	area                      int
	origin                    world.Vec
	farmStart, bed, bedDirect Leg
	town                      [7][7]Leg
}

func (d *Plan) Index(s Stop) int {
	for i := 0; i < d.Count && i < len(d.Order); i++ {
		if d.Order[i] == s {
			return i
		}
	}
	return -1
}
func (d *Plan) Toggle(s Stop) {
	if !s.Valid() {
		return
	}
	i := d.Index(s)
	if i >= 0 {
		copy(d.Order[i:], d.Order[i+1:d.Count])
		d.Count--
		d.Order[d.Count] = None
	} else if d.Count < len(d.Order) {
		d.Order[d.Count] = s
		d.Count++
	}
	d.Done[s] = false
	d.Focus = s
	d.canUndo = false
}
func (d *Plan) Mark(s Stop) bool {
	if !s.Valid() || d.Index(s) < 0 {
		return false
	}
	d.Done[s] = !d.Done[s]
	d.Focus = s
	d.canUndo = false
	return true
}
func (d *Plan) Shift(s Stop, by int) bool {
	i := d.Index(s)
	j := i + min(1, max(-1, by))
	if i < 0 || j < 0 || j >= d.Count || j == i {
		return false
	}
	d.Order[i], d.Order[j] = d.Order[j], d.Order[i]
	d.canUndo = false
	return true
}
func (d *Plan) CanRestore() bool { return d.canUndo && d.Count == 0 }
func (d *Plan) ClearOrRestore() bool {
	if d.CanRestore() {
		d.Progress = d.undo
		d.canUndo = false
		return true
	}
	if d.Count == 0 {
		return false
	}
	d.undo = d.Progress
	d.canUndo = true
	d.Progress = Progress{Focus: Seeds}
	return true
}
func (d *Plan) Remaining() (out [5]Stop, n int) {
	for _, s := range d.Order[:d.Count] {
		if s.Valid() && !d.Done[s] {
			out[n] = s
			n++
		}
	}
	return
}
func (d *Plan) Next() Stop {
	rem, n := d.Remaining()
	if n > 0 {
		return rem[0]
	}
	return None
}
func (d *Plan) NextFocus() bool {
	rem, n := d.Remaining()
	if n == 0 {
		return false
	}
	for i := 0; i < n; i++ {
		if rem[i] == d.Focus {
			d.Focus = rem[(i+1)%n]
			return true
		}
	}
	d.Focus = rem[0]
	return true
}
func leg(a world.Area, from, to world.Vec) Leg {
	r := nav.Find(a, from, to)
	if !r.Found {
		return Leg{State: NoPath}
	}
	d := 0.
	for _, q := range r.Points {
		d += math.Hypot(q.X-from.X, q.Y-from.Y)
		from = q
	}
	return Leg{Found, d}
}
func join(a, b Leg) Leg {
	if a.State == NoPath || b.State == NoPath {
		return Leg{State: NoPath}
	}
	if a.State != Found || b.State != Found {
		return Leg{}
	}
	return Leg{Found, a.Distance + b.Distance}
}

const gate = 6

func node(g *farm.State, id int) world.Vec {
	switch id {
	case 0:
		if g.Area == farm.Farm {
			return world.TownStart
		}
		return g.Player
	case gate:
		return world.GateTown
	}
	return world.Stalls[id-1].Add(world.Vec{Y: 52})
}
func (d *Plan) sync(g *farm.State) {
	c := &d.cache
	if c.originSet && c.area == g.Area && c.origin == g.Player {
		return
	}
	if !c.originSet || c.area != g.Area || g.Area == farm.Town {
		c.town[0] = [7]Leg{}
	}
	c.farmStart, c.bedDirect = Leg{}, Leg{}
	c.originSet, c.area, c.origin = true, g.Area, g.Player
}
func (d *Plan) pair(g *farm.State, from, to int) bool {
	v := &d.cache.town[from][to]
	if v.State != Pending {
		return false
	}
	*v = leg(world.Town, node(g, from), node(g, to))
	return true
}

// Pump computes at most one missing leg per call; render never runs the solver.
func (d *Plan) Pump(g *farm.State) bool {
	d.sync(g)
	rem, n := d.Remaining()
	c := &d.cache
	if n == 0 && g.Area == farm.Farm {
		if d.Back == Bed && c.bedDirect.State == Pending {
			c.bedDirect = leg(world.Farm, g.Player, world.BedPos)
			return true
		}
		return false
	}
	if n == 0 && d.Back == Stay {
		return false
	}
	if g.Area == farm.Farm && c.farmStart.State == Pending {
		c.farmStart = leg(world.Farm, g.Player, world.GateFarm)
		return true
	}
	prev := 0
	for _, s := range rem[:n] {
		if d.pair(g, prev, int(s)) {
			return true
		}
		prev = int(s)
	}
	if d.Back != Stay && d.pair(g, prev, gate) {
		return true
	}
	if d.Back == Bed && c.bed.State == Pending {
		c.bed = leg(world.Farm, world.FarmReturn, world.BedPos)
		return true
	}
	if !d.Shortest {
		return false
	}
	for _, a := range rem[:n] {
		if d.pair(g, 0, int(a)) || d.Back != Stay && d.pair(g, int(a), gate) {
			return true
		}
		for _, b := range rem[:n] {
			if a != b && d.pair(g, int(a), int(b)) {
				return true
			}
		}
	}
	return false
}
func (d *Plan) trip(g *farm.State, order [5]Stop) (t Trip) {
	c := &d.cache
	sum := Leg{State: Found}
	prev := None
	for i, s := range order {
		if !s.Valid() || d.Done[s] {
			continue
		}
		if sum.State == NoPath {
			t.Legs[i], t.Arrivals[i] = Leg{State: NotReached}, Leg{State: NotReached}
			continue
		}
		l := c.town[int(prev)][int(s)]
		if sum.State == Found {
			if prev == None && g.Area == farm.Farm {
				first := c.farmStart
				if first.State == NoPath {
					t.Fault = Fault{Kind: "farm gate"}
				} else if first.State == Found && l.State == NoPath {
					t.Fault = Fault{Kind: "counter", To: s}
				}
				if first.State == Pending {
					l = Leg{}
				} else {
					l = join(first, l)
				}
			} else if l.State == NoPath {
				t.Fault = Fault{Kind: "counter", From: prev, To: s}
			}
			sum = join(sum, l)
			t.Legs[i] = l
		}
		t.Arrivals[i] = sum
		prev = s
	}
	if prev == None {
		if d.Back == Stay {
			return
		}
		if g.Area == farm.Farm {
			t.Total = Leg{State: Found}
			if d.Back == Bed {
				t.Total = c.bedDirect
				if t.Total.State == NoPath {
					t.Fault = Fault{Kind: "farm bed"}
				}
			}
			t.Return = t.Total
			return
		}
	}
	if d.Back != Stay {
		if sum.State == NoPath {
			t.Return.State = NotReached
		}
		if sum.State == Found {
			t.Return = c.town[int(prev)][gate]
			if t.Return.State == NoPath {
				t.Fault = Fault{Kind: "town gate", From: prev}
			} else if t.Return.State == Found && d.Back == Bed {
				if c.bed.State == NoPath {
					t.Fault = Fault{Kind: "farm bed"}
				}
				t.Return = join(t.Return, c.bed)
			}
			sum = join(sum, t.Return)
		}
	}
	t.Total = sum
	return
}
func (d *Plan) Trip(g *farm.State) Trip { return d.trip(g, d.Order) }

type Comparison struct {
	Order               [5]Stop
	Best                Leg
	CanApply, Alternate bool
	Saving              float64
}

func (d *Plan) Compare(g *farm.State) (out Comparison) {
	_, n := d.Remaining()
	if !d.Shortest || n == 0 {
		return
	}
	pending := false
	var probe [5]Stop
	var used [6]bool
	var visit func(int)
	visit = func(depth int) {
		if depth == n {
			total := d.trip(g, probe).Total
			if total.State == Pending {
				pending = true
			}
			if total.State == Found && (out.Best.State != Found || total.Distance < out.Best.Distance-.001) {
				out.Best, out.Order = total, probe
			}
			return
		}
		for s := Seeds; s <= Recipes; s++ {
			if used[s] || d.Done[s] || d.Index(s) < 0 {
				continue
			}
			used[s] = true
			probe[depth] = s
			visit(depth + 1)
			used[s] = false
		}
	}
	visit(0)
	if pending {
		return Comparison{}
	}
	if out.Best.State != Found {
		out.Best = Leg{State: NoPath}
		return
	}
	current := d.Trip(g).Total
	if current.State == NoPath {
		out.Alternate = true
		return
	}
	if current.State == Found && current.Distance > out.Best.Distance+.001 {
		out.CanApply = true
		out.Saving = (current.Distance - out.Best.Distance) / d.speed()
	}
	return
}
func (d *Plan) ApplyBest(g *farm.State) bool {
	c := d.Compare(g)
	if !c.CanApply {
		return false
	}
	j := 0
	for i := 0; i < d.Count; i++ {
		if !d.Done[d.Order[i]] {
			d.Order[i] = c.Order[j]
			j++
		}
	}
	d.canUndo = false
	return true
}
func (d *Plan) speed() float64 {
	if d.Sprint {
		return world.SprintingSpeed
	}
	return world.WalkingSpeed
}
func (d *Plan) Seconds(l Leg) int {
	if l.State != Found {
		return -1
	}
	return int(math.Ceil(l.Distance / d.speed()))
}
func (d *Plan) Arrival(clock float64, l Leg) (time float64, night bool) {
	if l.State != Found {
		return -1, false
	}
	t := min(float64(farm.DayLength), clock+l.Distance/d.speed())
	return t, t >= farm.Dusk
}
