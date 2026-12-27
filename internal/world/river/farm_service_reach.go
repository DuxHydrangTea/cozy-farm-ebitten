package river

import "cozyfarm.local/golang/internal/world"

// FarmServiceAtDoor checks the authoritative grounded sweep to a placed
// interactive object's actual entrance. Callers must resolve the exact
// current object identity before calling; this does not choose a nearby
// fallback or execute any interaction.
func (s *State) FarmServiceAtDoor(i int) bool {
	if s == nil || s.InTown() || s.InInterior() || i < 0 || i >= len(s.Objects) || !s.Objects[i].Kind.Interactive() {
		return false
	}
	d := s.Objects[i].Door()
	return d.Valid() && world.Dist2(s.Player, d.Center()) <= 25*25 && s.routeEdge(s.Player, s.doorApproach(d))
}
