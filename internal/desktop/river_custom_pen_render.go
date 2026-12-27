package desktop

import (
	"cozyfarm.local/golang/internal/animalart"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Custom pens derive all positions from the world adapter. A false pose
// means sheltered/unavailable (not an animal at the world origin).
func (g *riverGame) customPenAnimalPose(index, slot int, ref r.PenRef) (world.Vec, animalart.Motion, bool) {
	o := g.s.Objects[index]
	f := float64(g.frame%120) / 120
	pos, visible := g.s.PenAnimalPose(index, slot, f)
	if !visible {
		return world.Vec{}, animalart.Motion{}, false
	}
	last, ok := g.animalHeadings.pen[o.Herd[slot].ID]
	ok = ok && g.animalHeadings.owner == g.s && last.same(o, slot) && last.customRef == ref
	if ok && last.frame == g.frame && last.clock == g.riverAnimalClock() && last.pos == pos {
		return pos, last.face, true
	}
	prior := animalart.DefaultMotion()
	if ok {
		prior = last.face
	}
	m := localAnimalMotion(func(sub float64) world.Vec {
		if p, ok := g.s.PenAnimalPose(index, slot, sub); ok {
			return p
		}
		return pos
	}, f, 1./120, prior, ok)
	return pos, m, true
}

func (g *riverGame) updateCustomPenHeadings(index int, o r.Object, clock int) {
	ref, ok := g.s.PenRefAt(index)
	if !ok {
		return
	}
	h := &g.animalHeadings
	for j, a := range o.Herd {
		pos, motion, visible := g.customPenAnimalPose(index, j, ref)
		if !visible {
			// A sheltered actor cannot carry a stale facing into a later
			// yard. It has no visible sprite or depth-queue entry.
			delete(h.pen, a.ID)
			continue
		}
		h.pen[a.ID] = riverPenHeading{pos: pos, face: motion, foot: o.Foot, slot: j, frame: g.frame, clock: clock, kind: o.Kind, customRef: ref}
	}
}

// Exact art uses native 32px cells, horizontal pivot16 and footY24/27.
// Cull each animal's whole native sprite, including transparent margin; this
// conservatively retains silhouettes on viewport and full-farm boundaries.
func customPenAnimalInView(pos world.Vec, species, ox, oy, width, height int) bool {
	footY := 24
	if species == farm.Cow {
		footY = 27
	}
	return pos.X+16 > float64(ox) && pos.X-16 < float64(ox+width) &&
		pos.Y+float64(32-footY) > float64(oy) && pos.Y-float64(footY) < float64(oy+height)
}

func (g *riverGame) queueCustomPenAnimals(index int, o r.Object, ox, oy, width, height int, add func(int, func())) {
	ref, ok := g.s.PenRefAt(index)
	if !ok {
		return
	}
	species := farm.Cow
	if o.Kind == r.Coop {
		species = farm.Chicken
	}
	for slot, animal := range o.Herd {
		pos, motion, visible := g.customPenAnimalPose(index, slot, ref)
		if !visible || !customPenAnimalInView(pos, species, ox, oy, width, height) {
			continue
		}
		add(int(pos.Y), func() {
			g.animals.DrawMotion(g.view, species, pos.X-float64(ox), pos.Y-float64(oy), 1, float64(g.frame)/60, animal.ID, motion, g.s.Rain(), false)
		})
	}
}

// Capture one read-model copy per Custom pen for the whole shared render
// pass. Existing Standard pens never enter this path. No geometry is inferred
// by the renderer from the old integrated yard sizes.
func (g *riverGame) customPenRenderStatus() map[int]r.PenRenderStatus {
	var out map[int]r.PenRenderStatus
	for i, o := range g.s.Objects {
		if !o.IsCustomPen() {
			continue
		}
		status, ok := g.s.PenRenderStatusAt(i)
		if !ok {
			continue
		}
		if out == nil {
			out = make(map[int]r.PenRenderStatus)
		}
		out[i] = status
	}
	return out
}

func (g *riverGame) queueCustomPenEntities(index int, o r.Object, status r.PenRenderStatus, ox, oy, width, height int, add func(int, func())) {
	g.queueCustomPenTrough(status, ox, oy, width, height, add)
	g.queueCustomPenAnimals(index, o, ox, oy, width, height, add)
}
