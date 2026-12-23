package river

import (
	rc "cozyfarm.local/golang/content/river"
	"testing"
)

// Sweep ALL rows and columns of the author-declared bands, in both
// directions. BFS reachability alone could pass by detouring over grass.
func TestShippedTownPreservesFullWalkablePublicLanes(t *testing.T) {
	s := New()
	enterVillage(t, s)
	v := &rc.Active().Town
	// Street topology is a distinct requirement from farm/town reachability:
	// NPC and player movement allow grass, but public streets must connect
	// the entry and both counters without relying on a garden shortcut.
	start := Locate(s.Player)
	queue := []Cell{start}
	reached := map[Cell]bool{start: true}
	for i := 0; i < len(queue); i++ {
		p := queue[i]
		for _, d := range [...]Cell{{-1, 0}, {0, 1}, {1, 0}, {0, -1}} {
			q := p.Add(d.Row, d.Col)
			if reached[q] || v.GroundAt(q.Row, q.Col) == "grass" || !townSweep(p.Center(), q.Center()) {
				continue
			}
			reached[q] = true
			queue = append(queue, q)
		}
	}
	if !reached[TownExit()] {
		t.Fatal("no paved route back to the gate")
	}
	for _, f := range v.Fixtures {
		if f.Approach != nil && !reached[townCell(*f.Approach)] {
			t.Fatalf("public approach %s is accessible only over grass", f.ID)
		}
	}
	has := map[int]bool{}
	walk := func(a, b Cell) {
		t.Helper()
		s.Player = a.Center()
		end := b.Center()
		if !s.Fits(s.Player) {
			t.Fatalf("blocked lane beginning at %v", a)
		}
		s.Move(end.X-s.Player.X, end.Y-s.Player.Y)
		if s.Player != end {
			t.Fatalf("lane from %v to %v requires detour", a, b)
		}
		s.Move(a.Center().X-end.X, a.Center().Y-end.Y)
		if s.Player != a.Center() {
			t.Fatalf("reverse lane blocked from %v", b)
		}
	}
	for _, l := range v.ClearLanes {
		r, c, h, w := l.Rect[0], l.Rect[1], l.Rect[2], l.Rect[3]
		has[l.MinWidth] = true
		if !reached[At(r+h/2, c+w/2)] {
			t.Fatalf("signed street %s is isolated from the paved network", l.ID)
		}
		for y := r; y < r+h; y++ {
			walk(At(y, c), At(y, c+w-1))
		}
		for x := c; x < c+w; x++ {
			walk(At(r, x), At(r+h-1, x))
		}
	}
	// Reproductions from the 5af884c walking map: require a signed
	// pedestrian band through each pinch, not an equally wide street
	// somewhere unrelated or a re-painted patch of grass.
	for _, old := range []struct {
		p      Cell
		reason string
	}{
		{At(25, 15), "west pine trunk"}, {At(15, 15), "garden pot at junction"},
		{At(18, 45), "mews alley flowerpot"}, {At(20, 49), "east bench across alley"},
		{At(33, 18), "southern avenue hidden by oak crown"},
	} {
		in := false
		for _, l := range v.ClearLanes {
			a := l.Rect
			if old.p.Row >= a[0] && old.p.Row < a[0]+a[2] && old.p.Col >= a[1] && old.p.Col < a[1]+a[3] {
				in = true
				break
			}
		}
		if !in || !reached[old.p] {
			t.Fatalf("no connected certified public lane at former %s (%v)", old.reason, old.p)
		}
	}
	if !has[3] || !has[4] {
		t.Fatal("missing three-cell alleys or four-cell main streets in shipped town")
	}
}
