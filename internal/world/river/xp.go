package river

// MaxTotalXP is the technical saturation bound, not a gameplay level cap.
const MaxTotalXP int64 = 1_000_000_000_000

// XPEvent identifies a completed, legal domain action. Zero and unknown values
// award nothing. Callers must supply the canonical catalog cycle, not elapsed
// wall time or output quantity.
type XPEvent int

const (
	XPCrop XPEvent = iota + 1
	XPAnimal
	XPHive
	XPProcess
	XPFish
	XPTree
	XPResource
)

// XPFor returns the initial XP tuning per completed event. For a timed event,
// an absent/nonpositive duration has the documented zero-hour fallback.
func XPFor(event XPEvent, cycleMinutes int64) int64 {
	var hours int64
	if cycleMinutes > 0 {
		// Avoid overflow even when cycleMinutes is MaxInt64.
		hours = min(24, 1+(cycleMinutes-1)/60)
	}
	switch event {
	case XPCrop:
		return 4 + hours
	case XPAnimal, XPHive:
		return 6 + hours
	case XPProcess:
		return 5 + hours
	case XPFish:
		return 6
	case XPTree:
		return 4
	case XPResource:
		return 3
	default:
		return 0
	}
}

// AwardXP adds a positive award after the caller has completed its mutation.
// Invalid state is left unchanged for validation to reject, rather than repaired
// or converted into a reward. The subtraction prevents addition overflow.
func (s *State) AwardXP(amount int64) {
	if amount <= 0 || s.TotalXP < 0 || s.TotalXP >= MaxTotalXP {
		return
	}
	s.TotalXP += min(amount, MaxTotalXP-s.TotalXP)
}

// XPProgressView contains derived data only; TotalXP is the persisted truth.
type XPProgressView struct {
	Level, Current, Required, Total int64
}

// xpThreshold returns the XP for level n+1, where n is the number of
// completed levels. The closed-form sum is exact and safe for 0 <= n <= 10000.
func xpThreshold(n int64) int64 {
	return 100*n + 20*n*(n-1) + 5*n*(n-1)*(2*n-1)/6
}

// XPProgress derives the view from cumulative XP without scanning each level
// or using floating-point arithmetic. Out-of-range view input is clamped;
// persisted state must pass State.Validate instead.
func XPProgress(total int64) XPProgressView {
	total = max(0, min(total, MaxTotalXP))
	// xpThreshold(10000) > MaxTotalXP. The upper bound is exclusive.
	lo, hi := int64(0), int64(10000)
	for lo+1 < hi {
		mid := lo + (hi-lo)/2
		if xpThreshold(mid) <= total {
			lo = mid
		} else {
			hi = mid
		}
	}
	return XPProgressView{
		Level: lo + 1, Current: total - xpThreshold(lo),
		Required: 100 + 40*lo + 5*lo*lo, Total: total,
	}
}
