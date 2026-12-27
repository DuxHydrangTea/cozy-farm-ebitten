package river

import (
	"cozyfarm.local/golang/internal/world"
	"math"
)

// VisitorRoute follows a traversable lane between the house and the well.
// Rebuild only after a change to the layout, never in the drawing loop.
func (s *State) VisitorRoute() []Cell {
	start, end := s.Objects[0].Door(), s.Objects[2].Door()
	startAt, endAt := s.doorApproach(start), s.doorApproach(end)
	node := func(p Cell) world.Vec {
		if p == start {
			return startAt
		}
		if p == end {
			return endAt
		}
		return p.Center()
	}
	var prev [Size]int
	q := []Cell{end}
	prev[end.ID()] = end.ID() + 1
	for i := 0; i < len(q); i++ {
		p := q[i]
		if p == start {
			path := []Cell{start}
			for p != end {
				p = From(prev[p.ID()] - 1)
				path = append(path, p)
			}
			return path
		}
		for _, d := range []Cell{{1, 0}, {0, -1}, {0, 1}, {-1, 0}} {
			n := p.Add(d.Row, d.Col)
			if n.Valid() && prev[n.ID()] == 0 && s.routeEdge(node(p), node(n)) {
				prev[n.ID()] = p.ID() + 1
				q = append(q, n)
			}
		}
	}
	return []Cell{start}
}

// VisitorPose computes the farm visitor's position and animation together.
// The route and three daily trips still run between 06:00 and 18:00. Rather
// than spreading tiny fractions of a tile over four game hours (which made
// Mira walk in place), reserve real walking windows around 07/09, 11/13,
// and 15/17, with idle dwell at each endpoint. One game minute is two
// seconds of legacy active play, or sixty in realtime. Weather still
// shortens how far she ventures.
type VisitorPose struct {
	Position world.Vec
	Facing   string
	Walking  bool
	Column   int
}

// VisitorAnimation preserves the legacy accelerated fixture clock.
func (s *State) VisitorAnimation(route []Cell, frac float64) VisitorPose {
	return s.visitorAnimationClock(route, frac, 2)
}

