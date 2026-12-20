package qa_test

import (
	f "cozyfarm.local/golang/internal/farm"
	o "cozyfarm.local/golang/internal/outlook"
	"cozyfarm.local/golang/internal/trade"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestR25MaxLandGenuineNextGoals(t *testing.T) {
	b, err := os.ReadFile("testdata/land_goals_odin.tsv")
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(rows) != 37 {
		t.Fatal(len(rows))
	}
	goals := []string{"", "pouch", "buy-bee", "no-room-bee", "save-bee", "find-feed-bee", "feed-bee", "wait-bee", "space-bee", "collect-bee", "fetch-bee", "collect-sheep", "grow-wheat", "craft-cake", "sell-cake", "fetch-cake", "fetch-sheep", "buy-sheep", "no-room-sheep", "save-sheep", "find-feed-sheep", "feed-sheep", "wait-sheep", "space-sheep", "fetch-wheat"}
	entered := map[int]bool{}
	for _, s := range rows {
		var who string
		var k, m, want int
		n, err := fmt.Sscan(s, &who, &k, &m, &want)
		if err != nil || n != 4 || who != "terminal" || want < 0 || want >= len(goals) {
			t.Fatal(s, err)
		}
		entered[want] = true
		g := f.New()
		g.Level, g.Day, g.Coins = 4, 1, 0
		if k != 0 {
			g.Inv, g.Stash = [f.NumItems]int{}, [f.NumItems]int{}
			g.Animals = [20]f.Animal{}
			if k == f.Sheep {
				g.Inv[f.Honey] = 1
			}
			a := &g.Animals[0]
			switch m {
			case 0:
			case 1:
				g.Coins = 12000
			case 2:
				for j := range g.Animals {
					g.Animals[j].Kind = f.Chicken
				}
			case 3:
				a.Kind = k
			case 4:
				a.Kind = k
				g.Inv[f.Berry] = 1
			case 5:
				a.Kind, a.Feed, a.Progress = k, 10, .25
			case 6:
				a.Kind, a.Progress = k, 1
			case 7:
				a.Kind, a.Progress = k, 1
				g.Inv[f.Fertilizer] = 999
			case 8:
				a.Kind, a.Progress = k, .25
			case 9:
				a.Kind, a.Progress = k, .25
				g.Inv[f.Berry] = 1
			case 10:
				a.Kind, a.Progress = k, .9999
			case 11:
				a.Kind = k
				g.Animals[1] = f.Animal{Kind: k, Feed: 10}
			case 12:
				a.Kind = k
				g.Animals[1] = f.Animal{Kind: k, Feed: 10}
				g.Inv[f.Wheat], g.Inv[f.Berry] = 1, 1
			case 13:
				if k == f.Bee {
					g.Stash[f.Honey] = 1
				} else {
					g.Stash[f.Wool] = 1
				}
			case 14:
				a.Kind, a.Progress = k, 1
				g.Inv[f.Fertilizer] = 998
			default:
				t.Fatal(s)
			}
		} else {
			g.Inv[f.Honey], g.Inv[f.Wool] = 1, 1
			switch m {
			case 0:
				g.Inv[f.Wheat] = 0
			case 1:
				g.Inv[f.Wheat], g.Stash[f.Wheat] = 1, 1
			case 2:
				g.Inv[f.Wheat] = 2
			case 3:
				g.Stash[f.WoolCake] = 1
			case 4:
				g.Inv[f.WoolCake] = 1
			case 5:
				g.Inv[f.WoolCake], g.Coins = 1, trade.CoinLimit
			case 6:
				g.Inv[f.WoolCake] = 1
				g.Coins = trade.CoinLimit - f.MarketQuote(f.WoolCake, g.Day)
			default:
				t.Fatal(s)
			}
		}
		before := g
		v := o.Land(&g, 4)
		if g != before {
			t.Fatal("terminal advisory edits farm", s)
		}
		if v.Goal != goals[want] {
			t.Errorf("%s expected %s got %s", s, goals[want], v.Goal)
		}
	}
	for v := 1; v < len(goals); v++ {
		if !entered[v] {
			t.Errorf("missing original decision %d / %s", v, goals[v])
		}
	}
	t.Logf("37 original terminal Land goals cover %d distinct actionable recommendations", len(entered))
}
