package qa_test

import (
	f "cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	w "cozyfarm.local/golang/internal/world"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestFarmChoresAndWalkingOdin(t *testing.T) {
	data, e := os.ReadFile("testdata/chores_odin.tsv")
	if e != nil {
		t.Fatal(e)
	}
	ls := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")), "\n")
	if len(ls) != 156 {
		t.Fatal("invalid fixture size", len(ls))
	}
	n, errs := 0, 0
	verify := func(s string) {
		t.Helper()
		if s != ls[n] {
			errs++
			if errs < 4 {
				t.Errorf("Odin %s / Go %s", ls[n], s)
			}
		}
		n++
	}
	for level := 0; level < 5; level++ {
		for k := 0; k < 5; k++ {
			g := f.New()
			g.Level = level
			for i := range g.Plots {
				if i%6 != 0 {
					v := 1.
					if i%3 == 0 {
						v = .375
					}
					g.Plots[i] = f.Plot{Crop: 1 + i%7, Growth: v}
				}
			}
			for i := range g.Animals {
				b := 1 + i%5
				if level >= b-1 {
					p := 1.
					if i%4 == 0 {
						p = .5
					}
					g.Animals[i] = f.Animal{Kind: b, Progress: p}
				}
			}
			if k >= 1 {
				g.Inv[f.Wheat], g.Inv[f.Berry], g.Inv[f.Egg] = 999, 998, 999
			}
			if k >= 2 {
				g.Inv[f.Fertilizer] = 998
			}
			if k == 3 {
				g.Inv[f.Fertilizer], g.Inv[f.Honey] = 999, 999
			}
			if k == 4 {
				g.Area = f.Town
			}
			before := g
			v := nav.Inspect(&g)
			var s strings.Builder
			fmt.Fprintf(&s, "survey\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d", level, k, v.Ready, v.Growing, v.Blocked, v.Collectible, v.AnimalReady, v.AnimalCollectible)
			for _, p := range v.Plots {
				fmt.Fprintf(&s, "\t%d", p)
			}
			for i := 1; i <= 5; i++ {
				p := v.Pens[i]
				fmt.Fprintf(&s, "\t%d:%d:%d", p.Ready, p.Room, p.Collectible)
			}
			verify(s.String())
			for raw := 0; raw < 5; raw++ {
				fl := nav.Filter(raw)
				var row strings.Builder
				fmt.Fprintf(&row, "board\t%d\t%d\t%d", level, k, raw)
				for i, st := range v.Plots {
					b := nav.Board{Filter: fl, Plot: i, Pen: 1 + i%5}
					m := b.Selected(&g)
					id := -1
					if m.Target.Kind == "plot" {
						id = m.Target.Index
					}
					if m.Target.Kind == "pen" {
						id = 100 + m.Target.Index
					}
					x, y := -1, -1
					if fl != nav.Pens && fl.Match(st) {
						bx, by := b, b
						bx.Move(&v, 1, 0)
						by.Move(&v, 0, -1)
						x, y = bx.Plot, by.Plot
					}
					fmt.Fprintf(&row, "\t%d:%d:%d", id, x, y)
				}
				verify(row.String())
			}
			if g != before {
				t.Fatal("chore read/selection mutated world")
			}
		}
	}
	for _, ln := range ls[n:] {
		c := strings.Split(ln, "\t")
		if len(c) != 11 || c[0] != "route" {
			t.Fatal("malformed route", ln)
		}
		i := func(k int) int {
			v, e := strconv.Atoi(c[k])
			if e != nil {
				t.Fatal(e)
			}
			return v
		}
		d := func(k int) float64 {
			v, e := strconv.ParseFloat(c[k], 64)
			if e != nil {
				t.Fatal(e)
			}
			return v
		}
		a := w.Area(i(2))
		start := w.Vec{X: d(3), Y: d(4)}
		goal := w.Vec{X: d(5), Y: d(6)}
		desired := w.Vec{X: d(9), Y: d(10)}
		r := nav.Find(a, start, goal)
		if r.Found != (i(7) != 0) || nav.Clear(a, start, goal) != (i(8) != 0) {
			t.Errorf("route %d diverges on direct line or reachability", i(1))
			continue
		}
		if !r.Found {
			continue
		}
		g := f.New()
		g.Area = int(a)
		g.Player = start
		for _, wp := range r.Points {
			for step := 0; ; step++ {
				dx, dy := wp.X-g.Player.X, wp.Y-g.Player.Y
				dist := math.Hypot(dx, dy)
				if dist < .025 {
					break
				}
				if step > 1800 {
					t.Fatalf("route %d actual player movement sticks at %v on way to %v", i(1), g.Player, wp)
				}
				g.Move(dx/dist, dy/dist, min(1./60, dist/330), false, false)
			}
		}
		if math.Hypot(g.Player.X-desired.X, g.Player.Y-desired.Y) > .06 {
			t.Errorf("route %d endpoint %v / Odin %v", i(1), g.Player, desired)
		}
	}
	if errs > 0 {
		t.Fatalf("%d survey/board differences", errs)
	}
}
