package river

import "cozyfarm.local/golang/internal/world"

// CommerceServiceDoorNear checks an identified farm material stall or legacy
// batch station using the grounded movement sweep, not just proximity and
// individually free endpoints. The caller resolves the exact foot and kind
// against the authoritative state before passing the server-owned index.
// This is a read-only guard; it does not open, move, or interact with anything.
func (s *State) CommerceServiceDoorNear(i int) bool {
	if s == nil || s.InTown() || s.InInterior() || i < 0 || i >= len(s.Objects) {
		return false
	}
	o := s.Objects[i]
	switch o.Kind {
	case Stall, Glass, Mill, Windmill:
	default:
		return false
	}
	d := o.Door()
	return d.Valid() && world.Dist2(s.Player, d.Center()) <= 25*25 && s.routeEdge(s.Player, d.Center())
}
