package pasture

// LifeRoam extends the existing mutually separated lane projection with
// independently selectable spokes. Every episode leaves and returns Home;
// every possible spoke of every other animal retains the same clearance.
type LifeRoam struct {
	Home  int
	Ends  [4]int
	Count int
}

func AssignLifeRoams(g Grid, region Region, motion []Reach, base []Roam, spacingSquared int) []LifeRoam {
	out := make([]LifeRoam, len(base))
	member := make([]bool, len(g.Tiles))
	for _, p := range region.Cells {
		member[p] = true
	}
	for i, p := range base {
		out[i].Home = p.Start
		if p.End != p.Start {
			out[i].Ends[0], out[i].Count = p.End, 1
		}
	}
	for i := range out {
		z := &out[i]
		for k := range steps {
			d := steps[(z.Home+k)%len(steps)]
			b := g.adjacent(z.Home, d)
			if b < 0 || !member[b] || !g.Tiles[b].Usable || g.Tiles[b].Boundary != Open || !motion[b].Safe || motion[z.Home].Edges&d.bit == 0 || motion[b].Edges&d.rev == 0 {
				continue
			}
			duplicate := false
			for _, e := range z.Ends[:z.Count] {
				duplicate = duplicate || e == b
			}
			if duplicate {
				continue
			}
			proposed := Roam{z.Home, b}
			safe := true
			for j, other := range out {
				if i == j {
					continue
				}
				if segmentDistanceSquared(g, proposed, Roam{other.Home, other.Home}) < spacingSquared {
					safe = false
					break
				}
				for _, end := range other.Ends[:other.Count] {
					if segmentDistanceSquared(g, proposed, Roam{other.Home, end}) < spacingSquared {
						safe = false
						break
					}
				}
				if !safe {
					break
				}
			}
			if safe {
				z.Ends[z.Count] = b
				z.Count++
			}
		}
	}
	return out
}
