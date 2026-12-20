package qa_test

import (
	f "cozyfarm.local/golang/internal/farm"
	o "cozyfarm.local/golang/internal/outlook"
	"cozyfarm.local/golang/internal/trade"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestR25MarketOutlookAndDeedPlan(t *testing.T) {
	buf, e := os.ReadFile("testdata/outlook_odin.tsv")
	if e != nil {
		t.Fatal(e)
	}
	lines := strings.Split(strings.TrimSpace(string(buf)), "\n")
	if len(lines) != 1620 {
		t.Fatal(len(lines))
	}
	flag := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	blocked, equal, better, land := 0, 0, 0, 0
	for n, line := range lines {
		ss := strings.Fields(line)
		vals := make([]int, len(ss)-1)
		for i, s := range ss[1:] {
			vals[i], e = strconv.Atoi(s)
			if e != nil {
				t.Fatal(e)
			}
		}
		g := f.New()
		var got []int
		switch ss[0] {
		case "market":
			if len(vals) != 46 {
				t.Fatal(n, len(vals))
			}
			day, item, mode, m := vals[0], vals[1], vals[2], vals[3]
			g.Day = day
			g.Inv[item], g.Stash[item], g.Coins = 9, 888, 64
			switch m {
			case 1:
				g.Inv[item] = 0
			case 2:
				g.Inv[item] = 3
			case 3:
				g.Coins = trade.CoinLimit - 23
			case 4:
				g.Coins = trade.CoinLimit
			case 5:
				g.Inv[item] = 999
				g.Coins = trade.CoinLimit - 150
			}
			ref := g
			v := o.Market(&g, item, mode)
			if ref != g {
				t.Fatalf("row %d market forecast mutates world", n)
			}
			var wait, fit, nowP, maxFit, maxP, wday, wwait, wfit, wp, tOver, bOver int
			if v.Count > 0 {
				a, b, w := v.Days[0], v.Days[v.Best], v.Days[v.WalletBest]
				wait = b.Day - a.Day
				fit, nowP, maxFit, maxP = a.Fit, a.Payout, b.Fit, b.Payout
				wday, wwait, wfit, wp = w.Day, w.Day-a.Day, w.Fit, w.Payout
				room := trade.CoinLimit - g.Coins
				tOver, bOver = flag(v.TodayValue > room), flag(v.BestValue > room)
				if v.Quantity > 0 && wp == 0 {
					blocked++
				}
				if v.Best != v.WalletBest && w.Payout > b.Payout {
					better++
				}
				if v.Best == 0 && v.Flat {
					equal++
				}
			} else if v.Best != -1 || v.WalletBest != -1 {
				t.Fatalf("invalid market %d indexed a missing day", n)
			}
			got = []int{day, item, mode, m, v.Count, v.Best, v.Bag, flag(v.Count != 0), flag(v.Flat), v.Count, v.Quantity, v.TodayValue, v.BestValue, v.BestValue - v.TodayValue, wait, fit, nowP, maxFit, maxP, wday, wwait, wfit, wp, tOver, bOver}
			for _, z := range v.Days {
				got = append(got, z.Day, z.Unit, flag(z.Peak))
			}
		case "land":
			land++
			l, target, m := vals[0], vals[1], vals[2]
			g.Level, g.Day = l, 1
			switch m {
			case 1:
				g.Inv[f.Bread], g.Inv[f.Wheat], g.Stash[f.Wheat] = 1, 3, 90
			case 2:
				g.Inv[f.Cheese], g.Inv[f.Egg], g.Coins, g.Stash[f.WoolCake] = 2, 6, 500, 1
			case 3:
				for i := 1; i < f.NumItems; i++ {
					g.Inv[i] = 99
				}
				g.Coins = 8000
			case 4:
				g.Day, g.Inv[f.Wheat], g.Inv[f.Egg], g.Stash[f.Fertilizer] = 2, 5, 2, 660
			case 5:
				g.Day, g.Inv[f.Honey], g.Inv[f.Wool], g.Stash[f.Wheat], g.Coins = 2, 1, 1, 5, 1
			}
			ref := g
			v := o.Land(&g, target)
			if ref != g {
				t.Fatalf("row %d land plan mutates world", n)
			}
			got = []int{l, target, m, flag(v.Valid), flag(v.Achieved), flag(v.Next), v.Target, v.CoinCost, v.CoinGap, v.PlotsNow, v.PlotsTarget, v.AnimalsNow, v.AnimalsTarget, v.WheatNow, v.WheatTarget}
			for i := 0; i < f.NumItems; i++ {
				got = append(got, v.Direct[i], v.Raw[i])
			}
			for _, q := range v.Needs {
				got = append(got, q.Item, q.Required, q.Bag, q.Chest, q.Seek, q.Held, q.KeepGap)
			}
			for i := 0; i < len(v.PensNow); i++ {
				got = append(got, v.PensNow[i], v.PensTarget[i])
			}
			goals := []string{"", "pouch", "buy-bee", "no-room-bee", "save-bee", "find-feed-bee", "feed-bee", "wait-bee", "space-bee", "collect-bee", "fetch-bee", "collect-sheep", "grow-wheat", "craft-cake", "sell-cake", "fetch-cake", "fetch-sheep", "buy-sheep", "no-room-sheep", "save-sheep", "find-feed-sheep", "feed-sheep", "wait-sheep", "space-sheep", "fetch-wheat"}
			code := -1
			for i, s := range goals {
				if s == v.Goal {
					code = i
					break
				}
			}
			got = append(got, code)
		default:
			t.Fatal(ss[0])
		}
		if len(got) != len(vals) {
			t.Fatalf("row %d columns Go=%d Odin=%d", n+1, len(got), len(vals))
		}
		for i, x := range got {
			if x != vals[i] {
				t.Fatalf("row %d %s col %d expected %d got %d in %s", n+1, ss[0], i, vals[i], x, line)
			}
		}
	}
	if blocked == 0 || equal == 0 || better == 0 || land != 180 {
		t.Fatal(blocked, equal, better, land)
	}
	t.Logf("1440 original 7-day/terminal market forecasts + 180 cumulative deed plans; %d full-pouch, %d flat, %d prefer lower unit price for greater achievable payout; no state edits", blocked, equal, better)
}