// VisitorAnimationRealtime keeps the three calendar trips but walks them at
// the same native pixel/real second gait as legacy play. For the same settled
// calendar minute the caller supplies continuous seconds within that minute.
func (s *State) VisitorAnimationRealtime(route []Cell, secondWithinMinute float64) VisitorPose {
	return s.visitorAnimationClock(route, secondWithinMinute/60, 60)
}
func (s *State) visitorAnimationClock(route []Cell, frac, secondsPerMinute float64) VisitorPose {
	if len(route) == 0 {
		return VisitorPose{Facing: "south"}
	}
	node := func(i int) world.Vec {
		if i == 0 || i == len(route)-1 {
			return s.doorApproach(route[i])
		}
		return route[i].Center()
	}
	if math.IsNaN(frac) || math.IsInf(frac, 0) {
		frac = 0
	}
	minutes := float64(s.Minutes%Day) + max(0, min(1, frac))
	idle := int(minutes*secondsPerMinute*3) % 6 // 3 fps breathing/blink, paused with clock
	pose := VisitorPose{Position: node(0), Facing: "south", Column: idle}
	if len(route) == 1 || minutes < 360 || minutes >= 1080 {
		return pose
	}

	// The path consists of cardinal tile segments, with only the two door
	// approaches potentially shorter. Travel remains along those segments.
	// Choose the excursion's range from a fixed forecast phase for the
	// entire four-hour trip (including dwell), never the instantaneous
	// cloud amount. The target is in the future throughout this trip;
	// recomputing from today's advancing weather cursor or a reloaded
	// save yields the same phase. Weather transitions therefore cannot
	// drag an idle visitor around or change a walk's target in mid-trip.
	cycleEnd := 360 + (int((minutes-360)/240)+1)*240
	clouds := s.visitorForecastClouds(cycleEnd - s.Minutes%Day)
	extent := 1 - min(1, clouds/.75)

	// Measure the first/last door offsets exactly. Interior route
	// segments are always one cardinal tile, so this stays O(1).
	first := math.Sqrt(world.Dist2(pose.Position, node(1)))
	last := first
	length := first
	if len(route) > 2 {
		last = math.Sqrt(world.Dist2(node(len(route)-2), node(len(route)-1)))
		length += float64(len(route)-3)*Tile + last
	}
	distance := extent * length
	if distance < 1 {
		return pose // no visible trip in near-total overcast
	}
	// About 40 logical pixels/s for normal routes; cap only enormous
	// player-authored detours so that outward and return windows cannot overlap.
	duration := max(1./(secondsPerMinute*60), min(100, distance/(40*secondsPerMinute)))
	cycle := math.Mod(minutes-360, 240)
	outStart, outEnd := 60-duration/2, 60+duration/2
	backStart, backEnd := 180-duration/2, 180+duration/2
	progress, traveled := 0., 0.
	returning := false
	switch {
	case cycle < outStart:
		return pose
	case cycle < outEnd:
		progress = (cycle - outStart) / duration
		traveled = progress * distance
		pose.Walking = true
	case cycle < backStart:
		progress = 1
	case cycle < backEnd:
		progress = 1 - (cycle-backStart)/duration
		traveled = (1 - progress) * distance
		returning, pose.Walking = true, true
	default:
		return pose
	}

	along := progress * distance
	if along >= length {
		pose.Position = node(len(route) - 1)
		pose.Walking = false
		return pose
	}
	// Resolve physical path-distance into the original routed segment.
	// At exact joints return uses the preceding segment for correct facing.
	i, u := 0, 0.
	if along <= first || len(route) == 2 {
		if first > 0 {
			u = along / first
		}
		if u == 1 && !returning && len(route) > 2 {
			i, u = 1, 0
		}
	} else if along >= length-last {
		i = len(route) - 2
		if last > 0 {
			u = (along - (length - last)) / last
		}
		if returning && u == 0 {
			i--
			u = 1
		}
	} else {
		mid := (along - first) / Tile
		i = 1 + int(mid)
		u = mid - float64(int(mid))
		if returning && u == 0 {
			i--
			u = 1
		}
	}
	a, b := node(i), node(i+1)
	pose.Position = a.Add(b.Sub(a).Scale(u))
	if !pose.Walking {
		return pose
	}
	dir := b.Sub(a)
	if returning {
		dir = dir.Scale(-1)
	}
	switch {
	case dir.X < 0:
		pose.Facing = "west"
	case dir.X > 0:
		pose.Facing = "east"
	case dir.Y < 0:
		pose.Facing = "north"
	}
	// Frame 2 is ground contact. Walk frames advance with travel, not elapsed
	// wall time, so even a short, weather-limited step cannot run in place.
	pose.Column = (2 + int(traveled/5)) % 6
	return pose
}

// Visitor is the authoritative interaction position and direction.
func (s *State) Visitor(route []Cell, frac float64) (world.Vec, string, bool) {
	p := s.VisitorAnimation(route, frac)
	return p.Position, p.Facing, p.Walking
}

// visitorForecastClouds advances a local forecast by whole weather phases,
// not per-frame minutes. A phase's characteristic clouds are used rather
// than the ramp towards the next phase, so a trip is not shortened by a
// cloud transition merely approaching after its return.
func (s *State) visitorForecastClouds(minutes int) float64 {
	w := s.weather()
	for minutes > 0 {
		remaining := max(1, w.remaining)
		if minutes < remaining {
			w.remaining -= minutes
			break
		}
		minutes -= remaining
		w.remaining = 1
		w.advance()
	}
	w.remaining = max(45, w.remaining)
	return w.clouds()
}
