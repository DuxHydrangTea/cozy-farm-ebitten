package desktop

import (
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverBuildAcquireDoesNotPlaceOnSameOrHeldInput(t *testing.T) {
	target := r.At(55, 92)
	tests := []struct {
		name                                          string
		action                                        riverInput
		stock, coins, wantStock, coinSpent, woodSpent int
	}{
		{"gamepad buy", riverInput{padDpad: riverPadRight, use: true, down: true}, 0, 100, 1, 2, 0},
		{"keyboard buy", riverInput{buy: true, use: true, down: true}, 0, 100, 1, 2, 0},
		{"gamepad craft", riverInput{padDpad: riverPadLeft, use: true, down: true}, 0, 100, 1, 0, 1},
		{"keyboard craft", riverInput{craft: true, use: true, down: true}, 0, 100, 1, 0, 1},
		{"failed purchase with existing stock", riverInput{buy: true, use: true, down: true}, 1, 0, 1, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := farmCheckGame()
			g.build, g.kind = true, r.Fence
			g.s.Player, g.dir = r.At(55, 91).Center(), r.At(0, 1)
			g.s.Stock[r.Fence], g.s.Coins = tt.stock, tt.coins
			wood := g.s.Wood
			step := func(in riverInput) {
				t.Helper()
				if err := g.stepRiver(in, 0, 0, false); err != nil {
					t.Fatal(err)
				}
			}
			step(tt.action)
			if g.s.Coins != tt.coins-tt.coinSpent || g.s.Wood != wood-tt.woodSpent ||
				g.s.Stock[r.Fence] != tt.wantStock || g.s.Index(target) >= 0 || g.preview.Foot != target || g.problem != "" {
				t.Fatalf("acquisition must only change stock/price, not place: pocket %d bag %d aim %v problem %s", g.s.Coins, g.s.Stock[r.Fence], g.aim, g.problem)
			}
			for range 6 {
				step(riverInput{down: true})
			}
			if g.s.Index(target) >= 0 || g.s.Stock[r.Fence] != tt.wantStock {
				t.Fatal("held confirmation bypassed preview")
			}
			step(riverInput{}) // release, then a deliberately fresh press
			step(riverInput{use: true, down: true})
			i := g.s.Index(target)
			if i < 0 || g.s.Objects[i].Kind != r.Fence || g.s.Stock[r.Fence] != tt.wantStock-1 ||
				g.s.Coins != tt.coins-tt.coinSpent || g.s.Wood != wood-tt.woodSpent {
				t.Fatal("explicit placement should use exactly one stock item, not pay again")
			}
		})
	}
}

func TestRiverBuildStartMoveRequiresFreshPlacement(t *testing.T) {
	g := farmCheckGame()
	g.build, g.kind = true, r.Fence
	g.s.Player, g.dir = r.At(55, 91).Center(), r.At(0, 1)
	start, end := r.At(55, 92), r.At(55, 91)
	if why := g.s.Place(r.Object{Kind: r.Fence, Foot: start}, -1, true); why != "" {
		t.Fatal(why)
	}
	stock := g.s.Stock
	step := func(in riverInput) {
		t.Helper()
		if err := g.stepRiver(in, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	step(riverInput{padDpad: riverPadUp, use: true, down: true})
	if g.moving < 0 || g.s.Index(start) != g.moving || g.s.Stock != stock || !strings.Contains(g.msg, "vị trí mới") {
		t.Fatal("start Move must stay in preview")
	}
	step(riverInput{})
	g.s.Player = r.At(55, 90).Center()
	step(riverInput{use: true})
	i := g.s.Index(end)
	if g.moving != -1 || i < 0 || g.s.Objects[i].Kind != r.Fence || g.s.Index(start) >= 0 || g.s.Stock != stock {
		t.Fatal("explicit movement did not keep object identity/stock")
	}
}

func TestRiverBuildBuyPreviewAtInvalidTileStillKeepsStock(t *testing.T) {
	g := farmCheckGame()
	g.build, g.kind = true, r.Fence
	g.s.Player, g.dir = r.At(59, 93).Center(), r.At(0, 1)
	p := r.At(59, 94)
	soil, exists := g.s.Fields[p.ID()]
	if !exists || g.s.Index(p) >= 0 {
		t.Fatal("expected an unoccupied starter field fixture")
	}
	g.s.Stock[r.Fence] = 0
	before := g.s.Coins
	for _, in := range []riverInput{{buy: true, use: true, down: true}, {}, {use: true, down: true}} {
		if err := g.stepRiver(in, 0, 0, false); err != nil {
			t.Fatal(err)
		}
		if g.s.Fields[p.ID()] != soil || g.s.Index(p) >= 0 || g.s.Stock[r.Fence] != 1 ||
			g.s.Coins != before-r.Catalog[r.Fence].Cost || !strings.Contains(g.problem, "luống") {
			t.Fatal("buy/invalid placement touched established soil or lost stock", g.problem, g.s.Stock[r.Fence])
		}
	}
}
