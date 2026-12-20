package qa_test

import (
	"bufio"
	f "cozyfarm.local/golang/internal/farm"
	o "cozyfarm.local/golang/internal/orders"
	w "cozyfarm.local/golang/internal/world"
	"fmt"
	"os"
	"testing"
)

func TestR25ActualParcelsAndSharedCourierClaim(t *testing.T) {
	fp, err := os.Open("testdata/parcels_odin.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer fp.Close()
	scan := bufio.NewScanner(fp)
	rows := 0
	many := 0
	check := func(want string) {
		t.Helper()
		rows++
		if !scan.Scan() {
			t.Fatalf("truncated at row %d", rows)
		}
		if got := scan.Text(); got != want {
			many++
			if many <= 6 {
				t.Errorf("row %d\nOdin %s\n  Go %s", rows, got, want)
			}
		}
	}
	i := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	setup := func(day, level int) f.State {
		g := f.New()
		g.Day = day
		g.Level = level
		g.Area = f.Town
		g.Player = w.Stalls[3]
		g.Player.X += 130
		for i := 1; i < f.NumItems; i++ {
			g.Inv[i] = 9
			g.Stash[i] = 91
		}
		return g
	}
	pair := func(k, day int) [2]int {
		if k == 1 {
			return [2]int{f.Bread, f.Milk}
		}
		if day%2 != 0 {
			return [2]int{f.SunflowerCrunch, f.Honey}
		}
		return [2]int{f.MoonPreserve, f.Wool}
	}
	successes, denied, afterOther, badMix := 0, 0, 0, 0
	for _, day := range []int{1, 2, 3, 4, 7, 8, 14, 21, 28, 29, 999999, 1000000, 1000001} {
		for level := 0; level <= 4; level++ {
			for k := 1; k <= 2; k++ {
				for fix := 0; fix < 11; fix++ {
					g := setup(day, level)
					a := pair(k, day)
					reward := o.QuoteParcel(&g, o.CourierKind(k)).Reward
					switch fix {
					case 1:
						g.Inv[a[0]] = 0
					case 2:
						g.Inv[a[1]] = 0
					case 3:
						g.Inv[a[0]], g.Inv[a[1]], g.Coins = 0, 0, -1
					case 4:
						g.Coins = o.CoinMax - reward
					case 5:
						g.Coins = o.CoinMax - reward + 1
					case 6:
						g.OrderClaimDay = day + 1
						g.Inv[a[0]], g.Coins = 0, -1
					case 7:
						g.Area = f.Farm
					case 8:
						g.Player.X += .25
					case 9:
						g.OrderClaimDay = day - 1
						g.Inv[a[0]], g.Inv[a[1]] = 1, 1
					case 10:
						g.Coins = -1
					}
					before := g
					q := o.QuoteParcel(&g, o.CourierKind(k))
					if g != before {
						t.Fatal("preview edited world")
					}
					receipt, ok := o.DeliverParcel(&g, q)
					_, again := o.DeliverParcel(&g, q)
					if ok {
						successes++
						before.Inv[a[0]]--
						before.Inv[a[1]]--
						before.Coins += q.Reward
						before.OrderClaimDay = day
						if receipt.Goods != a || receipt.Qty != 2 || receipt.Coins != q.Reward || receipt.Day != day || receipt.Kind != o.CourierKind(k) {
							t.Fatal("incorrect actual receipt", k, day, receipt)
						}
					} else {
						denied++
						if receipt != (o.ParcelReceipt{}) {
							t.Fatal("false receipt", receipt)
						}
					}
					if again || g != before {
						t.Fatal("duplicate/unrelated farm, chest or wallet mutation", k, day, fix)
					}
					check(fmt.Sprintf("parcel\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d", day, level, k, fix, q.Status, q.Goods[0], q.Goods[1], q.Separate, q.Reward, i(ok), i(again), g.Coins, g.OrderClaimDay, g.Inv[a[0]], g.Inv[a[1]]))
				}
			}
		}
	}
	act := func(g *f.State, k int) bool {
		if k < 2 {
			return o.Deliver(g, o.Quote(g, k == 1))
		}
		_, ok := o.DeliverParcel(g, o.QuoteParcel(g, o.CourierKind(k-1)))
		return ok
	}
	for _, day := range []int{2, 3, 7, 8, 29, 999999, 1000000, 1000001} {
		for k := 0; k < 4; k++ {
			for other := 0; other < 4; other++ {
				g := setup(day, 4)
				before := g
				one := act(&g, k)
				after := g
				two := act(&g, other)
				if one && (two || g != after) {
					t.Fatalf("day %d double claim %d then %d", day, k, other)
				}
				if one && k != other {
					afterOther++
					if k == 1 || other == 1 {
						badMix++
					}
				}
				if day > f.LastDay {
					// Intentional safety delta: raw R25 ordinary crop dispatch omits playable_day,
					// but both original premium parcels (and every Go transaction) refuse day 1,000,001.
					if one || two || g != before {
						t.Fatal("unplayable Go date paid out", k, other)
					}
					legacy := before
					firstCrop, secondCrop := k < 2, k >= 2 && other < 2
					if firstCrop || secondCrop {
						win := k
						if !firstCrop {
							win = other
						}
						legacy.Coins += 68
						legacy.Inv[f.Melon] -= 2
						legacy.OrderClaimDay = day
						if win == 1 {
							legacy.Coins -= 10
							legacy.Inv[f.Fertilizer] += 2
						}
					}
					row := fmt.Sprintf("shared\t%d\t%d\t%d\t%d\t%d\t%d\t%d", day, k, other, i(firstCrop), i(secondCrop), legacy.Coins, legacy.OrderClaimDay)
					for _, n := range legacy.Inv {
						row += fmt.Sprintf("\t%d", n)
					}
					check(row)
					continue
				}
				before.Coins = g.Coins
				before.Inv = g.Inv
				before.OrderClaimDay = g.OrderClaimDay
				if g != before {
					t.Fatal("unrelated state changed", k, other)
				}
				s := fmt.Sprintf("shared\t%d\t%d\t%d\t%d\t%d\t%d\t%d", day, k, other, i(one), i(two), g.Coins, g.OrderClaimDay)
				for _, n := range g.Inv {
					s += fmt.Sprintf("\t%d", n)
				}
				check(s)
			}
		}
	}
	if rows != 1558 || scan.Scan() || scan.Err() != nil || successes == 0 || denied == 0 || afterOther == 0 || badMix == 0 {
		t.Fatal("missing branch", rows, successes, denied, afterOther, badMix, scan.Err())
	}
	t.Logf("1558 original outcomes: 1430 Breakfast/Specialty cases (%d completed, %d blocked); 112 same-playable-date ordered Courier handoffs and 16 intentionally invalid post-terminal references, including %d verified cross-kind rejections after a successful first delivery, %d involving mixed crop payout", successes, denied, afterOther, badMix)
}
