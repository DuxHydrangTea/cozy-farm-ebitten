package qa_test

import (
	f "cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/studio"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestR21PhotoSubjectsAgainstOdin(t *testing.T) {
	data, e := os.ReadFile("testdata/studio_odin.tsv")
	if e != nil {
		t.Fatal(e)
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")), "\n")
	if len(lines) != 1820 {
		t.Fatal("invalid fixture count", len(lines))
	}
	table, e := os.ReadFile("testdata/studio_farm_local_odin.tsv")
	if e != nil {
		t.Fatal(e)
	}
	var points [36][4]float64
	rows := strings.Split(strings.TrimSpace(string(table)), "\n")
	if len(rows) != len(points) {
		t.Fatal("wrong Odin point count", len(rows))
	}
	initial := f.New()
	for n, line := range rows {
		var id int
		a := &points[n]
		if count, err := fmt.Sscan(line, &id, &a[0], &a[1], &a[2], &a[3]); err != nil || count != 5 || id != n {
			t.Fatal("bad dual-grid Odin row", n, err)
		}
		p := initial.PlotPos(n)
		if p.X != a[2] || p.Y != a[3] {
			t.Fatal("Go layout doesn't match the user's current Odin plot", n, p, *a)
		}
	}
	mapped := 0
	validPins := [2]int{}
	fest := 0
	fails := 0
	for n, line := range lines {
		c := strings.Split(line, "\t")
		num := func(k int) int {
			v, e := strconv.Atoi(c[k])
			if e != nil {
				t.Fatal(e)
			}
			return v
		}
		dec := func(k int) float64 {
			v, e := strconv.ParseFloat(c[k], 64)
			if e != nil {
				t.Fatal(e)
			}
			return v
		}
		g := f.New()
		track, index, lbl := -1, 0, 0
		switch c[0] {
		case "farm":
			if len(c) != 7 {
				t.Fatal("bad farm row")
			}
			g.Level = num(1)
			k := num(2)
			index, lbl = num(3), 4
			if k >= 1 {
				for i := range g.Plots {
					if i%5 == 0 {
						g.Plots[i] = f.Plot{Crop: f.CropWheat, Growth: .4}
					}
				}
			}
			if k >= 2 {
				for i := range g.Plots {
					if i%7 == 1 {
						g.Plots[i] = f.Plot{Crop: f.CropBerry, Growth: 1}
					}
				}
			}
			if k >= 3 {
				g.Animals[0] = f.Animal{Kind: f.Chicken}
				g.Animals[1] = f.Animal{Kind: f.Chicken}
				g.Animals[2] = f.Animal{Kind: f.Duck}
			}
			if k >= 4 {
				g.Animals[2].Progress = 1
				g.Animals[3] = f.Animal{Kind: f.Bee, Progress: 1}
			}
			if k >= 5 {
				g.Animals[4] = f.Animal{Kind: f.Bee, Progress: 1}
				g.Animals[5] = f.Animal{Kind: f.Sheep, Progress: 1}
			}
			if k == 6 {
				g.Animals[6] = f.Animal{Kind: f.Cow, Progress: 1}
				g.Animals[7] = f.Animal{Kind: f.Cow, Progress: 1}
			}
		case "town":
			if len(c) != 9 {
				t.Fatal("bad town row")
			}
			g.Area = f.Town
			g.Day, g.Clock = num(1), dec(2)
			track, index, lbl = num(4), num(5), 6
			if index == 2 && track >= 0 {
				validPins[track]++
			}
			if c[lbl] == "Festival guests" {
				fest++
			}
		default:
			t.Fatal("bad row kind")
		}
		before := g
		got := studio.Subjects(&g, track)[index]
		if g != before {
			t.Fatal("choosing a subject mutated the world")
		}
		ex, ey := dec(lbl+1), dec(lbl+2)
		if c[0] == "farm" && index == 1 {
			// The local source changed the plot layout after R25. Recover the original
			// set of plots, validate its R25 centre, then project it using local Odin's
			// measured plot coordinates, not the Go port's coordinates.
			var lo, hi [4]float64
			for j := range lo {
				lo[j], hi[j] = math.Inf(1), math.Inf(-1)
			}
			used := 0
			for id := 0; id < f.PlotCapacity(g.Level); id++ {
				p := g.Plots[id]
				if c[lbl] == "Ripe crops" && !(p.Crop != f.CropNone && p.Growth >= 1) || c[lbl] == "Planted field" && p.Crop == f.CropNone {
					continue
				}
				for j, x := range points[id] {
					lo[j] = math.Min(lo[j], x)
					hi[j] = math.Max(hi[j], x)
				}
				used++
			}
			if used == 0 || (c[lbl] != "Ripe crops" && c[lbl] != "Planted field" && c[lbl] != "Crop field") || math.Hypot((lo[0]+hi[0])/2-ex, (lo[1]+hi[1])/2-ey) > .06 {
				t.Fatalf("row %d FAILED R25 selection for %q: %d plots old center %.2f/%.2f want %.2f/%.2f", n+1, c[lbl], used, (lo[0]+hi[0])/2, (lo[1]+hi[1])/2, ex, ey)
			}
			ex, ey = (lo[2]+hi[2])/2, (lo[3]+hi[3])/2
			mapped++
		}
		if got.EN != c[lbl] || got.VI == "" || math.Hypot(got.Point.X-ex, got.Point.Y-ey) > .06 {
			fails++
			if fails <= 5 {
				t.Errorf("row %d Odin %s / Go %+v", n+1, line, got)
			}
		}
	}
	t.Logf("1820 subjects, %d independently reprojected field anchors, tracked=%v festival=%d", mapped, validPins, fest)
	if mapped != 35 || fails > 0 || validPins[0] != 140 || validPins[1] != 140 || fest != 36 {
		t.Fatalf("%d subject mismatches of 1820, tracked boards=%v festival points=%d", fails, validPins, fest)
	}
}
