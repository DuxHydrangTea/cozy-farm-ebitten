package qa_test

import (
	f "cozyfarm.local/golang/internal/farm"
	pl "cozyfarm.local/golang/internal/planner"
	w "cozyfarm.local/golang/internal/world"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestR22PrepPickupOracle(t *testing.T) {
	data, e := os.ReadFile("testdata/pickup_odin.tsv")
	if e != nil {
		t.Fatal(e)
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")), "\n")
	if len(lines) != 480 {
		t.Fatalf("invalid fixture count %d", len(lines))
	}
	line, nerrs := 0, 0
	for _, day := range []int{1, 5, 7, 8, 14, 15, 22, f.LastDay} {
		for stock := 0; stock < 3; stock++ {
			for k := 0; k < 20; k++ {
				g := f.New()
				g.Day = day
				g.Player = w.ChestPos
				p := pl.Prep{Day: day}
				p.Plan.Focus = f.CropWheat
				p.Plan.Plots[f.CropWheat], p.Plan.Plots[f.CropBerry] = 3, 2
				p.Plan.Amended[f.CropWheat], p.Plan.Amended[f.CropBerry] = 1, 1
				c := pl.PickupContext{FromChest: true}
				g.Inv[f.WheatSeed], g.Inv[f.BerrySeed], g.Inv[f.Fertilizer] = 0, 0, 0
				g.Stash[f.WheatSeed], g.Stash[f.BerrySeed], g.Stash[f.Fertilizer] = 3, 2, 2
				switch stock {
				case 1:
					g.Inv[f.WheatSeed] = 1
					g.Stash[f.BerrySeed] = 1
				case 2:
					g.Inv[f.BerrySeed] = 2
					g.Stash[f.WheatSeed] = 1
					g.Stash[f.Fertilizer] = 0
				}
				other := day + 1
				if day == f.LastDay {
					other = day - 1
				}
				switch k {
				case 1:
					p.Day = other
				case 2:
					g.Day = other
				case 3:
					g.Player.X += 95.25
				case 4:
					c.FromChest = false
				case 5:
					c.ChestBusy = true
				case 6:
					p.Day = 0
				case 7:
					g.Inv[f.WheatSeed], g.Inv[f.BerrySeed], g.Inv[f.Fertilizer] = 3, 2, 2
				case 8:
					p.Plan.Plots[f.CropWheat] = 8
				case 9:
					g.Stash[f.WheatSeed] = 0
				}
				q := pl.PickupQuote(&g, p, c)
				rv := pl.PickupReview{}
				open := rv.Begin(&g, p, c)
				held := rv.Confirm(&g, p, c)
				switch k {
				case 10:
					g.Stash[f.BerrySeed]++
				case 11:
					g.Inv[f.Egg]++
				case 12:
					g.Player.X += .25
				case 13:
					g.Day = other
				case 14:
					p.DonePlain[f.CropWheat]++
				case 15:
					c.ProfileRevision++
				case 16:
					g.Coins++
				case 17:
					rv.Clear()
				case 18:
					g.Stash[f.Fertilizer]++
				case 19:
					p.Plan.Focus = f.CropBerry
				}
				rv.ObserveNeutral()
				before := g
				done := rv.Confirm(&g, p, c)
				again := rv.Confirm(&g, p, c)
				// A staging action must not plant, purchase, tick, or amend another part of the state.
				remaining := g
				remaining.Inv, remaining.Stash = before.Inv, before.Stash
				if remaining != before {
					t.Fatalf("non-storage mutation, day=%d case=%d", day, k)
				}
				var row strings.Builder
				fmt.Fprintf(&row, "%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d", day, stock, k, q.Status, q.Phase, q.Total, q.Kinds, open, held, done, again)
				for item := range g.Inv {
					fmt.Fprintf(&row, "\t%d:%d:%d", q.Amounts[item], g.Inv[item], g.Stash[item])
				}
				if row.String() != lines[line] {
					nerrs++
					if nerrs <= 3 {
						t.Errorf("row %d (day=%d stock=%d fixture=%d)\nOdin %s\nGo   %s", line+1, day, stock, k, lines[line], row.String())
					}
				}
				line++
			}
		}
	}
	if nerrs > 0 {
		t.Fatalf("%d/%d divergences", nerrs, line)
	}
}
