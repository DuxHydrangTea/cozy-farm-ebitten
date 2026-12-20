package qa_test

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	a "cozyfarm.local/golang/internal/activities"
	f "cozyfarm.local/golang/internal/farm"
	w "cozyfarm.local/golang/internal/world"
)

func TestR25ActivityOracle(t *testing.T) {
	data, e := os.ReadFile("testdata/activities_odin.tsv")
	if e != nil {
		t.Fatal(e)
	}
	expected := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")), "\n")
	if len(expected) != 290 {
		t.Fatalf("R25 oracle expects 290 rows, got %d", len(expected))
	}
	line := 0
	asInt := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	verify := func(actual string) {
		t.Helper()
		if actual != expected[line] {
			t.Errorf("row %d\n Odin: %s\n Go:   %s", line+1, expected[line], actual)
		}
		line++
	}
	for i := 1; i < f.NumItems; i++ {
		for dir := 0; dir < 2; dir++ {
			for fixture := 0; fixture < 5; fixture++ {
				g := f.New()
				g.Player = w.ChestPos
				source, dest := 7, 998
				switch fixture {
				case 1:
					source, dest = 0, 10
				case 2:
					source, dest = 9, 999
				case 3:
					source, dest = 5, 8
				case 4:
					g.Player.X += 96
				}
				deposit := dir == 1
				if deposit {
					g.Inv[i], g.Stash[i] = source, dest
				} else {
					g.Inv[i], g.Stash[i] = dest, source
				}
				q := a.ChestQuote(&g, i, 5, deposit)
				done := a.ChestApply(&g, q)
				verify(fmt.Sprintf("chest\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d", i, dir, fixture, q.Limit, q.Amount, asInt(done), g.Inv[i], g.Stash[i]))
			}
		}
	}
	products := [...]int{0, f.Egg, f.DuckEgg, f.Milk, f.Wool, f.Honey}
	for raw := 1; raw <= 5; raw++ {
		for fixture := 0; fixture < 6; fixture++ {
			g := f.New()
			g.Level = 4
			g.Player = w.PenPos(raw)
			g.Player.Y += 51
			for _, i := range []int{0, 3, 7, 9} {
				g.Animals[i] = f.Animal{Kind: raw, Progress: 1}
			}
			item := products[raw]
			g.Inv[item], g.Inv[f.Fertilizer] = 996, 997
			switch fixture {
			case 1:
				g.Inv[item] = 999
			case 2:
				g.Inv[item], g.Inv[f.Fertilizer] = 0, 0
			case 5:
				g.Area = f.Town
			}
			q := a.CollectQuote(&g, raw)
			if fixture == 3 {
				g.Inv[item]--
			}
			if fixture == 4 {
				g.Animals[7].Progress = 0.75
			}
			done := a.CollectApply(&g, q)
			again := a.CollectApply(&g, q)
			mask := 0
			for i, an := range g.Animals {
				if an.Kind == raw && an.Progress >= 1 {
					mask |= 1 << i
				}
			}
			verify(fmt.Sprintf("pen\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d", raw, fixture, q.Ready, q.Fit, q.Left, asInt(done), asInt(again), g.Inv[item], g.Inv[f.Fertilizer], mask))
		}
	}
	if line != len(expected) || bytes.IndexByte(data, 0) >= 0 {
		t.Fatal("incomplete or non-text fixture")
	}
}
