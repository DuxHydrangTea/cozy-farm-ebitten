package rivercontent

import "fmt"

const (
	TownLifeTicksPerMinute = 120
	TownLifeWalkCellTicks  = 40
	TownLifeSlotTicks      = TownLifeSlotMinutes * TownLifeTicksPerMinute
	TownLifePhaseMaxLeg    = TownLifeSlotTicks / TownLifeWalkCellTicks
	TownLifeFadeTicks      = 36
)

type TownWalkPhase struct {
	Hours    [2]int   `json:"hours"`
	Stops    [][2]int `json:"stops"`                 // same home-relative coordinates as legacy stops
	Dwell    []int    `json:"dwell_ticks,omitempty"` // one per stop; default 48
	Activity string   `json:"activity"`              // stable design/debug ID, not saved or used as an interaction
	segments []TownPhaseSegment
	period   int
}

type TownPhaseSegment struct {
	From, To   [2]int
	Start, End int
	Facing     string
}

func (p *TownWalkPhase) Period() int { return p.period }

// SegmentAt returns the compiled segment of one complete tour. Inactive slots
// only freeze active time at a whole-slot boundary, never mid-leg.
func (p *TownWalkPhase) SegmentAt(phase int) (TownPhaseSegment, bool) {
	for _, s := range p.segments {
		if phase >= s.Start && phase < s.End {
			return s, true
		}
	}
	return TownPhaseSegment{}, false
}

func TownLifeActive(t, slot int) int {
	const cycle = TownLifeCycleMinutes * TownLifeTicksPerMinute
	return (t/cycle)*TownLifeSlotTicks + min(max(t%cycle-slot*TownLifeSlotTicks, 0), TownLifeSlotTicks)
}

func TownPhaseStart(t, slot int) int {
	v := TownLifeActive(t, slot)
	return (v + TownLifeSlotTicks - 1) / TownLifeSlotTicks * TownLifeSlotTicks
}

// Bounds is the full-tour domain in the resident's active-time clock.
func (p *TownWalkPhase) activeBounds(slot int) (start, limit int) {
	start = TownPhaseStart((p.Hours[0]+1)*TownLifeTicksPerMinute, slot)
	end := TownLifeActive((p.Hours[1]-1)*TownLifeTicksPerMinute, slot)
	if p.period > 0 && end > start {
		limit = (end - start) / p.period * p.period
	}
	return
}

// Sample uses the same bounded timeline for validation and live projection.
// A false result means the resident is at their home for this tick.
func (p *TownWalkPhase) Sample(tick, slot int) (TownPhaseSegment, int, bool) {
	start, limit := p.activeBounds(slot)
	elapsed := TownLifeActive(tick, slot) - start
	if elapsed < 0 || elapsed >= limit || p.period <= 0 {
		return TownPhaseSegment{}, 0, false
	}
	phase := elapsed % p.period
	seg, ok := p.SegmentAt(phase)
	return seg, phase, ok
}

func phaseStationaryAt(p *TownWalkPhase, tick, slot int, offset [2]int) bool {
	seg, phase, ok := p.Sample(tick, slot)
	if !ok {
		return offset == [2]int{}
	}
	if seg.From == seg.To {
		return seg.From == offset
	}
	// An inactive slot can only freeze at a waypoint. The next leg may
	// begin exactly there; frame projection reports Moving=false.
	return tick/TownLifeSlotTicks%3 != slot && phase == seg.Start && seg.From == offset
}

// Work must actually sample a stationary actor during its authored hours,
// not merely list a matching waypoint. Inspect at most the day’s 480
// active-slot blocks and their stationary segment starts, not every tick.
func phaseWorkWitness(w *TownWalk, work TownWork, home [2]int) bool {
	offset := [2]int{work.At[0] - home[0], work.At[1] - home[1]}
	for i := range w.Phases {
		p := &w.Phases[i]
		lo := max(p.Hours[0], work.Hours[0]) * TownLifeTicksPerMinute
		hi := min(p.Hours[1], work.Hours[1]) * TownLifeTicksPerMinute
		if w.Retire {
			// Match routinePose's fully visible (Opacity==1) contract.
			lo = max(lo, w.Open*TownLifeTicksPerMinute+TownLifeFadeTicks-1)
			hi = min(hi, w.Close*TownLifeTicksPerMinute-TownLifeFadeTicks+1)
		}
		start, limit := p.activeBounds(w.Slot)
		for lo < hi {
			blockEnd := min(hi, (lo/TownLifeSlotTicks+1)*TownLifeSlotTicks)
			if phaseStationaryAt(p, lo, w.Slot, offset) || phaseStationaryAt(p, blockEnd-1, w.Slot, offset) {
				return true
			}
			if lo/TownLifeSlotTicks%3 == w.Slot && limit > 0 {
				// Active clock advances 1:1 within this block.
				raw := TownLifeActive(lo, w.Slot) - start
				from, to := max(raw, 0), min(raw+blockEnd-lo, limit)
				if from < to {
					for _, seg := range p.segments {
						if seg.From != offset || seg.To != offset {
							continue
						}
						// First stationary-segment occurrence at/after from.
						k := from/p.period*p.period + seg.Start
						if k < from {
							k += p.period
						}
						if k < to && phaseStationaryAt(p, lo+k-raw, w.Slot, offset) {
							return true
						}
					}
				}
			}
			lo = blockEnd
		}
	}
	return false
}

