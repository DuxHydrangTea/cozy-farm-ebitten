package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
	"testing"
)

func TestSixReachableCountersAndNpc(t *testing.T) {
	for c := trade.Seeds; c <= trade.Workshop; c++ {
		g := testDesktop()
		g.state.Area = farm.Town
		if c == trade.Workshop {
			g.state.Area = farm.Farm
			g.state.Player = world.ProcessPos
		} else {
			g.state.Player = world.Stalls[c]
		}
		b := g.state.Coins
		g.step(input{slot: -1, interact: true, ok: true})
		if g.menu != merchant || g.market.counter != c || b != g.state.Coins {
			t.Fatalf("open %d", c)
		}
		g.step(input{slot: -1, back: true, ok: true})
		if g.menu != playing || b != g.state.Coins {
			t.Fatalf("back %d", c)
		}
	}
	g := testDesktop()
	if err := g.setupSmoke("mira"); err != nil {
		t.Fatal(err)
	}
	if g.menu != neighbor || g.neighborIndex != town.Mira {
		t.Fatal("Mira fixture not in reach")
	}
	g.step(input{slot: -1, back: true})
	if g.menu != playing {
		t.Fatal("dialog did not close")
	}
}
func TestShopLastPaintedAndAtomic(t *testing.T) {
	g := testDesktop()
	if err := g.setupSmoke("seeds"); err != nil {
		t.Fatal(err)
	}
	// Opening E and unpainted confirmation cannot buy.
	g.step(input{slot: -1, ok: true})
	if g.state.Coins != 24 {
		t.Fatal("purchase before paint")
	}
	g.offerPaint(trade.Rows(&g.state, 0, false))
	g.step(input{slot: -1, batchEdge: true, ok: true})
	if g.state.Coins != 24 || g.market.painted {
		t.Fatal("amount toggle also confirmed")
	}
	g.offerPaint(trade.Rows(&g.state, 0, true))
	g.state.Coins = 23
	g.step(input{slot: -1, ok: true})
	if g.state.Inv[1] != 6 || g.state.Coins != 23 {
		t.Fatal("stale offer")
	}
	g.offerPaint(trade.Rows(&g.state, 0, true))
	g.step(input{slot: -1, ok: true})
	if g.state.Coins != 3 || g.state.Inv[1] != 10 {
		t.Fatal("approved exact 4-pack")
	}
	g.step(input{slot: -1, ok: true})
	if g.state.Inv[1] != 10 || g.state.Coins != 3 {
		t.Fatal("double debit")
	}
}
func TestShopClickSourceAndModalRelease(t *testing.T) {
	g := testDesktop()
	g.setupSmoke("seeds")
	g.offerPaint(trade.Rows(&g.state, 0, false))
	b := g.shopRect()
	x, y := b.x+524, b.y+250
	g.step(input{slot: -1, mx: x, my: y, click: true, mouseHold: true})
	if g.state.Coins != 24 {
		t.Fatal("purchased on press")
	}
	g.step(input{slot: -1, mx: x - 150, my: y, release: true})
	if g.state.Coins != 24 || g.market.batch {
		t.Fatal("release in different button")
	}
	g.step(input{slot: -1, mx: x, my: y, click: true, mouseHold: true})
	g.step(input{slot: -1, mx: x, my: y, release: true})
	if g.state.Coins != 19 || g.state.Inv[1] != 7 {
		t.Fatal("matched click did not buy")
	}
	g.step(input{slot: -1, back: true})
	g.state.Area = farm.Farm
	g.state.Player = world.BedPos
	g.state.Clock = 480
	g.state.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	g.step(input{slot: -1, interact: true})
	g.restPaint()
	g.step(input{slot: -1})
	left, right := g.restButtons()
	mx, my := right.x+5, right.y+5
	g.step(input{slot: -1, mx: mx, my: my, click: true, mouseHold: true})
	g.step(input{slot: -1, mx: left.x + 7, my: my, release: true})
	if g.state.Day != 1 || g.menu != sleep {
		t.Fatal("mismatched sleep accepted")
	}
	g.step(input{slot: -1, mx: mx, my: my, click: true, mouseHold: true})
	g.step(input{slot: -1, mx: mx, my: my, release: true})
	if g.state.Day != 2 {
		t.Fatal("confirmed sleep")
	}
}
func TestPointerRemoteNpcAndReturn(t *testing.T) {
	g := testDesktop()
	g.state.Area = farm.Town
	g.state.Clock = 140
	g.state.Player = world.TownStart
	p := town.Positions(g.state.Day, g.state.Clock)[town.Mira]
	a, ok := g.townPointer(p)
	if a.Kind != "npc" || ok {
		t.Fatal("remote NPC had interaction reach")
	}
	g.state.Player = world.Vec{X: p.X, Y: p.Y + 18}
	a, ok = g.townPointer(p)
	if !ok || a.Kind != "npc" {
		t.Fatal("near NPC selection")
	}
	g.action(a.Kind, a.Index, true, false)
	if g.menu != neighbor {
		t.Fatal("not opened")
	}
}
