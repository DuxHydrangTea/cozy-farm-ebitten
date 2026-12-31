package town

import (
	rivercontent "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// RiverNavigator uses the actual shipped headless River town registry, swept
// player sole, water and collision. The shared pure sweep does not allocate a
// farm State, run simulation, consult inventory or touch saves.
type RiverNavigator struct{}

func (RiverNavigator) Spawn() world.Vec {
	c := rivercontent.Active().Town.Portal.TownArrival
	return r.At(c[0], c[1]).Center()
}
func (RiverNavigator) Fits(p world.Vec) bool {
	if !finite(p) {
		return false
	}
	return r.TownSweepClear(p, p)
}
func (RiverNavigator) Step(p world.Vec, d protocol.Direction) world.Vec {
	if !finite(p) || !d.IsMoving() {
		return p
	}
	dx, dy := d.StepDelta(StepPixels)
	next, _ := r.StepMMOAxisSeparated(p, dx, dy, r.TownSweepClear)
	return next
}

// NearExit uses the exact shipped town portal reach rules.
func (RiverNavigator) NearExit(pos world.Vec) bool { return finite(pos) && r.TownPortalReach(pos) }
