package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	"strings"
)

// Opt-in native game evidence, not a posed composite: walk through the usual
// gate and choose a reachable neighboring public stance and a real clock sample.
func (g *riverGame) prepareHouseholderQA(scene string) (bool, error) {
	const prefix = "town-chore:"
	if !strings.HasPrefix(scene, prefix) {
		return false, nil
	}
	id, key, ok := strings.Cut(strings.TrimPrefix(scene, prefix), ":")
	if !ok || id == "" || key == "" {
		return true, fmt.Errorf("use town-chore:<resident>:<motion>")
	}
	if err := g.prepareTownQA("town-square"); err != nil {
		return true, err
	}
	s := g.s
	base := s.Minutes / r.Day * r.Day
	for m := 360; m < 1380; m++ {
		s.Minutes = base + m
		for sub := 0; sub < r.TownLifeTicksPerMinute; sub += 13 {
			f := s.TownLife(sub, false)
			for _, a := range f.Actors[:f.Count] {
				if a.ID != id || a.Motion != key || a.Opacity < 1 {
					continue
				}
				// Pick a visible mid-pose rather than the resting first column.
				rate := 8
				if key == "walk" || strings.HasSuffix(key, "-walk") {
					rate = 7
				}
				if (a.PoseTick/rate)%6 != 3 {
					continue
				}
				p := r.Locate(a.Pos)
				for _, off := range [][2]int{{2, -2}, {2, 2}, {2, 0}, {1, -1}, {1, 1}, {0, -2}, {-2, 0}} {
					dst := p.Add(off[0], off[1])
					if !s.Fits(dst.Center()) {
						continue
					}
					if _, err := townQAPath(s, dst); err != nil {
						continue
					}
					if err := g.townQAWalk(dst); err != nil {
						return true, err
					}
					s.Minutes = base + m
					g.frame = g.frame - g.frame%r.TownLifeTicksPerMinute + sub
					g.dir = r.At(-1, 0)
					g.follow.reset(s.Player)
					fmt.Printf("PASS: live household pose %s/%s %s faces %s at %v at %02d:%02d; visitor reached %v\n", a.ID, a.Look, key, a.Facing, p, m/60, m%60, dst)
					return true, nil
				}
			}
		}
	}
	return true, fmt.Errorf("could not observe %s on %s from a reachable town street", id, key)
}
