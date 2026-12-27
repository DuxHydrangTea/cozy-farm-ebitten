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

func livestockLegacyMotion(p r.LivestockPose) animalart.Motion {
	m := riverLivestockMotion(p)
	return animalart.Motion{Facing: m.Facing, Side: m.Side, Moving: m.Action == animalart.LivestockWalk}
}

// Legacy QA entry point now observes exactly the same domain pose as the
// live world. No sample of an obsolete sinusoidal path can drive a sprite.
func (g *riverGame) riverPenAnimalPose(o r.Object, j int) (world.Vec, animalart.Motion) {
	if g.s == nil || j < 0 || j >= len(o.Herd) {
		return world.Vec{}, animalart.DefaultMotion()
	}
	index := g.s.Index(o.Foot)
	if index < 0 || g.s.Objects[index].Kind != o.Kind || j >= len(g.s.Objects[index].Herd) || g.s.Objects[index].Herd[j].ID != o.Herd[j].ID {
		return world.Vec{}, animalart.DefaultMotion()
	}
	p, ok := g.riverLivestockPose(index, j)
	if !ok {
		return world.Vec{}, animalart.DefaultMotion()
	}
	return p.Position, livestockLegacyMotion(p)
}

// This transient observation remains available for existing QA/export checks.
// Production rendering reads the authoritative pose directly so an intervening
// layout change cannot reuse a stale frame. No map write occurs in Draw.
func (g *riverGame) updateRiverAnimalHeadings() {
	if g.s == nil || g.s.InTown() || g.s.InInterior() {
		g.animalHeadings = riverAnimalHeadings{}
		return
	}
	h := &g.animalHeadings
	if h.owner != g.s || h.pen == nil {
		h.owner = g.s
		h.pen = make(map[int]riverPenHeading)
	}
	clock := g.riverAnimalClock()
	for i, o := range g.s.Objects {
		if !o.Kind.Pen() {
			continue
		}
		var ref r.PenRef
		if o.IsCustomPen() {
			ref, _ = g.s.PenRefAt(i)
		}
		for j, a := range o.Herd {
			p, ok := g.riverLivestockPose(i, j)
			if !ok {
				delete(h.pen, a.ID)
				continue
			}
			h.pen[a.ID] = riverPenHeading{pos: p.Position, face: livestockLegacyMotion(p), foot: o.Foot, slot: j, frame: g.frame, clock: clock, kind: o.Kind, customRef: ref}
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
