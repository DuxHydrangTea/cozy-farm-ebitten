// Package studio is a read-only view of the source game's Photo Studio subjects
// and composition. It has no filesystem, input-device, or renderer dependency.
package studio

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
	"math"
)

type Subject struct {
	Point  world.Vec
	EN, VI string
}

func subject(p world.Vec, en, vi string) Subject { return Subject{p, en, vi} }

type extent struct {
	lo, hi world.Vec
	n      int
}

func (b *extent) add(p world.Vec) {
	if b.n == 0 {
		b.lo = p
		b.hi = p
	} else {
		b.lo.X = min(b.lo.X, p.X)
		b.lo.Y = min(b.lo.Y, p.Y)
		b.hi.X = max(b.hi.X, p.X)
		b.hi.Y = max(b.hi.Y, p.Y)
	}
	b.n++
}
func (b extent) center() world.Vec { return b.lo.Add(b.hi).Scale(.5) }

// trackedNPC is -1 unless the caller's session currently verifies the pinned
// favor identity against the live quest book. It is not inferred from inventory.
func Subjects(g *farm.State, trackedNPC int) [4]Subject {
	if g == nil {
		g = &farm.State{Day: 1}
	}
	if g.Area == farm.Town {
		top := func(n int) world.Vec { p := world.Stalls[n]; p.Y -= 40; return p }
		p := subject(world.FountainPos, "Fountain Plaza", "Quảng trường đài phun nước")
		seed := subject(top(0), "Seed Shop", "Cửa hàng hạt giống")
		npc := town.Positions(g.Day, g.Clock)
		if town.Phase(g.Day, g.Clock) == town.Fair {
			p = subject(npc[0].Add(npc[1]).Scale(.5), "Festival guests", "Khách lễ hội")
		}
		if trackedNPC == 0 || trackedNPC == 1 {
			n := []string{"Mira", "Theo"}[trackedNPC]
			seed = subject(npc[trackedNPC], n, n)
		}
		return [4]Subject{p, subject(top(3), "Harvest Market", "Chợ nông sản"), seed, subject(top(4), "Recipe Stall", "Quầy công thức")}
	}
	var all, planted, ripe extent
	for i := 0; i < farm.PlotCapacity(g.Level); i++ {
		p := g.PlotPos(i)
		all.add(p)
		v := g.Plots[i]
		if v.Crop > farm.CropNone && v.Crop <= farm.CropMoonPlum {
			planted.add(p)
			if v.Growth >= 1 {
				ripe.add(p)
			}
		}
	}
	field := subject(all.center(), "Crop field", "Cánh đồng")
	if ripe.n > 0 {
		field = subject(ripe.center(), "Ripe crops", "Nông sản đã chín")
	} else if planted.n > 0 {
		field = subject(planted.center(), "Planted field", "Luống đã gieo")
	}
	best, readyMax, countMax := farm.Chicken, -1, 0
	if g.Level >= 1 {
		best = farm.Duck
	}
	for k := farm.Chicken; k <= farm.Bee; k++ {
		if g.Level < k-1 {
			continue
		}
		r, n := 0, 0
		for _, a := range g.Animals {
			if a.Kind == k {
				n++
				if a.Progress >= 1 {
					r++
				}
			}
		}
		if n > 0 && (r > readyMax || r == readyMax && n > countMax) {
			best, readyMax, countMax = k, r, n
		}
	}
	en := [...]string{"", "Henhouse", "Duck pond", "Cow pasture", "Sheep pen", "Apiary"}
	vi := [...]string{"", "Chuồng gà", "Ao vịt", "Đồng cỏ bò", "Chuồng cừu", "Trại ong"}
	return [4]Subject{subject(world.BedPos, "Farmhouse", "Nhà nông"), field, subject(world.PenPos(best), en[best], vi[best]), subject(world.ProcessPos, "Workshop", "Xưởng chế biến")}
}

type View struct {
	Camera, Entry            world.Camera
	Anchor, Next, Light, Sky int
	Overlay                  bool
}

func Begin(c world.Camera, w, h int) View {
	v := View{Camera: c, Entry: c, Anchor: -1, Overlay: true}
	v.bound(w, h)
	return v
}
func (v *View) bound(w, h int) {
	w = max(w, 1)
	h = max(h, 1)
	if !(v.Camera.Zoom > 0) || math.IsInf(v.Camera.Zoom, 0) {
		v.Camera.Zoom = 1
	}
	v.Camera.Zoom = max(.8, min(2.8, v.Camera.Zoom))
	hw := min(800, float64(w)/(2*v.Camera.Zoom))
	hh := min(500, float64(h)/(2*v.Camera.Zoom))
	v.Camera.Offset = world.Vec{X: float64(w) * .5, Y: float64(h) * .5}
	v.Camera.Target.X = max(hw, min(1600-hw, v.Camera.Target.X))
	v.Camera.Target.Y = max(hh, min(1000-hh, v.Camera.Target.Y))
}
func (v *View) Reset(w, h int) { v.Camera = v.Entry; v.Anchor = -1; v.bound(w, h) }
func (v *View) CycleSubject(g *farm.State, trackedNPC, w, h int) {
	subs := Subjects(g, trackedNPC)
	v.Anchor = v.Next % 4
	v.Next = (v.Anchor + 1) % 4
	v.Camera.Target = subs[v.Anchor].Point
	v.bound(w, h)
}
func (v *View) Adjust(w, h int, dt, dx, dy, wheel, trigger float64, zoomIn, zoomOut bool) {
	v.bound(w, h)
	if !(dt >= 0 && dt <= 1) {
		dt = 0
	}
	z := 0
	if zoomIn {
		z++
	}
	if zoomOut {
		z--
	}
	panZoom := v.Camera.Zoom
	v.Camera.Zoom += (wheel+float64(z))*.13 + max(-1, min(1, trigger))*dt*.8
	v.bound(w, h)
	n := math.Hypot(dx, dy)
	if n > 1 {
		dx /= n
		dy /= n
	}
	before := v.Camera.Target
	v.Camera.Target = v.Camera.Target.Add(world.Vec{X: dx, Y: dy}.Scale(290 * dt / panZoom))
	v.bound(w, h)
	if v.Camera.Target != before {
		v.Anchor = -1
	}
}
func (v View) LightClock(live float64) float64 {
	if v.Light >= 1 && v.Light <= 4 {
		return [...]float64{0, 16, 258, 463, 550}[v.Light]
	}
	return live
}
