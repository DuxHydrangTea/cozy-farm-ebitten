package river

import (
	"math"

	"cozyfarm.local/golang/internal/world"
)

type LivestockAction uint8

const (
	LivestockIdle LivestockAction = iota
	LivestockWalk
	LivestockForage
	LivestockShelter
)

// LivestockPose is presentation only. Distance is native pixels traveled
// within a leg, Elapsed is seconds within the current action.
type LivestockPose struct {
	Position          world.Vec
	Facing            string
	Action            LivestockAction
	Distance, Elapsed float64
}

type livestockTerritory struct {
	home  world.Vec
	ends  [4]world.Vec
	count int
	valid bool
}

func (s *State) standardLivestockTerritories(o Object) (out [4]livestockTerritory) {
	// Keep old proven, disjoint horizontal lanes. Additional vertical spokes
	// deliberately stay away from the central service lane, inter-row props,
	// roof and surrounding rails. All points/segments are swept on real ground.
	for j := range out {
		a := o.Foot.Add(-1-j/2*2, -2+j%2*3).Center()
		out[j].home = a
		out[j].valid = s.livestockSweep(o.Kind, a, a)
		if !out[j].valid {
			continue
		}
		for _, delta := range [...]world.Vec{{X: 16}, {Y: 8}} {
			if delta.Y != 0 && j >= 2 {
				continue // inter-row trough/nest/prop clearance, and 32px lane separation
			}
			b := a.Add(delta)
			if s.livestockSweep(o.Kind, a, b) {
				out[j].ends[out[j].count] = b
				out[j].count++
			}
		}
	}
	return out
}

func (s *State) livestockSweep(k Kind, a, b world.Vec) bool {
	half, top, bottom := 4., -2., 3.
	if k == Barn {
		half, top, bottom = 6, -3, 4
	}
	return s.freeBounds(min(a.X, b.X)-half, max(a.X, b.X)+half, min(a.Y, b.Y)+top, max(a.Y, b.Y)+bottom, currentGround)
}

// SplitMix64, independent of the simulation/weather RNG.
func livestockHash(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}
func livestockUnit(x uint64) float64 { return float64(livestockHash(x)>>11) * (1. / (1 << 53)) }
func livestockFacing(a, b world.Vec) string {
	if b.X > a.X {
		return "east"
	}
	if b.X < a.X {
		return "west"
	}
	if b.Y < a.Y {
		return "north"
	}
	return "south"
}

// LivestockPoseAt retains the authored legacy/QA cadence of two play
// seconds per simulated minute.
func (s *State) LivestockPoseAt(index, slot int, frac float64) (LivestockPose, bool) {
	return s.livestockPoseClock(index, slot, frac, 2, false)
}

// LivestockPoseAtRealtime projects the current settled calendar minute plus
// continuous real seconds within that minute. It never advances the farm
// clock and uses the same safe territory, weather and daylight constraints.
func (s *State) LivestockPoseAtRealtime(index, slot int, secondWithinMinute float64) (LivestockPose, bool) {
	return s.livestockPoseClock(index, slot, secondWithinMinute/60, 60, false)
}

// LivestockPoseAtCosmeticRealtime is an online presentation-only projection.
// Unlike the offline settled-minute query, it may cross a minute boundary
// while the client still holds the last accepted snapshot. Geometry and
// weather/daylight restrictions come from that snapshot; no world clock,
// production, RNG or gameplay state is advanced by this query. The bounded
// preview horizon also limits weather forecast work on a stale connection.
func (s *State) LivestockPoseAtCosmeticRealtime(index, slot int, secondsSinceMinute float64) (LivestockPose, bool) {
	return s.livestockPoseClock(index, slot, secondsSinceMinute/60, 60, true)
}

func (s *State) livestockPoseClock(index, slot int, frac, secondsPerMinute float64, cosmetic bool) (LivestockPose, bool) {
	if s == nil || index < 0 || index >= len(s.Objects) || math.IsNaN(frac) || math.IsInf(frac, 0) {
		return LivestockPose{}, false
	}
	o := s.Objects[index]
	if !o.Kind.Pen() || slot < 0 || slot >= len(o.Herd) {
		return LivestockPose{}, false
	}
	// PreparePenLayouts warms these projections in Update. A cold public query
	// may warm the transient cache, never mutate serialized gameplay data.
	s.ensurePenLayouts()
	return s.livestockPoseWithTerritory(o, slot, frac, secondsPerMinute, cosmetic, s.livestockTerritoryAt(index, slot))
}

