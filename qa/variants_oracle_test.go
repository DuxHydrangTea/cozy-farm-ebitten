package qa_test

import (
	f "cozyfarm.local/golang/internal/farm"
	tr "cozyfarm.local/golang/internal/trade"
	w "cozyfarm.local/golang/internal/world"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestR25MarketVariantsAgainstOdin(t *testing.T) {
	buf, e := os.ReadFile("testdata/variants_odin.tsv")
	if e != nil {
		t.Fatal(e)
	}
	rs := strings.Split(strings.TrimSpace(string(buf)), "\n")
	if len(rs) != 1181 {
		t.Fatal(len(rs))
	}
	stamp := func(x bool) int {
		if x {
			return 1
		}
		return 0
	}
	open := func(day int) f.State {
		g := f.New()
		g.Day, g.Area, g.Player, g.Coins = day, f.Town, w.Stalls[tr.Market], 20
		g.Inv, g.Stash = [f.NumItems]int{}, [f.NumItems]int{}
		return g
	}
	sale := func(g *f.State, v *tr.Variants, item, batch int) (found bool, qt int, blocked bool, rec tr.Receipt, ok bool) {
		for _, o := range v.Options(g, tr.Market, batch == 5) {
			if o.Item == item && o.Key == "sell" {
				found, qt, blocked = true, o.Count, o.Reason != ""
				rec, ok = v.Apply(g, o)
				return
			}
		}
		return
	}
	win := [3]int{}
	denied := [3]int{}
	overlap := 0
	for n, s := range rs {
		c := strings.Fields(s)
		a := make([]int, len(c)-1)
		for i, v := range c[1:] {
			a[i], e = strconv.Atoi(v)
			if e != nil {
				t.Fatal(e)
			}
		}
		got := []int{}
		var before, after f.State
		switch c[0] {
		case "spare":
			d, l, it, m := a[0], a[1], a[2], a[3]
			g := open(d)
			g.Level = l
			g.Inv[it], g.Stash[it] = 12, 800
			switch m {
			case 1:
				g.Inv[it] = 0
			case 2:
				g.Inv[it] = 2
			case 3:
				g.OrderClaimDay = d
			case 4:
				g.Coins = tr.CoinLimit - f.MarketQuote(it, d)
			case 5:
				g.Coins = tr.CoinLimit
			}
			before = g
			v := tr.Variants{Surplus: true}
			h := tr.MarketKeep(&g, it)
			if before != g {
				t.Fatalf("row %d spare forecast edits", n)
			}
			found, count, blocked, receipt, ok := sale(&g, &v, it, 5)
			if ok {
				win[0]++
			} else {
				denied[0]++
			}
			got = []int{d, l, it, m, h.Deed, h.Recipe, h.Starter, h.Courier, h.Spare, stamp(found), count, stamp(blocked), stamp(ok), receipt.Count, receipt.DeltaCoins, g.Inv[it], g.Coins}
			after = g
			after.Inv[it], after.Coins = before.Inv[it], before.Coins
		case "deed":
			d, l, m := a[0], a[1], a[2]
			g := f.New()
			g.Day, g.Area, g.Level, g.Coins = d, f.Town, l, 12000
			g.Player = w.Stalls[tr.Land]
			g.Player.X += 130
			for i := 1; i < f.NumItems; i++ {
				g.Inv[i] = 99
			}
			q0 := tr.CourierDeedQuote(&g)
			switch m {
			case 1:
				if q0.Item != 0 {
					g.Inv[q0.Item] = q0.Needs[q0.Item] - 1
				}
			case 2:
				if q0.Price > 0 {
					g.Coins = q0.Price - 1
				}
			case 3:
				g.OrderClaimDay = d
			case 4:
				g.Player.X += .25
			case 5:
				if q0.Price > 0 {
					g.Coins = q0.Price
					for i, v := range q0.Needs {
						if v > 0 {
							g.Inv[i] = v
						}
					}
				}
			case 6:
				g.Inv[f.Fertilizer] = 0
				g.Stash[f.Fertilizer] = 999
			}
			before = g
			q := tr.CourierDeedQuote(&g)
			if before != g {
				t.Fatalf("row %d deed preview edits", n)
			}
			if q.Item != 0 && q.Needs[q.Item] > q.OrderUnits {
				overlap++
			}
			_, ok := tr.CourierDeedApply(&g, q)
			re := tr.CourierDeedQuote(&g)
			_, again := tr.CourierDeedApply(&g, re)
			if ok {
				win[1]++
			} else {
				denied[1]++
			}
			got = []int{d, l, m, q.Item, q.OrderUnits, q.Price, q.Discount, stamp(q.Reason != ""), stamp(ok), stamp(again), g.Level, g.OrderClaimDay, g.Coins}
			for i, need := range q.Needs {
				got = append(got, need, g.Inv[i])
			}
			after = g
			after.Level, after.OrderClaimDay, after.Coins, after.Inv = before.Level, before.OrderClaimDay, before.Coins, before.Inv
		case "back":
			d, it, batch, m := a[0], a[1], a[2], a[3]
			g := open(d)
			g.Inv[it] = 5
			v := tr.Variants{}
			_, _, _, r, ok := sale(&g, &v, it, batch)
			if !ok {
				t.Fatalf("row %d no genuine sale", n)
			}
			switch m {
			case 1:
				g.Coins = r.DeltaCoins - 1
			case 2:
				g.Inv[it] = f.InventoryLimit - r.Count + 1
			case 3:
				g.Day++
			case 4:
				g.Inv[it] = f.InventoryLimit - r.Count
			case 5:
				g.Coins = r.DeltaCoins
			}
			before = g
			q := v.Buyback.Quote(&g)
			if before != g {
				t.Fatalf("row %d buyback quote edits", n)
			}
			_, r1 := v.Buyback.Press(&g, q)
			if before != g {
				t.Fatalf("first press changed inventory or purse row %d", n)
			}
			armed := v.Buyback.Armed()
			rr, r2 := v.Buyback.Press(&g, v.Buyback.Quote(&g))
			_, r3 := v.Buyback.Press(&g, v.Buyback.Quote(&g))
			if r2 {
				win[2]++
			} else {
				denied[2]++
			}
			got = []int{d, it, batch, m, r.Count, r.DeltaCoins, stamp(q.Item != 0), stamp(r1), stamp(armed), stamp(r2), rr.Count, rr.DeltaCoins, stamp(r3), g.Inv[it], g.Coins}
			after = g
			after.Inv[it], after.Coins = before.Inv[it], before.Coins
		default:
			t.Fatal(c[0])
		}
		if after != before {
			t.Fatalf("row %d edited unrelated farm state: %s", n+1, s)
		}
		if len(a) != len(got) {
			t.Fatalf("row %d count %d actual %d", n, len(a), len(got))
		}
		for i, x := range got {
			if x != a[i] {
				t.Fatalf("row %d col %d actual %d vs Odin %d in %s", n+1, i, x, a[i], s)
			}
		}
	}
	for i := range win {
		if win[i] == 0 || denied[i] == 0 {
			t.Fatal("missing successful or blocked branch", win, denied)
		}
	}
	if overlap == 0 {
		t.Fatal("no overlapping deed/courier materials were tested")
	}
	t.Logf("1181 actual R25 transactions: 864 stock reserve/safe surplus, 245 Courier deeds, 72 buybacks; successes=%v blocked=%v, %d coincident deed materials", win, denied, overlap)
}
