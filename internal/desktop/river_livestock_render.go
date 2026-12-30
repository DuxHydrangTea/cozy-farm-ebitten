package desktop

import (
	"cozyfarm.local/golang/internal/animalart"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// River poses are deterministic projections of the exact durable minute,
// current simulation fraction and stable animal identity. No prior Draw
// depends on the camera, global sprite clock, or visual motion preference.
func riverLivestockMotion(p r.LivestockPose) animalart.LivestockMotion {
	m := animalart.LivestockMotion{Facing: farm.West, Side: farm.West, Distance: p.Distance, Elapsed: p.Elapsed}
	switch p.Facing {
	case "east":
		m.Facing, m.Side = farm.East, farm.East
	case "west":
		m.Facing, m.Side = farm.West, farm.West
	case "north":
		m.Facing = farm.North
	case "south":
		m.Facing, m.Side = farm.South, farm.East
	}
	switch p.Action {
	case r.LivestockWalk:
		m.Action = animalart.LivestockWalk
	case r.LivestockForage:
		m.Action = animalart.LivestockForage
	case r.LivestockShelter:
		m.Action = animalart.LivestockShelter
	default:
		m.Action = animalart.LivestockIdle
	}
	return m
}
func (g *riverGame) riverLivestockPose(index, slot int) (r.LivestockPose, bool) {
	if g.s == nil {
		return r.LivestockPose{}, false
	}
	if second, active := g.mmoCosmeticSecond(); active {
		// Full-map export is pinned to the accepted durable cursor, not the
		// live presentation phase.
		if g.treeRenderExport {
			return g.s.LivestockPoseAtRealtime(index, slot, float64(g.s.Realtime.AppliedUnix%60))
		}
		if layout := g.mmoLivestockVisualLayout(); layout != nil {
			return layout.Pose(g.s, index, slot, second/60, 60, true)
		}
		return g.s.LivestockPoseAtCosmeticRealtime(index, slot, second)
	}
	active, second := g.realtimeVisualSecond()
	return g.riverLivestockPoseWithClock(index, slot, active, second)
}

// Call this with the frame's accepted realtime snapshot. The legacy path
// deliberately ignores second so old scripted QA keeps the same cadence.
func (g *riverGame) riverLivestockPoseWithClock(index, slot int, realtime bool, second float64) (r.LivestockPose, bool) {
	if g.s == nil {
		return r.LivestockPose{}, false
	}
	if layout := g.mmoLivestockVisualLayout(); layout != nil {
		if realtime {
			return layout.Pose(g.s, index, slot, second/60, 60, false)
		}
		return layout.Pose(g.s, index, slot, float64(g.frame%120)/120, 2, false)
	}
	if realtime {
		return g.s.LivestockPoseAtRealtime(index, slot, second)
	}
	return g.s.LivestockPoseAt(index, slot, float64(g.frame%120)/120)
}
func (g *riverGame) queueRiverLivestock(index int, o r.Object, ox, oy, width, height int, add func(int, func())) {
	species := farm.Cow
	if o.Kind == r.Coop {
		species = farm.Chicken
	}
	reduced := g.ui != nil && g.ui.reduced
	for slot := range o.Herd {
		pose, visible := g.riverLivestockPose(index, slot)
		p := pose.Position
		if !visible || !customPenAnimalInView(p, species, ox, oy, width, height) {
			continue
		}
		m := riverLivestockMotion(pose)
		add(int(p.Y), func() {
			x, y := p.X-float64(ox), p.Y-float64(oy)
			if !g.animals.DrawLivestock(g.view, species, x, y, 1, m, reduced) {
				g.drawRiverLivestockFallback(species, world.Vec{X: x, Y: y}, m)
			}
		})
	}
}

// Optional art is only a rendering concern. A missing sheet must not
// silently hide a visible domain animal. Tiny procedural fallback retains
// the foot anchor, depth, species and left/right facing without animation.
func (g *riverGame) drawRiverLivestockFallback(species int, p world.Vec, m animalart.LivestockMotion) {
	x, y := p.X, p.Y
	if species == farm.Chicken {
		fill(g.view, x-6, y-1, 12, 2, moss)
		fill(g.view, x-4, y-11, 8, 8, cream)
		fill(g.view, x-2, y-4, 1, 4, wood)
		fill(g.view, x+2, y-4, 1, 4, wood)
		side := -1.
		if m.Side == farm.East {
			side = 1
		}
		fill(g.view, x+side*4-2, y-14, 4, 6, cream)
		fill(g.view, x+side*6-1, y-12, 2, 2, gold)
		fill(g.view, x+side*4, y-13, 1, 1, ink)
		fill(g.view, x+side*4-1, y-16, 2, 2, clay)
		return
	}
	fill(g.view, x-9, y-1, 18, 2, moss)
	fill(g.view, x-8, y-14, 16, 9, cream)
	fill(g.view, x-7, y-6, 2, 6, wood)
	fill(g.view, x+5, y-6, 2, 6, wood)
	fill(g.view, x-7, y-13, 4, 4, ink)
	fill(g.view, x+1, y-10, 4, 3, ink)
	if m.Facing == farm.North || m.Facing == farm.South {
		dy := -6.
		if m.Facing == farm.North {
			dy = -17
		}
		fill(g.view, x-4, y+dy, 8, 5, cream)
		return
	}
	side := -1.
	if m.Side == farm.East {
		side = 1
	}
	fill(g.view, x+side*7-4, y-17, 8, 8, cream)
	fill(g.view, x+side*8-2, y-13, 4, 3, track)
	fill(g.view, x+side*8, y-16, 1, 1, ink)
}
