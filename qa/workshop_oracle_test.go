package qa_test

import (
	a "cozyfarm.local/golang/internal/activities"
	f "cozyfarm.local/golang/internal/farm"
	o "cozyfarm.local/golang/internal/orders"
	tr "cozyfarm.local/golang/internal/trade"
	w "cozyfarm.local/golang/internal/world"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestR25MarketWorkshopOracle(t *testing.T) {
	data, e := os.ReadFile("testdata/workshop_odin.tsv")
	if e != nil {
		t.Fatal(e)
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")), "\n")
	if len(lines) != 2004 {
		t.Fatalf("invalid R25 fixture count %d", len(lines))
	}
	line := 0
	fails := 0
	verify := func(s string) {
		t.Helper()
		if s != lines[line] {
			fails++
			if fails <= 5 {
				t.Errorf("row %d\nOdin: %s\nGo:   %s", line+1, lines[line], s)
			}
		}
		line++
	}
	ii := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	for day := 1; day <= 28; day++ {
		for level := 0; level < 5; level++ {
			for mix := 0; mix < 2; mix++ {
				for fixture := 0; fixture < 6; fixture++ {
					g := f.New()
					g.Day, g.Level, g.Area = day, level, f.Town
					g.Player = w.Stalls[3]
					g.Player.X += 130
					for i := 1; i < f.NumItems; i++ {
						g.Inv[i] = 7
					}
					switch fixture {
					case 1:
						g.Inv = [f.NumItems]int{}
					case 2:
						g.Player.X += .25
					case 3:
						g.Inv[f.Fertilizer] = 998
					case 4:
						g.Coins = o.CoinMax - 35
					case 5:
						g.OrderClaimDay = day
					}
					q := o.Quote(&g, mix == 1)
					ok := o.Deliver(&g, q)
					again := o.Deliver(&g, q)
					verify(fmt.Sprintf("order\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d", day, level, mix, fixture, q.Item, q.Amount, q.Base, q.Reward, q.Coins, q.Fertilizer, ii(q.BagFull), ii(ok), ii(again), g.Coins, g.Inv[q.Item], g.Inv[f.Fertilizer], g.OrderClaimDay))
				}
			}
		}
	}
	firstInputs := []int{f.Wheat, f.Milk, f.Wool, f.Berry, f.Sunflower, f.MoonPlum}
	for i := range firstInputs {
		for j := range firstInputs {
			for fixture := 0; fixture < 9; fixture++ {
				g := f.New()
				g.Level = 4
				g.Player = w.ProcessPos
				for k := 1; k < f.NumItems; k++ {
					g.Inv[k] = 20
				}
				x, y := 2, 3
				spec, valid := tr.StandardRecipe(i)
				if !valid {
					t.Fatalf("missing recipe %d", i)
				}
				switch fixture {
				case 1:
					g.Level = 0
				case 2:
					g.Inv = [f.NumItems]int{}
				case 3:
					g.Inv[spec.Output] = 999
				case 4:
					g.Player.X += 86
				case 5:
					x = 6
				}
				q := a.PairedQuote(&g, i, j, x, y)
				v := a.PairReview{}
				open := v.Begin(&g, i, j, x, y)
				held := v.Confirm(&g, i, j, x, y)
				v.Release()
				switch fixture {
				case 6:
					g.Inv[firstInputs[i]]--
				case 7:
					g.Day++
				case 8:
					g.Inv[f.Fertilizer]--
				}
				ok := v.Confirm(&g, i, j, x, y)
				again := v.Confirm(&g, i, j, x, y)
				var row strings.Builder
				fmt.Fprintf(&row, "pair\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d", i, j, fixture, q.Status, open, held, ok, again)
				for k := range g.Inv {
					fmt.Fprintf(&row, "\t%d:%d:%d:%d:%d", q.Needs[k], q.Produces[k], q.Shortages[k], q.Overflow[k], g.Inv[k])
				}
				verify(row.String())
			}
		}
	}
	if fails > 0 {
		t.Fatalf("%d of %d R25 Courier/workshop outcomes diverged", fails, line)
	}
}
