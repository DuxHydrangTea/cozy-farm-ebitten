// Package qa_test provides parity tests against a checked-in route captured from the Odin runtime.
package qa_test

import (
	"cozyfarm.local/golang/internal/farm"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"strconv"
	"testing"
)

// All fixtures use in-memory progress. The original player save is never opened.
func TestDayOneOdinReference(t *testing.T) {
	f, err := os.Open("testdata/day_one_odin.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	reader := csv.NewReader(f)
	reader.Comma = '\t'
	rows, err := reader.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	g := farm.New()
	at := 0
	state := func(name string) {
		t.Helper()
		if at >= len(rows) {
			t.Fatalf("missing reference row for %s", name)
		}
		r := rows[at]
		at++
		if len(r) != 12 || r[0] != name {
			t.Fatalf("invalid reference row for %s: %q", name, r)
		}
		ready := 0
		for _, p := range g.Plots[:farm.PlotCapacity(g.Level)] {
			if p.Crop != 0 && p.Growth >= 1 {
				ready++
			}
		}
		fertilized := 0
		if g.Plots[0].Fertilized {
			fertilized = 1
		}
		got := []float64{float64(g.Day), float64(g.Coins), float64(g.Inv[farm.WheatSeed]), float64(g.Inv[farm.Wheat]), float64(ready), g.Clock, g.Player.X, g.Player.Y, float64(g.Plots[0].Crop), g.Plots[0].Growth, float64(fertilized)}
		fields := []string{"day", "coins", "seeds", "wheat", "ready", "clock", "X", "Y", "crop0", "growth0", "fertilized0"}
		for i, v := range got {
			want, err := strconv.ParseFloat(r[i+1], 64)
			if err != nil {
				t.Fatalf("bad oracle value: %v", err)
			}
			tolerance := 0.
			if i == 6 || i == 7 {
				tolerance = .001
			} else if i == 5 || i == 9 {
				tolerance = .000001
			}
			if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v-want) > tolerance {
				t.Errorf("%s %s: Go %g vs Odin %g (allowed %g)", name, fields[i], v, want, tolerance)
			}
		}
	}
	state("new")
	g.Sleep()
	state("sleep_before_dusk")
	g.Move(1, 0, .1, false, false)
	state("walk_east")
	g.Player = farm.Vec{X: farm.BedPos.X, Y: farm.BedPos.Y + 25}
	for range 60 {
		g.Move(0, -1, 1./60, false, false)
	}
	state("wall_bed")
	g.Player = farm.FarmStart
	g.FieldWork(6, farm.WheatSeed, false)
	state("locked_plot")
	for i := range 6 {
		g.FieldWork(i, farm.WheatSeed, false)
	}
	state("six_sown")
	g.Step(42)
	state("half_wheat")
	g.FieldWork(0, farm.Hands, false)
	state("refuse_unripe")
	g.Step(42)
	state("ripe")
	g.Inv[farm.Wheat] = farm.InventoryLimit
	g.FieldWork(0, farm.Hands, false)
	state("bag_full")
	g.Inv[farm.Wheat] = 0
	for i := range 6 {
		g.FieldWork(i, farm.Hands, false)
	}
	state("harvest_six")
	g.Step(farm.Dusk - g.Clock + 1)
	g.Player = farm.BedPos
	g.Sleep()
	state("next_day")
	g = farm.New()
	g.Clock = farm.Dusk - 1
	g.FieldWork(0, farm.WheatSeed, false)
	g.Step(4)
	state("cross_dusk")
	g.Step(130)
	state("clock_capped")
	g = farm.New()
	g.Inv[farm.Fertilizer] = 1
	g.FieldWork(0, farm.WheatSeed, false)
	g.FieldWork(0, farm.Fertilizer, false)
	g.Step(42)
	state("fert_42")
	g = farm.New()
	g.Day = farm.LastDay
	g.Clock = farm.DayLength
	g.Sleep()
	state("last_day")
	if at != len(rows) {
		t.Fatal(fmt.Sprintf("ran %d checkpoints; oracle contains %d", at, len(rows)))
	}
}
