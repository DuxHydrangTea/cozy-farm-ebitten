package river

// BuildReclaim is intentionally different from clearing natural objects with a tool.
type BuildReclaim uint8

const (
	ReclaimNoTarget BuildReclaim = iota
	ReclaimReturned
	ReclaimRetiredPath
	ReclaimConfirmPath
	ReclaimNatural
	ReclaimBuilding
	ReclaimStockFull
	ReclaimBlockedHinge
)

func (s *State) ReclaimBuilt(p Cell, allowRetirePath bool) BuildReclaim {
	if s.InTown() {
		return ReclaimNoTarget
	}
	i := s.Index(p)
	if i < 0 || i >= len(s.Objects) {
		return ReclaimNoTarget
	}
	k := s.Objects[i].Kind
	switch {
	case k.Natural():
		return ReclaimNatural
	case k.Interactive():
		return ReclaimBuilding
	case k == Path:
		if !allowRetirePath {
			return ReclaimConfirmPath
		}
		// Older farms may still contain placed paths, but this retired kind
		// cannot be placed again. Leave any existing legacy stock untouched.
		s.detachObject(i)
		return ReclaimRetiredPath
	case s.Stock[k] == int(^uint(0)>>1):
		return ReclaimStockFull
	default:
		if !s.Remove(i) {
			return ReclaimBlockedHinge
		}
		return ReclaimReturned
	}
}
