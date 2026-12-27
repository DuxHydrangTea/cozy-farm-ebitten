package desktop

import (
	"math"

	"cozyfarm.local/golang/internal/animalart"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

type riverPenHeading struct {
	pos                world.Vec
	face               animalart.Motion
	foot               r.Cell
	slot, frame, clock int
	kind               r.Kind
	customRef          r.PenRef
}
type riverAnimalHeadings struct {
	owner *r.State
	pen   map[int]riverPenHeading
}

func (g *riverGame) riverAnimalClock() int {
	return g.s.Minutes*120 + g.frame%120
}
func (p riverPenHeading) same(o r.Object, j int) bool {
	return p.foot == o.Foot && p.slot == j && p.kind == o.Kind
}

// A deterministic previous-step sample handles a fresh game, fast travel,
// moved pen or debug time jump without treating the jump as a walking leg.
// While stationary at a turning point, use the last real nonzero step;
// no independent timer can make an idle chicken turn.
func localAnimalMotion(sample func(float64) world.Vec, t, step float64, prior animalart.Motion, hasPrior bool) animalart.Motion {
	cur, prev := sample(t), sample(t-step)
	m := animalart.ResolveMotion(prior, cur.X-prev.X, cur.Y-prev.Y)
	if !m.Moving && !hasPrior {
		for n := 2; n <= 12; n++ {
			a, b := sample(t-float64(n-1)*step), sample(t-float64(n)*step)
			last := animalart.ResolveMotion(prior, a.X-b.X, a.Y-b.Y)
			if last.Moving {
				last.Moving = false
				return last
			}
		}
	}
	return m
}

func (g *riverGame) riverPenAnimalPose(o r.Object, j int) (world.Vec, animalart.Motion) {
	f := float64(g.frame%120) / 120
	pos := g.s.AnimalPos(o, j, f)
	last, ok := g.animalHeadings.pen[o.Herd[j].ID]
	ok = ok && g.animalHeadings.owner == g.s && last.same(o, j)
	if ok && last.frame == g.frame && last.clock == g.riverAnimalClock() && last.pos == pos {
		return pos, last.face
	}
	prior := animalart.DefaultMotion()
	if ok {
		prior = last.face
	}
	return pos, localAnimalMotion(func(sub float64) world.Vec { return g.s.AnimalPos(o, j, sub) }, f, 1./120, prior, ok)
}

// Update-time transient observations of real pen positions. AnimalPos is
// already the final pen-relative position; no renderer guess, player motion,
// camera shift, save state, collision or livestock production is involved.
func (g *riverGame) updateRiverAnimalHeadings() {
	if g.s == nil || g.s.InTown() {
		return
	}
	h := &g.animalHeadings
	if h.owner != g.s {
		h.owner = g.s
		h.pen = nil
	}
	if h.pen == nil {
		h.pen = make(map[int]riverPenHeading)
	}
	clock := g.riverAnimalClock()
	for i, o := range g.s.Objects {
		if !o.Kind.Pen() {
			continue
		}
		if o.IsCustomPen() {
			g.updateCustomPenHeadings(i, o, clock)
			continue
		}
		for j, a := range o.Herd {
			pos := g.s.AnimalPos(o, j, float64(g.frame%120)/120)
			last, ok := h.pen[a.ID]
			var m animalart.Motion
			if ok && last.same(o, j) && last.frame+1 == g.frame && last.clock+1 == clock {
				m = animalart.ResolveMotion(last.face, pos.X-last.pos.X, pos.Y-last.pos.Y)
			} else {
				_, m = g.riverPenAnimalPose(o, j)
			}
			h.pen[a.ID] = riverPenHeading{pos: pos, face: m, foot: o.Foot, slot: j, frame: g.frame, clock: clock, kind: o.Kind}
		}
	}
	for id, p := range h.pen {
		if p.frame != g.frame {
			delete(h.pen, id)
		}
	}
}
func riverLakeDuckPose(index, frame int) (world.Vec, animalart.Motion) {
	base := r.At(94+index*2, 154+index*2).Center()
	sample := func(t float64) world.Vec { return base.Add(world.Vec{X: 16 * math.Sin(t+float64(index))}) }
	t := float64(frame) / 60
	return sample(t), localAnimalMotion(sample, t, 1./60, animalart.DefaultMotion(), false)
}