func phaseFacing(a, b [2]int) string {
	switch {
	case b[1] < a[1]:
		return "west"
	case b[1] > a[1]:
		return "east"
	case b[0] < a[0]:
		return "north"
	default:
		return "south"
	}
}

// This preparation runs once when validating content; no pathfinding,
// allocations or state changes are needed when projecting a live pose.
func (p *TownWalkPhase) compile(work []TownWork, home [2]int) {
	p.segments = nil
	now, prev, facing := 0, [2]int{}, "south"
	appendSegment := func(n int, to [2]int) {
		if n <= 0 {
			return
		}
		p.segments = append(p.segments, TownPhaseSegment{prev, to, now, now + n, facing})
		now += n
		prev = to
	}
	for i := 0; i <= len(p.Stops); i++ {
		var q [2]int
		dwell := 48
		if i < len(p.Stops) {
			q = p.Stops[i]
			if len(p.Dwell) > 0 {
				dwell = p.Dwell[i]
			}
		}
		dy, dx := q[0]-prev[0], q[1]-prev[1]
		duration := (max(dy, -dy) + max(dx, -dx)) * TownLifeWalkCellTicks
		remain := TownLifeSlotTicks - now%TownLifeSlotTicks
		if duration > remain {
			appendSegment(remain, prev)
		}
		facing = phaseFacing(prev, q)
		appendSegment(duration, q)
		for _, w := range work {
			if w.At == [2]int{home[0] + q[0], home[1] + q[1]} &&
				max(w.Hours[0], p.Hours[0]) < min(w.Hours[1], p.Hours[1]) {
				dwell = max(dwell, w.Dwell)
			}
		}
		appendSegment(dwell, q)
	}
	if rem := now % TownLifeSlotTicks; rem != 0 {
		appendSegment(TownLifeSlotTicks-rem, [2]int{})
	}
	p.period = now
}

func validatePhases(w *TownWalk, work []TownWork, home [2]int, validateRoute func([][2]int, int, bool) error) error {
	if len(w.Phases) == 0 {
		return nil
	}
	if len(w.Phases) > 4 {
		return fmt.Errorf("at most four phase windows")
	}
	expected := w.Open
	for i := range w.Phases {
		p := &w.Phases[i]
		bad := func(s string) error { return fmt.Errorf("phase[%d]: %s", i, s) }
		if !validID(p.Activity) || p.Hours[0] != expected || p.Hours[1] > w.Close || !validTownMinuteWindow(p.Hours[0], p.Hours[1], 90) {
			return bad("phases must partition the awake shift into contiguous windows of at least 90 minutes")
		}
		expected = p.Hours[1]
		if len(p.Stops) < 1 || len(p.Stops) > 15 || len(p.Dwell) != 0 && len(p.Dwell) != len(p.Stops) {
			return bad("expected 1..15 stops and either no dwell list or one duration per stop")
		}
		for _, n := range p.Dwell {
			if n < 12 || n > 540 {
				return bad("dwell ticks outside 12..540")
			}
		}
		if err := validateRoute(p.Stops, TownLifePhaseMaxLeg, true); err != nil {
			return bad(err.Error())
		}
		p.compile(work, home)
		start := TownPhaseStart((p.Hours[0]+1)*TownLifeTicksPerMinute, w.Slot)
		end := TownLifeActive((p.Hours[1]-1)*TownLifeTicksPerMinute, w.Slot)
		if p.period <= 0 || p.period > end-start {
			return bad("window cannot complete one closed tour")
		}
	}
	if expected != w.Close {
		return fmt.Errorf("phase windows do not cover entire awake shift")
	}
	for _, job := range work {
		if !phaseWorkWitness(w, job, home) {
			return fmt.Errorf("work %q never reaches a fully visible stationary stop during its hours", job.Motion)
		}
	}
	return nil
}
