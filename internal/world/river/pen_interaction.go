package river

import "cozyfarm.local/golang/internal/world"

// PenAtDoor checks an exact, current state-bound pen reference and the
// persisted player's real reachable entrance. It never falls back to another
// building (unlike Nearby) or accepts a client-provided position.
func (s *State) PenAtDoor(ref PenRef) bool {
	if s == nil || s.InTown() || s.InInterior() {
		return false
	}
	i, ok := s.ResolvePenRef(ref)
	if !ok {
		return false
	}
	d := s.Objects[i].Door()
	return d.Valid() && world.Dist2(d.Center(), s.Player) <= 25*25 && s.routeEdge(s.Player, s.doorApproach(d))
}
