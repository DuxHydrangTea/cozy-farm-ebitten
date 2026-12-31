package river

import (
	"math"

	"cozyfarm.local/golang/internal/world"
)

// FarmSweepClear is the pure farm-only counterpart of Move's axis sweep.
// The caller owns a validated State and never supplies client coordinates.
// It changes neither the pose nor resource respawn/collision caches.
func (s *State) FarmSweepClear(a, b world.Vec) bool {
	if s == nil || s.InTown() || s.InInterior() || !finiteFarmPose(a) || !finiteFarmPose(b) {
		return false
	}
	if a.X != b.X && a.Y != b.Y {
		return false
	}
	return s.contactsFree(a, b)
}

func finiteFarmPose(p world.Vec) bool {
	return !math.IsNaN(p.X) && !math.IsNaN(p.Y) && !math.IsInf(p.X, 0) && !math.IsInf(p.Y, 0)
}

// StepMMOAxisSeparated advances a continuous pose by (dx, dy) using the same
// X-then-Y axis-separated sweep order as offline River's State.Move. Every
// sweep call remains strictly axis-aligned so diagonal motion slides cleanly
// along walls without relaxing collision invariants.
func StepMMOAxisSeparated(from world.Vec, dx, dy float64, sweep func(a, b world.Vec) bool) (world.Vec, bool) {
	if sweep == nil || !finiteFarmPose(from) || math.IsNaN(dx) || math.IsNaN(dy) || math.IsInf(dx, 0) || math.IsInf(dy, 0) {
		return from, false
	}
	cur := from
	if dx != 0 {
		next := world.Vec{X: cur.X + dx, Y: cur.Y}
		if finiteFarmPose(next) && sweep(cur, next) {
			cur = next
		}
	}
	if dy != 0 {
		next := world.Vec{X: cur.X, Y: cur.Y + dy}
		if finiteFarmPose(next) && sweep(cur, next) {
			cur = next
		}
	}
	return cur, cur != from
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
