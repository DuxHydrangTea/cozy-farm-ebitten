package river

import (
	"math"

	"cozyfarm.local/golang/internal/world"
)

// FarmSweepClear is the pure farm-only counterpart of Move's axis sweep.
// The caller owns a validated State and never supplies client coordinates.
// Diagonal swept AABB is conservative: blocked even if only a corner
// of the bounding box intersects ground. No corner-cutting or tunneling.
// It changes neither the pose nor resource respawn/collision caches.
func (s *State) FarmSweepClear(a, b world.Vec) bool {
	if s == nil || s.InTown() || s.InInterior() || !finiteFarmPose(a) || !finiteFarmPose(b) {
		return false
	}
	return s.contactsFree(a, b)
}

func finiteFarmPose(p world.Vec) bool {
	return !math.IsNaN(p.X) && !math.IsNaN(p.Y) && !math.IsInf(p.X, 0) && !math.IsInf(p.Y, 0)
}

// CommitFarmPose installs an already swept server-owned position on a
// detached transaction candidate. No direct client access is permitted.
// Retry due surface respawns only here, never on every runtime movement
// tick. Existing respawn logic checks the current feet and all required exits.
func (s *State) CommitFarmPose(p world.Vec) bool {
	if !s.FarmSweepClear(p, p) {
		return false
	}
	if s.Player != p {
		s.Player = p
		s.respawnSurfaceResources(false)
	}
	return true
}
