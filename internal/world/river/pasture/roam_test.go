package pasture

import (
	"math"
	"slices"
	"testing"
)

func TestRoamNoOverlapAtAnyMixedPhase(t *testing.T) {
	g := newGrid(30, 30)
	rect(g, 2, 2, 24, 24)
	seed := g.at(5, 5)
	r := Analyze(g, []int{seed})[0]
	m := allReach(g)
	c := Evaluate(g, r, seed, m, 6, 3, 4)
	if c.Actual != 12 {
		t.Fatal(c.Actual)
	}
	a, ok := AssignRoams(g, r, m, c.Anchors, 4)
	again, ok2 := AssignRoams(g, r, m, c.Anchors, 4)
	if !ok || !ok2 || !slices.Equal(a, again) || len(a) != 12 {
		t.Fatalf("non-deterministic tracks %+v", a)
	}
	moving := 0
	for _, v := range a {
		if v.Start != v.End {
			moving++
		}
	}
	if moving == 0 {
		t.Fatal("all idle in open yard")
	}
	pos := func(r Roam, t float64) (float64, float64) {
		p, q := xy(g, r.Start), xy(g, r.End)
		return float64(p.x) + float64(q.x-p.x)*t, float64(p.y) + float64(q.y-p.y)*t
	}
	for i, v := range a {
		for _, w := range a[:i] {
			if segmentDistanceSquared(g, v, w) < 4 {
				t.Fatalf("conflicting segments %+v %+v", v, w)
			}
			for x := 0; x <= 10; x++ {
				for y := 0; y <= 10; y++ {
					ax, ay := pos(v, float64(x)/10)
					bx, by := pos(w, float64(y)/10)
					if math.Hypot(ax-bx, ay-by) < 2-1e-9 {
						t.Fatal("crossing tracks")
					}
				}
			}
		}
	}
}
func TestRoamMissingSweepIdlesAndBadAnchorsReject(t *testing.T) {
	g := newGrid(16, 16)
	rect(g, 2, 2, 9, 9)
	seed := g.at(5, 5)
	r := Analyze(g, []int{seed})[0]
	m := allReach(g)
	m[seed].Edges = 0
	a, ok := AssignRoams(g, r, m, []int{seed}, 4)
	if !ok || len(a) != 1 || a[0].Start != a[0].End {
		t.Fatalf("unsafe movement %+v", a)
	}
	if _, ok := AssignRoams(g, r, m, []int{seed, seed}, 4); ok {
		t.Fatal("duplicate anchors accepted")
	}
	if _, ok := AssignRoams(g, r, m, []int{g.at(1, 1)}, 4); ok {
		t.Fatal("outside anchor accepted")
	}
}

func TestLifeRoamAllSpokesSeparated(t *testing.T) {
	g := newGrid(30, 30)
	rect(g, 2, 2, 24, 24)
	seed := g.at(5, 5)
	r := Analyze(g, []int{seed})[0]
	m := allReach(g)
	c := Evaluate(g, r, seed, m, 6, 3, 4)
	base, ok := AssignRoams(g, r, m, c.Anchors, 4)
	if !ok {
		t.Fatal("base layout invalid")
	}
	life := AssignLifeRoams(g, r, m, base, 4)
	if !slices.Equal(life, AssignLifeRoams(g, r, m, base, 4)) {
		t.Fatal("nondeterministic life layout")
	}
	multi := 0
	for i, a := range life {
		if a.Count > 1 {
			multi++
		}
		aSpokes := []Roam{{a.Home, a.Home}}
		for _, end := range a.Ends[:a.Count] {
			aSpokes = append(aSpokes, Roam{a.Home, end})
		}
		for _, b := range life[:i] {
			bSpokes := []Roam{{b.Home, b.Home}}
			for _, end := range b.Ends[:b.Count] {
				bSpokes = append(bSpokes, Roam{b.Home, end})
			}
			for _, x := range aSpokes {
				for _, y := range bSpokes {
					if segmentDistanceSquared(g, x, y) < 4 {
						t.Fatalf("spokes overlap: %+v %+v", x, y)
					}
				}
			}
		}
	}
	if multi == 0 {
		t.Fatal("no alternative route in spacious pen")
	}
}
