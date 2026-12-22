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

func riverMapPointerEvent(q r.Cell, press bool) riverMapPinInput {
	x, y := riverMapCellPoint(q)
	return riverMapPinInput{x: int(x), y: int(y), press: press, release: !press}
}

func TestRiverMapPointerHeldMouseCannotUndoFreshControllerPin(t *testing.T) {
	for _, simultaneous := range []bool{false, true} {
		name := "separate release"
		if simultaneous {
			name = "same frame"
		}
		t.Run(name, func(t *testing.T) {
			g := farmCheckGame()
			g.showRiverMap()
			q := g.mapPin.cursor
			if !g.s.Fits(q.Center()) {
				t.Fatal("fixture cursor is blocked")
			}
			g.stepRiverMapPin(riverMapPointerEvent(q, true))
			release := riverMapPointerEvent(q, false)
			if simultaneous {
				release.set = true
			} else {
				g.stepRiverMapPin(riverMapPinInput{set: true})
			}
			g.stepRiverMapPin(release)
			if !g.mapPin.hasPin || g.mapPin.pin != q || !g.mapPin.cursorVisible || g.mapPin.pointer != riverMapPointerNone ||
				!strings.Contains(g.mapPin.note, "Đã ghim") {
				t.Fatal("old mouse release undid deliberate controller pin", g.mapPin)
			}
			g.stepRiverMapPin(riverMapPointerEvent(q, false))
			if !g.mapPin.hasPin {
				t.Fatal("a second release without a fresh press undid the pin")
			}
			g.stepRiverMapPin(riverMapPointerEvent(q, true))
			g.stepRiverMapPin(riverMapPointerEvent(q, false))
			if g.mapPin.hasPin {
				t.Fatal("a fresh mouse click should still toggle the same pin")
			}
		})
	}
}

func TestRiverMapPointerCloseMustOwnOriginalPress(t *testing.T) {
	g := farmCheckGame()
	g.showRiverMap()
	b := riverMapClose.b
	x, y := b.x+b.w/2, b.y+b.h/2
	closePress := riverMapPinInput{x: x, y: y, press: true}
	closeRelease := riverMapPinInput{x: x, y: y, release: true}
	q := g.mapPin.cursor
	mapPress, mapRelease := riverMapPointerEvent(q, true), riverMapPointerEvent(q, false)
	g.stepRiverMapPin(closeRelease)
	g.stepRiverMapPin(mapPress)
	g.stepRiverMapPin(closeRelease)
	if !g.mapOpen || g.mapPin.hasPin {
		t.Fatal("a bare or mixed release should not close")
	}
	g.stepRiverMapPin(closePress)
	g.stepRiverMapPin(mapRelease)
	if !g.mapOpen || g.mapPin.hasPin {
		t.Fatal("Close-to-map drag should neither place nor close")
	}
	g.stepRiverMapPin(closePress)
	g.stepRiverMapPin(riverMapPinInput{set: true})
	g.stepRiverMapPin(closeRelease)
	if !g.mapOpen || !g.mapPin.hasPin || g.mapPin.pin != q {
		t.Fatal("held Close should not dismiss a fresh pad pin")
	}
	g.stepRiverMapPin(closePress)
	g.stepRiverMapPin(closeRelease)
	if g.mapOpen || !g.mapPin.hasPin {
		t.Fatal("a deliberate fresh Close failed or dropped the pin")
	}
	g.showRiverMap()
	g.stepRiverMapPin(mapRelease)
	if !g.mapOpen || !g.mapPin.hasPin {
		t.Fatal("old press followed a reopened map")
	}
	g.stepRiverMapPin(mapPress)
	g.stepRiverMapPin(riverMapPinInput{close: true})
	if g.mapOpen || g.mapPin.pointer != riverMapPointerNone || !g.mapPin.hasPin {
		t.Fatal("F4/LT/Esc must close and discard the gesture only")
	}
}

func TestRiverMapPointerClearsOrMovesWithoutLaterMouseAction(t *testing.T) {
	for _, branch := range []string{"clear", "landmark", "left", "lost focus", "same-frame navigation"} {
		t.Run(branch, func(t *testing.T) {
			g := farmCheckGame()
			g.showRiverMap()
			q := g.mapPin.cursor
			if !g.s.Fits(q.Center()) {
				t.Fatal("blocked selection fixture")
			}
			g.stepRiverMapPin(riverMapPinInput{set: true})
			g.stepRiverMapPin(riverMapPointerEvent(q, true))
			release := riverMapPointerEvent(q, false)
			switch branch {
			case "clear":
				g.stepRiverMapPin(riverMapPinInput{clear: true})
			case "landmark":
				g.stepRiverMapPin(riverMapPinInput{cycle: true})
			case "left":
				g.stepRiverMapPin(riverMapPinInput{dx: -1})
			case "lost focus":
				g.stepRiverMapPin(riverMapPinInput{lostFocus: true})
			case "same-frame navigation":
				release.dx = -1
			}
			g.stepRiverMapPin(release)
			if !g.mapOpen || g.mapPin.hasPin != (branch != "clear") || g.mapPin.pointer != riverMapPointerNone {
				t.Fatal("stale mouse release changed map state after deliberate input", g.mapPin)
			}
			if branch == "landmark" && g.mapPin.cursor != g.s.Objects[0].Door() {
				t.Fatal("lost landmark selection")
			}
			if (branch == "left" || branch == "same-frame navigation") && g.mapPin.cursor != q.Add(0, -1) {
				t.Fatal("lost deliberate direction")
			}
			if branch != "clear" && g.mapPin.pin != q {
				t.Fatal("changing cursor/focus somehow moved the pin")
			}
		})
	}
}

func TestRiverMapPointerDragSurvivesOnlyHarmlessHoverAndEdgeNoop(t *testing.T) {
	g := farmCheckGame()
	g.showRiverMap()
	before, minutes, forecast := g.s.Player, g.s.Minutes, g.mapRain
	first, target := r.At(57, 93), r.At(57, 96)
	if !g.s.Fits(first.Center()) || !g.s.Fits(target.Center()) {
		t.Fatal("fixture road is blocked")
	}
	g.mapPin.cursor = r.At(0, 0)
	g.stepRiverMapPin(riverMapPointerEvent(first, true))
	g.stepRiverMapPin(riverMapPinInput{dx: -1})     // Cannot move farther left.
	g.stepRiverMapPin(riverMapPinInput{x: 4, y: 4}) // Harmless hover, no new input.
	g.stepRiverMapPin(riverMapPointerEvent(target, false))
	if !g.mapOpen || !g.mapPin.hasPin || g.mapPin.pin != target || g.mapPin.cursorVisible ||
		g.s.Player != before || g.s.Minutes != minutes || g.mapRain != forecast {
		t.Fatal("a legitimate map drag no longer sets its final cell, or mutated the paused farm", g.mapPin)
	}
}
