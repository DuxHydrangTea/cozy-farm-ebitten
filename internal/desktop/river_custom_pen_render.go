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
	if g.s == nil {
		return world.Vec{}, animalart.Motion{}, false
	}
	current, ok := g.s.PenRefAt(index)
	if !ok || current != ref {
		return world.Vec{}, animalart.Motion{}, false
	}
	p, visible := g.riverLivestockPose(index, slot)
	if !visible {
		return world.Vec{}, animalart.Motion{}, false
	}
	return p.Position, livestockLegacyMotion(p), true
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
	g.queueRiverLivestock(index, o, ox, oy, width, height, add)
}

// Capture one read-model copy per Custom pen for the whole shared render
// pass. Existing Standard pens never enter this path. No geometry is inferred
// by the renderer from the old integrated yard sizes.
func (g *riverGame) customPenRenderStatus() map[int]r.PenRenderStatus {
	scene := g.renderState()
	var out map[int]r.PenRenderStatus
	for i, o := range scene.Objects {
		if !o.IsCustomPen() {
			continue
		}
		status, ok := scene.PenRenderStatusAt(i)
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