// livestockTerritoryAt reads a prepared layout without regard to current herd
// count: buying/selling an animal is not a geometry change.
func (s *State) livestockTerritoryAt(index, slot int) (ter livestockTerritory) {
	o := s.Objects[index]
	if o.IsCustomPen() {
		v := s.penLayout.statuses[index]
		paths := s.penLayout.livestock[index]
		if v.Reason != PenReady || slot >= v.AnchorCapacity || slot >= v.Capacity || slot >= len(paths) {
			return ter
		}
		p := paths[slot]
		ter.home, ter.count, ter.valid = From(p.Home).Center(), p.Count, true
		for j, end := range p.Ends[:p.Count] {
			ter.ends[j] = From(end).Center()
		}
	} else {
		if slot >= 4 {
			return ter
		}
		ter = s.penLayout.standardLivestock[index][slot]
	}
	return ter
}

// LivestockVisualLayout is a detached immutable value projection exclusively
// for rendering. It contains no State pointer, pen session, Ref, Herd or
// account identity. A presentation caller must prove exact geometry and
// owner continuity before retaining it across accepted snapshots.
type LivestockVisualLayout struct {
	territories map[int][]livestockTerritory
}

func (s *State) CaptureLivestockVisualLayout() *LivestockVisualLayout {
	if s == nil {
		return nil
	}
	s.ensurePenLayouts()
	v := &LivestockVisualLayout{territories: make(map[int][]livestockTerritory)}
	for i, o := range s.Objects {
		if !o.Kind.Pen() {
			continue
		}
		n := 4
		if o.IsCustomPen() {
			p := s.penLayout.statuses[i]
			if p.Reason != PenReady {
				continue
			}
			n = min(p.Capacity, p.AnchorCapacity, len(s.penLayout.livestock[i]))
		}
		territories := make([]livestockTerritory, n)
		for j := range territories {
			territories[j] = s.livestockTerritoryAt(i, j)
		}
		v.territories[i] = territories
	}
	return v
}

// Pose evaluates only presentation with the CURRENT snapshot's herd identity,
// weather and clock. Never use this geometry to admit an action or resolve a
// PenRef. Legacy fractional minutes/realtime seconds use the same clock rule.
func (v *LivestockVisualLayout) Pose(s *State, index, slot int, frac, secondsPerMinute float64, cosmetic bool) (LivestockPose, bool) {
	if v == nil || s == nil || index < 0 || index >= len(s.Objects) || slot < 0 || (secondsPerMinute != 2 && secondsPerMinute != 60) || math.IsNaN(frac) || math.IsInf(frac, 0) {
		return LivestockPose{}, false
	}
	o := s.Objects[index]
	t := v.territories[index]
	if !o.Kind.Pen() || slot >= len(o.Herd) || slot >= len(t) {
		return LivestockPose{}, false
	}
	return s.livestockPoseWithTerritory(o, slot, frac, secondsPerMinute, cosmetic, t[slot])
}

