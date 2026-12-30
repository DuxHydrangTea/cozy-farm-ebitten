package river

import (
	"slices"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
)

// MMOIndoorRoomID is the sole authored room admitted by MMO v1.
const MMOIndoorRoomID = "river.main-house"

// IndoorGeometry is the immutable, native farmhouse collision projection
// used by an authoritative indoor actor. It owns a copy of the placements
// and references the read-only activated registry. No State, inventory,
// realtime clock, visit, or database lookup is needed per movement step.
type IndoorGeometry struct {
	registry   *rc.Registry
	room       *rc.InteriorRoom
	placements []InteriorPlacement
}

// NewIndoorGeometry accepts only an already initialized native farmhouse.
// It validates the same layout/routes as a native save, and fails closed if
// the optional authored room is absent or a different room was requested.
func (s *State) NewIndoorGeometry() (*IndoorGeometry, error) {
	if s == nil || s.InTown() || s.Interior == nil {
		return nil, ErrInteriorUnavailable
	}
	registry := rc.Active()
	room := ActiveInteriorRoom()
	if room == nil || room.ID != MMOIndoorRoomID || s.Interior.HouseID != MainHouseInteriorID || s.Interior.RoomID != room.ID {
		return nil, ErrInteriorUnavailable
	}
	if err := s.validateInterior(false); err != nil {
		return nil, err
	}
	return &IndoorGeometry{registry: registry, room: room, placements: slices.Clone(s.Interior.Placements)}, nil
}

// Ready fails closed if a different registry is activated. Activation is a
// startup operation; never mix a stale room with a new player sole.
func (g *IndoorGeometry) Ready() bool {
	return g != nil && g.registry == rc.Active() && g.room != nil && g.room.ID == MMOIndoorRoomID
}
func (g *IndoorGeometry) RoomID() string {
	if !g.Ready() {
		return ""
	}
	return g.room.ID
}
func (g *IndoorGeometry) Spawn() world.Vec {
	if !g.Ready() {
		return world.Vec{}
	}
	return interiorDoor(g.room)
}
func (g *IndoorGeometry) Fits(p world.Vec) bool { return g.SweepClear(p, p) }

// SweepClear uses the exact native MoveInterior cardinal swept sole.
// Diagonal, nonfinite, out-of-room and furniture-crossing inputs fail closed.
func (g *IndoorGeometry) SweepClear(a, b world.Vec) bool {
	return g.Ready() && finiteFarmPose(a) && finiteFarmPose(b) && (a.X == b.X || a.Y == b.Y) && interiorSweep(g.room, g.placements, a, b)
}
func (g *IndoorGeometry) NearExit(p world.Vec) bool {
	if !g.Fits(p) {
		return false
	}
	return interiorNearExit(g.room, g.placements, p)
}

// RoutesFrom is intentionally used only on entry/rebuild/command/exit.
// It runs the native four-pixel route validator, not a per-frame BFS.
func (g *IndoorGeometry) RoutesFrom(p world.Vec) bool {
	return g.Fits(p) && interiorRoutes(g.room, g.placements, p)
}
func (g *IndoorGeometry) SameLayout(other *IndoorGeometry) bool {
	return g.Ready() && other.Ready() && g.registry == other.registry && g.room == other.room && slices.Equal(g.placements, other.placements)
}
