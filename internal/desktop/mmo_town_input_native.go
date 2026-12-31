//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	e "github.com/hajimehoshi/ebiten/v2"
	"time"
)

func (g *mmoShell) townDirection() protocol.Direction {
	return g.mmoKeyboardDirection()
}

func (g *mmoShell) advanceMMOTown(inputReady bool) bool {
	if _, ok := g.townAPI(); !ok {
		return false
	}
	t := &g.town
	g.pollTownStream()
	if t.mode == "" {
		if inputReady && g.controls.focused && g.auth.AccessToken != "" && g.pending == nil && !g.cadencePending() && !g.shipping.open && g.controls.tap(e.KeyF6) {
			g.openTownChooser()
			return true
		}
		return false
	}
	if g.movement.socket != nil {
		g.movement.socket.SetDirection(protocol.DirectionStop)
	}
	if !g.controls.focused {
		g.townShop.interrupt()
		g.townMarket.interrupt()
		t.focusBlocked = true
		t.presentation = mmoTownPresentation{}
		t.pump.set(g.stepTownPlayer(protocol.DirectionStop, false, false))
		if t.panel != nil {
			t.panel.press = ""
		}
		return true
	}
	if t.focusBlocked {
		held := g.townDirection() != protocol.DirectionStop || g.controls.mouseDown(e.MouseButtonLeft) || (g.townMarket.open && !g.marketNeutral())
		for _, key := range []e.Key{e.KeyF6, e.KeyE, e.KeyF, e.KeyT, e.KeyEscape, e.KeyEnter, e.KeyPageUp, e.KeyPageDown, e.KeySpace, e.KeyMinus, e.KeyEqual, e.KeyEnd, e.KeyDigit1, e.KeyDigit2, e.KeyDigit3, e.KeyDigit5, e.KeyTab} {

			held = held || g.controls.down(key)
		}
		t.pump.set(g.player.block(g.frame, g.location(), playerLocked))
		if !held {
			t.focusBlocked = false
		}
		return true
	}
	if !inputReady || g.pending != nil {
		t.pump.set(g.player.block(g.frame, g.location(), playerLocked))
		return true
	}
	if g.commands.retry != nil {
		t.pump.set(g.player.block(g.frame, g.location(), playerLocked))
		if g.controls.cancel() {
			g.openMMOSystemMenu(false)
		}
		return true
	}
	switch t.mode {
	case "choose":
		if g.preview == nil {
			t.mode = "recover_leave"
			return true
		}
		g.routeChannelPanel()
		if !t.panel.open && t.mode == "choose" {
			g.resetMMOTown()
		}
	case "town":
		if !t.hasFrame || t.conn == nil {
			t.mode = "recover_join"
			return true
		}
		if g.preview == nil {
			t.mode = "recover_join"
			return true
		}
		if g.routeTradePanel() {
			return true
		}
		handled := g.routeChannelPanel()
		if t.mode != "town" || handled || t.panel.open {
			t.pump.set(g.stepTownPlayer(protocol.DirectionStop, true, true))
			return true
		}
		if g.controls.interact() && g.townCanReturn() {
			g.beginTownLeave(false)
			return true
		}
		if (g.controls.interact() || g.controls.padTap(e.StandardGamepadButtonRightBottom)) && g.openMMOTownMarket() {
			return true
		}
		if g.controls.interact() && g.openMMOTownShop() {
			return true
		}
		if g.controls.interact() && g.openMMONearbySocial() {
			return true
		}
		if g.controls.cancel() {
			g.openMMOSystemMenu(false)
			return true
		}
		physical := g.townDirection()
		actual := g.stepTownPlayer(physical, true, false)
		now := time.Now()
		t.anim.recordInput(actual, true, now)
		g.advanceTownPrediction(now, physical, actual)
	case "recover_join", "recover_leave":
		// Recovery is owned by the shared Update-thread coordinator.
		if g.controls.cancel() {
			g.openMMOSystemMenu(false)
		}
	}
	return true
}
