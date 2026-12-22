package desktop

import (
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverMapPinClickUsesActualEntrancesAndExactBounds(t *testing.T) {
	g := farmCheckGame()
	g.showRiverMap()
	b := riverMapArea
	for _, v := range []struct {
		x, y int
		want r.Cell
	}{
		{b.x, b.y, r.At(0, 0)},
		{b.x + b.w - 1, b.y + b.h - 1, r.At(r.Rows-1, r.Cols-1)},
	} {
		if q, ok := riverMapCellAt(v.x, v.y); !ok || q != v.want {
			t.Fatalf("map coordinate %v,%v selected %v", v.x, v.y, q)
		}
	}
	if _, ok := riverMapCellAt(b.x+b.w, b.y); ok {
		t.Fatal("just outside map accepted")
	}
	well := g.s.Objects[2]
	x, y := riverMapPoint(well.Anchor())
	click := func(x, y float64) {
		g.stepRiverMapPin(riverMapPinInput{x: int(x), y: int(y), press: true})
		g.stepRiverMapPin(riverMapPinInput{x: int(x), y: int(y), release: true})
	}
	before, at := g.s.Minutes, g.s.Player
	click(x, y)
	if !g.mapPin.hasPin || g.mapPin.pin != well.Door() || g.mapPin.pin == well.Foot || g.s.Minutes != before || g.s.Player != at {
		t.Fatal("well marker didn't pin door without affecting world", g.mapPin)
	}
	water, blocked := r.At(-1, -1), r.At(-1, -1)
	for idx := 0; idx < r.Size; idx++ {
		q := r.From(idx)
		if r.Land(q) == r.Water && !water.Valid() {
			water = q
		}
		if i := g.s.Index(q); i >= 0 && g.s.Objects[i].Kind == r.Oak && !blocked.Valid() {
			blocked = q
		}
		if water.Valid() && blocked.Valid() {
			break
		}
	}
	for _, q := range []r.Cell{water, blocked} {
		if !q.Valid() {
			t.Fatal("fixture lacks water or solid vegetation")
		}
		a, z := riverMapCellPoint(q)
		click(a, z)
		if g.mapPin.pin != well.Door() || !g.mapPin.hasPin || !strings.Contains(g.mapPin.note, "không đi được") {
			t.Fatal("invalid water or solid tile replaced old pin", q)
		}
	}
	g.stepRiverMapPin(riverMapPinInput{x: 1, y: 1, press: true})
	g.stepRiverMapPin(riverMapPinInput{x: int(x), y: int(y), release: true})
	if !g.mapPin.hasPin || g.mapPin.pin != well.Door() {
		t.Fatal("gesture starting outside the map changed a pin")
	}
	g.stepRiverMapPin(riverMapPinInput{clear: true})
	if g.mapPin.hasPin || g.riverMapPinBearing() != "" {
		t.Fatal("clear didn't remove pin and HUD bearing")
	}
}

func TestRiverMapPinDpadOrKeyboardBearsWithoutAutoMovement(t *testing.T) {
	g := farmCheckGame()
	g.showRiverMap()
	before := g.s.Player
	g.stepRiverMapPin(riverMapPinInput{cycle: true})
	if !g.mapPin.cursorVisible || g.mapPin.cursor != g.s.Objects[0].Door() {
		t.Fatal("cycle should select farmhouse door first", g.mapPin)
	}
	g.stepRiverMapPin(riverMapPinInput{set: true})
	if g.mapPin.pin != g.s.Objects[0].Door() || !g.mapPin.hasPin || g.riverMapPinBearing() == "" {
		t.Fatal("enter/A didn't place a visible bearing")
	}
	g.mapOpen = false
	g.showRiverMap()
	if g.mapPin.cursorVisible || !g.mapPin.hasPin || g.s.Player != before {
		t.Fatal("map reopen lost pin or moved the player")
	}
	x := g.mapPin.cursor.Col
	g.stepRiverMapPin(riverMapPinInput{dx: 1})
	if g.mapPin.cursor.Col != x+1 {
		t.Fatal("tap didn't move by one cell")
	}
	for range 65 {
		g.stepRiverMapPin(riverMapPinInput{dx: 1})
	}
	if g.mapPin.cursor.Col <= x+15 || g.mapPin.cursor.Col >= r.Cols || g.s.Player != before {
		t.Fatal("held cursor didn't accelerate inside bounds, or moved player")
	}
}