func (s *State) livestockPoseWithTerritory(o Object, slot int, frac, secondsPerMinute float64, cosmetic bool, ter livestockTerritory) (LivestockPose, bool) {
	if !ter.valid {
		return LivestockPose{}, false
	}
	// The fixed per-ID real-second episode length and phase offset allow O(1)
	// lookup at any saved minute, with the selected clock cadence.
	// Every episode starts and ends at the same home, even if next spoke
	// changes or weather/daylight flips. No replay, random mutation or clocks.
	seed := livestockHash(uint64(o.Herd[slot].ID))
	period := 8.0 + 2.0*livestockUnit(seed+1)
	offset := period * livestockUnit(seed+2)
	limit := 1.
	if cosmetic {
		limit = Day
	}
	clock := (float64(s.Minutes)+min(limit, max(0, frac)))*secondsPerMinute + offset
	episode := uint64(math.Floor(clock / period))
	t := math.Mod(clock, period)
	key := livestockHash(seed ^ episode)
	facing := "south"
	// Evaluate a fixed weather/daylight anchor for the whole episode. The
	// deterministic forecast of its endpoint is identical before/after a
	// weather transition, so a leg cannot start or vanish mid-episode.
	startMinute := int(math.Floor((float64(episode)*period - offset) / secondsPerMinute))
	endMinute := int(math.Floor(((float64(episode)+1)*period - offset) / secondsPerMinute))
	// An accepted night/heavy-rain snapshot must never gain active
	// livestock just because the cosmetic clock predicts a later time.
	if cosmetic && (s.Hour() < 6 || s.Hour() >= 19 || s.Rain() >= .5) || s.livestockRestEpisode(startMinute, endMinute) {
		return LivestockPose{Position: ter.home, Facing: facing, Action: LivestockIdle, Elapsed: t}, true
	}
	if ter.count > 0 {
		end := ter.ends[int(key%uint64(ter.count))]
		length := math.Hypot(end.X-ter.home.X, end.Y-ter.home.Y)
		speed := 18 + 4.8*livestockUnit(key+1)
		if o.Kind == Barn {
			speed = 12 + 6*livestockUnit(key+1)
		}
		leg := max(.7, length/speed)
		// Reserve roughly equal home/destination dwell periods with
		// independently randomized split (1.5–5s under normal lanes).
		dwell := period - 2*leg
		idleAtHome := min(min(5., dwell-1.5), max(max(1.5, dwell-5.), dwell*(.38+.24*livestockUnit(key+2))))
		idleAtEnd := dwell - idleAtHome
		facing = livestockFacing(ter.home, end)
		if t >= idleAtHome && t < idleAtHome+leg {
			elapsed := t - idleAtHome
			w := elapsed / leg
			return LivestockPose{world.Vec{X: ter.home.X + (end.X-ter.home.X)*w, Y: ter.home.Y + (end.Y-ter.home.Y)*w}, facing, LivestockWalk, length * w, elapsed}, true
		}
		if t >= idleAtHome+leg && t < idleAtHome+leg+idleAtEnd {
			return s.livestockDwell(end, facing, t-idleAtHome-leg, key+3), true
		}
		if t >= idleAtHome+leg+idleAtEnd {
			elapsed := t - idleAtHome - leg - idleAtEnd
			w := elapsed / leg
			return LivestockPose{world.Vec{X: end.X + (ter.home.X-end.X)*w, Y: end.Y + (ter.home.Y-end.Y)*w}, livestockFacing(end, ter.home), LivestockWalk, length * w, elapsed}, true
		}
		// Face the inbound direction of the previous actual spoke while at home.
		prev := livestockHash(seed ^ (episode - 1))
		facing = livestockFacing(ter.ends[int(prev%uint64(ter.count))], ter.home)
	}
	return s.livestockDwell(ter.home, facing, t, key+4), true
}

func (s *State) livestockDwell(p world.Vec, facing string, t float64, key uint64) LivestockPose {
	action := LivestockIdle
	// No verified visible shelter waypoint is assumed here. In rain/night
	// use idle at the safe stationary point, never invent a roof destination
	// or interrupt a currently walking segment.
	if s.Rain() >= .5 || s.Hour() < 6 || s.Hour() >= 19 {
		action = LivestockIdle
	} else if t < 1+2*livestockUnit(key) && livestockUnit(key+1) < .70 {
		action = LivestockForage
	} else if t >= 1+2*livestockUnit(key) && livestockUnit(key+1) < .70 {
		t -= 1 + 2*livestockUnit(key)
	}
	return LivestockPose{Position: p, Facing: facing, Action: action, Elapsed: t}
}

// The episode is at most five legacy game minutes and under one realtime
// minute. Copy and forecast the
// weather cursor only to that fixed endpoint; phase jumps cost O(transitions)
// and never mutate the world's seed. Require the entire episode in daylight.
func (s *State) livestockRestEpisode(startMinute, endMinute int) bool {
	if startMinute < 0 || startMinute/Day != endMinute/Day ||
		startMinute%Day < 6*60 || endMinute%Day >= 19*60 {
		return true
	}
	w := s.weather()
	ahead := max(0, endMinute-s.Minutes)
	for ahead > 0 {
		if w.remaining > ahead {
			w.remaining -= ahead
			break
		}
		if w.remaining <= 0 {
			// Malformed non-game fixture: avoid looping or inventing motion.
			return true
		}
		ahead -= w.remaining
		w.remaining = 1
		w.advance()
	}
	return w.rain() >= .5
}
