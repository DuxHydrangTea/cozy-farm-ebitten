package pasture

// Roam is a single bidirectional, independently swept segment. Start == End
// is an intentional idle anchor, not an invalid position. All returned segment
// pairs have the requested clearance even when each animal is at a different
// phase, so simultaneous moving sprites cannot pass through one another.
type Roam struct{ Start, End int }

type point struct{ x, y int }

func xy(g Grid, p int) point { return point{p % g.Width, p / g.Width} }

// axisGap is the minimum distance between closed 1-D intervals.
func axisGap(a, b, c, d int) int {
	al, ah := min(a, b), max(a, b)
	cl, ch := min(c, d), max(c, d)
	return max(0, max(al, cl)-min(ah, ch))
}

// Both segments are axis-aligned or points, so the minimum squared distance
// between their bounding rectangles is the exact segment-to-segment distance.
func segmentDistanceSquared(g Grid, a, b Roam) int {
	p, q, r, s := xy(g, a.Start), xy(g, a.End), xy(g, b.Start), xy(g, b.End)
	dx, dy := axisGap(p.x, q.x, r.x, s.x), axisGap(p.y, q.y, r.y, s.y)
	return dx*dx + dy*dy
}

// AssignRoams assigns at most one one-tile out-and-back lane per already
// safe anchor. It refuses malformed/conflicting anchors and otherwise always
// returns one safe idle or moving path per anchor in input order. This is a
// conservative movement foundation, not a pathfinder that guesses art bounds.
// The world adapter must supply real species sweeps and an audited clearance.
func AssignRoams(g Grid, region Region, motion []Reach, anchors []int, spacingSquared int) ([]Roam, bool) {
	if !g.valid() || region.Reason != Ready || len(motion) != len(g.Tiles) || len(region.Cells) > MaxRegion || len(anchors) > MaxAnimals || spacingSquared <= 0 {
		return nil, false
	}
	member := make([]bool, len(g.Tiles))
	for _, p := range region.Cells {
		if p < 0 || p >= len(member) || member[p] {
			return nil, false
		}
		member[p] = true
	}
	out := make([]Roam, len(anchors))
	for i, a := range anchors {
		if a < 0 || a >= len(member) || !member[a] || !g.Tiles[a].Usable || g.Tiles[a].Boundary != Open || !motion[a].Safe || !motion[a].Anchor {
			return nil, false
		}
		out[i] = Roam{a, a}
		for _, r := range out[:i] {
			if segmentDistanceSquared(g, out[i], r) < spacingSquared {
				return nil, false
			}
		}
	}
	for i, a := range anchors {
		// Rotate preference based on stable cell rather than frame clock.
		// Test against every other animal's reserved point or chosen segment.
		for k := 0; k < len(steps); k++ {
			d := steps[(a+k)%len(steps)]
			if motion[a].Edges&d.bit == 0 {
				continue
			}
			b := g.adjacent(a, d)
			if b < 0 || !member[b] || !g.Tiles[b].Usable || g.Tiles[b].Boundary != Open || !motion[b].Safe || motion[b].Edges&d.rev == 0 {
				continue
			}
			r := Roam{a, b}
			ok := true
			for j, other := range out {
				if i != j && segmentDistanceSquared(g, r, other) < spacingSquared {
					ok = false
					break
				}
			}
			if ok {
				out[i] = r
				break
			}
		}
	}
	return out, true
}
