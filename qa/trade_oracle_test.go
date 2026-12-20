package qa_test

import (
	"encoding/csv"
	"os"
	"strconv"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
)

func TestTradeOdinReference(t *testing.T) {
	f, e := os.Open("testdata/market_odin.tsv")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	reader := csv.NewReader(f)
	reader.Comma = '\t'
	reader.FieldsPerRecord = -1
	records, e := reader.ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	market, seeds := 0, 0
	for line, rec := range records {
		n := func(i int) int {
			t.Helper()
			v, e := strconv.Atoi(rec[i])
			if e != nil {
				t.Fatalf("bad row %d column %d", line, i)
			}
			return v
		}
		switch rec[0] {
		case "market":
			if len(rec) != 2+farm.NumItems {
				t.Fatalf("price row %d len %d", line, len(rec))
			}
			day := n(1)
			for item := range farm.NumItems {
				want := n(2 + item)
				if got := farm.MarketQuote(item, day); got != want {
					t.Errorf("day %d item %d got %d / want %d", day, item, got, want)
				}
				market++
			}
		case "seed":
			if len(rec) != 9 {
				t.Fatalf("seed row %d len %d", line, len(rec))
			}
			g := farm.New()
			g.Day, g.Level = n(1), n(2)
			item, fix := n(3), n(4)
			g.Area = farm.Town
			g.Player = world.Stalls[trade.Seeds]
			coin := [...]int{24, 0, 999}
			stock := [...]int{0, 0, 998}
			g.Coins, g.Inv[item] = coin[fix], stock[fix]
			seen := false
			for _, o := range trade.Rows(&g, trade.Seeds, true) {
				if o.Key != "buy-seed" || o.Item != item {
					continue
				}
				seen = true
				snap := g
				_, ok := trade.Apply(&g, o)
				if o.Count != n(5) || ok != (n(6) != 0) || g.Inv[item] != n(7) || g.Coins != n(8) {
					t.Errorf("row %d day=%d level=%d item=%d scenario=%d: Go count/success/holdings/coins=%d/%t/%d/%d, Odin=%q", line, g.Day, g.Level, item, fix, o.Count, ok, g.Inv[item], g.Coins, rec[5:])
				}
				if !ok && g != snap {
					t.Errorf("row %d declined but mutated state", line)
				}
				break
			}
			if !seen {
				t.Errorf("missing seed item %d", item)
			}
			seeds++
		default:
			t.Fatalf("unknown oracle row %q", rec[0])
		}
	}
	if market != 28*farm.NumItems || seeds != 4*5*7*3 {
		t.Fatalf("incomplete reference: %d prices, %d purchases", market, seeds)
	}
}
