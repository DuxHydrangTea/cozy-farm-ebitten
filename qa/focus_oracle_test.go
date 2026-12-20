package qa_test

import (
	f "cozyfarm.local/golang/internal/farm"
	fo "cozyfarm.local/golang/internal/focus"
	"cozyfarm.local/golang/internal/town"
	w "cozyfarm.local/golang/internal/world"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestR25FocusCommandsAndTown(t *testing.T) {
	buf, e := os.ReadFile("testdata/focus_odin.tsv")
	if e != nil {
		t.Fatal(e)
	}
	lines := strings.Split(strings.TrimSpace(string(buf)), "\n")
	if len(lines) != 976 {
		t.Fatal(len(lines))
	}
	inputs, empty, multi, pinned := 0, 0, 0, 0
	for row, l := range lines {
		a := strings.Fields(l)
		num := func(i int) int {
			v, e := strconv.Atoi(a[i])
			if e != nil {
				t.Fatal(e)
			}
			return v
		}
		real := func(i int) float64 {
			v, e := strconv.ParseFloat(a[i], 64)
			if e != nil {
				t.Fatal(e)
			}
			return v
		}
		if a[0] == "input" {
			m := num(1)
			if len(a) != 3 {
				t.Fatal(l)
			}
			cmd := fo.Key(m&1 != 0, m&2 != 0, m&4 != 0, m&(8|32) != 0, m&(16|64) != 0, m&128 != 0)
			if int(cmd) != num(2) {
				t.Fatalf("R25 input edges %08b expected %d got %d", m, num(2), cmd)
			}
			inputs++
			continue
		}
		if a[0] != "town" {
			t.Fatal(l)
		}
		g := f.New()
		g.Area = f.Town
		g.Day, g.Clock = num(1), real(2)
		anchor, off, n := num(3), num(4), num(5)
		if len(a) != 6+n*4 {
			t.Fatal(l)
		}
		var center w.Vec
		var reach float64
		switch {
		case anchor == 0:
			center, reach = w.GateTown, 85
		case anchor <= 5:
			center, reach = w.Stalls[anchor-1], 87
		case anchor <= 7:
			center, reach = town.Positions(g.Day, g.Clock)[anchor-6], 76
		default:
			center, reach = w.FestivalPos, 42
		}
		dist := 0.
		switch off {
		case 1:
			dist = reach - .5
		case 2:
			dist = reach + .5
		case 3:
			dist = -reach + .5
		case 4:
			dist = reach
			if anchor == 6 || anchor == 7 {
				dist = 38
			}
		}
		g.Player = center.Add(w.Vec{Y: dist})
		before := g
		rows := fo.Candidates(&g)
		if rows.Count != n {
			t.Fatalf("row %d mismatched number of reachable targets at %+v: want %d, got %d / %s", row+1, g.Player, n, rows.Count, l)
		}
		for i, r := range rows.Items[:rows.Count] {
			j := 6 + i*4
			if r.Target.Kind != a[j] || r.Target.Index != num(j+1) || math.Hypot(r.Point.X-real(j+2), r.Point.Y-real(j+3)) > .06 {
				t.Fatalf("row %d rank %d expected %s vs Go %+v", row+1, i, l, r)
			}
		}
		var s fo.Selector
		if n == 0 {
			empty++
			if s.Cycle(&g, 1) {
				t.Fatal("no object should become selectable", l)
			}
		} else {
			if n > 1 {
				multi++
			}
			for i := 0; i < n; i++ {
				if !s.Cycle(&g, 1) {
					t.Fatal("reachable target missing", l)
				}
				r, ok := s.Chosen(&g)
				if !ok || r.Target != rows.Items[i].Target {
					t.Fatalf("cycled identity %d of %s", i, l)
				}
			}
			away := g
			away.Player = w.Vec{X: 18, Y: 18}
			if _, ok := s.Chosen(&away); ok {
				t.Fatalf("out-of-range target still chosen: %s", l)
			}
			if !s.Active {
				t.Fatal("range check silently destroyed the user's chosen target")
			}
			if r, ok := s.Chosen(&g); !ok || r.Target != rows.Items[n-1].Target {
				t.Fatalf("returned within reach but target changed: %s", l)
			}
			pinned++
		}
		if g != before {
			t.Fatalf("selection executed actual trade/talk/warped farm in %s", l)
		}
	}
	if empty == 0 || multi == 0 || pinned == 0 || inputs != 256 {
		t.Fatal(inputs, empty, multi, pinned)
	}
	t.Logf("256/256 source keyboard/virtual pad edge combinations; 720 source Town reach/order cases (%d empty, %d multiple, %d revalidated selected after leave/return)", empty, multi, pinned)
}
