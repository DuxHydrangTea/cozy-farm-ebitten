// Package plaza ports the Town Stroll, Town Corners and Fountain Plaza
// features without converting their session state into persistent progress.
package plaza

import (
	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
)

type Stop uint8

const (
	Off Stop = iota
	Gate
	Fountain
	Neighbor
)

var stops = [...]nav.Place{nav.NoPin, nav.WestGate, nav.Plaza, nav.Mira}

type Stroll struct {
	Stop Stop
	old  nav.Pin
}

func (t Stroll) Active(n *nav.Guidance) bool {
	return t.Stop > Off && t.Stop <= Neighbor && n.Pin == (nav.Pin{Place: stops[t.Stop]})
}
func (t *Stroll) Cancel(n *nav.Guidance) {
	if t.Active(n) {
		n.SetPin(t.old)
	}
	*t = Stroll{}
}
func (t *Stroll) Toggle(n *nav.Guidance) {
	if t.Active(n) {
		t.Cancel(n)
		return
	}
	*t = Stroll{Stop: Gate, old: n.Pin}
	n.SetPin(nav.Pin{Place: nav.WestGate})
}
func (t *Stroll) Tick(g *farm.State, n *nav.Guidance, worldLive bool) bool {
	if t.Stop == Off {
		return false
	}
	if !t.Active(n) {
		*t = Stroll{}
		return false
	}
	if !worldLive || g.Area != farm.Town || !motionBounds(g.Player) {
		return false
	}
	_, point, _ := n.Pin.Landmark(g)
	distance := world.Dist2(g.Player, point)
	switch t.Stop {
	case Gate:
		if distance > 85*85 {
			return false
		}
	case Fountain:
		if distance > 42*42 {
			return false
		}
	case Neighbor:
		if distance >= 76*76 {
			return false
		}
		t.Cancel(n)
		return true
	}
	t.Stop++
	n.SetPin(nav.Pin{Place: stops[t.Stop]})
	return false
}

type Corner uint8

const (
	Nook Corner = iota
	Flowers
	cornerCount
)

type CornerInfo struct {
	Place      nav.Place
	Clue, Note [2]string
}

var corners = [2]CornerInfo{
	{nav.FountainNook, [2]string{"Look for a planter west of the fountain.", "Tìm chậu cây phía tây đài phun nước."}, [2]string{"Hear the water here. The bench across the plaza offers a pause.", "Ở đây nghe rõ tiếng nước. Bên kia quảng trường có ghế nghỉ."}},
	{nav.SouthFlowers, [2]string{"Follow the lane beyond the stalls on the south side.", "Theo lối qua dãy quầy phía nam."}, [2]string{"Roadside flowers change with the season. The farm gate is west.", "Hoa ven đường thay đổi theo mùa. Cổng về nông trại ở phía tây."}},
}

func (c Corner) Info() CornerInfo {
	if c >= cornerCount {
		return CornerInfo{}
	}
	return corners[c]
}

type Corners [cornerCount]bool

func (c Corners) Count() int {
	n := 0
	for _, ok := range c {
		if ok {
			n++
		}
	}
	return n
}
func motionBounds(v world.Vec) bool {
	return v.X >= 36 && v.Y >= 36 && v.X <= world.WorldW-36 && v.Y <= world.WorldH-36
}
func (c *Corners) Arrive(g *farm.State, from world.Vec, area int, worldLive bool) (Corner, bool) {
	if !worldLive || area != farm.Town || g.Area != farm.Town || !motionBounds(from) || !motionBounds(g.Player) || from == g.Player {
		return 0, false
	}
	for k := Nook; k < cornerCount; k++ {
		if c[k] {
			continue
		}
		_, p, _ := (nav.Pin{Place: k.Info().Place}).Landmark(g)
		if world.Dist2(from, p) > 34*34 && world.Dist2(g.Player, p) <= 34*34 {
			c[k] = true
			return k, true
		}
	}
	return 0, false
}
func (c Corners) CanPin(k Corner) bool { return k < cornerCount && c[k] }

var Bench = world.Vec{X: 880, Y: 464}

const BenchReach = 25.

func BenchNear(g *farm.State) bool {
	return g != nil && g.Area == farm.Town && world.Dist2(g.Player, Bench) <= BenchReach*BenchReach
}
func CanOpenBench(g *farm.State) bool {
	return BenchNear(g) && town.KeyboardTarget(g.Player, g.Day, g.Clock).Kind == world.KindNone
}

type Wait struct {
	Seconds float64
	Opens   bool
}

func BenchWait(g *farm.State) (w Wait) {
	if !BenchNear(g) || g.Day <= 0 || g.Day >= farm.LastDay || !(g.Clock >= 0 && g.Clock < farm.Dusk) {
		return
	}
	delta := town.FestivalOpen - g.Clock
	if Phase(g) == Before && delta > 0 && delta <= 15 {
		return Wait{delta, true}
	}
	return Wait{Seconds: min(15., farm.Dusk-g.Clock)}
}
func Rest(g *farm.State, shown Wait) bool {
	if shown.Seconds <= 0 || !CanOpenBench(g) || BenchWait(g) != shown {
		return false
	}
	g.Step(shown.Seconds)
	return true
}
