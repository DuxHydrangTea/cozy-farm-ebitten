//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Town, indoor and the map are mutually exclusive. Reuse one detached
// projection per preview lifetime, never for gameplay or network workers.
// The copies borrow immutable scene data only within the synchronous draw.
type mmoSceneScratch struct {
	state    r.State
	town     r.TownVisit
	room     r.HouseInterior
	visit    r.InteriorVisit
	position world.Vec
	busy     bool
}

func (v *mmoWorldView) borrowScene() *mmoSceneScratch {
	if v.sceneScratch == nil {
		v.sceneScratch = new(mmoSceneScratch)
	}
	s := v.sceneScratch
	if s.busy {
		s = new(mmoSceneScratch)
	}
	s.busy = true
	return s
}

func (s *mmoSceneScratch) release() { *s = mmoSceneScratch{} }
