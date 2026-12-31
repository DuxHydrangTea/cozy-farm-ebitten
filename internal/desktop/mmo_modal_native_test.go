//go:build !js

package desktop

import (
	"testing"
	"time"

	e "github.com/hajimehoshi/ebiten/v2"
)

func TestMMOModalCancellation(t *testing.T) {
	var g mmoShell
	g.shipping.open = true
	g.farmMap.phase = "reading"
	if g.modalStack().top() != modalMap {
		t.Fatal("map should own Esc")
	}
	g.handleMMOSystemEscape(time.Now())
	if !g.farmMap.abandoned || !g.shipping.open || g.modalStack().top() != modalSystem {
		t.Fatal("pending GET or underlying menu lost")
	}
	g.systemMenu.neutral = false
	g.farmMap = mmoFarmMapUI{}
	if g.modalStack().top() != modalShipping {
		t.Fatal("stale layer after async close")
	}
	g.shipping.open = false
	if g.modalStack().top() != modalNone {
		t.Fatal("leaked modal")
	}
}

func TestMMOModalChannelInput(t *testing.T) {
	g, _, _ := makeMMOCommandQA(t)
	panel := &riverMMOTown{}
	g.town.panel = panel
	g.controls.focused = true
	g.controls.keys[e.KeyF6].pressed = true
	if !g.routeChannelPanel() || !panel.open || g.preview.mmoTown != nil {
		t.Fatal("open without mutating renderer")
	}
	g.controls.keys[e.KeyF6] = mmoButton{held: true}
	if !g.routeChannelPanel() || !panel.open {
		t.Fatal("held key closed chooser")
	}
	g.controls.x, g.controls.y = mmoChannelClose.x+2, mmoChannelClose.y+2
	g.controls.mouse[e.MouseButtonLeft] = mmoButton{pressed: true, held: true}
	if !g.routeChannelPanel() || panel.press != "close" {
		t.Fatal("missing press")
	}
	g.controls.focused = false
	g.routeChannelPanel()
	g.controls.focused = true
	g.controls.mouse[e.MouseButtonLeft] = mmoButton{released: true}
	if !g.routeChannelPanel() || !panel.open || panel.press != "" {
		t.Fatal("stale release")
	}
	g.controls.keys[e.KeyF6].pressed = true
	if !g.routeChannelPanel() || panel.open {
		t.Fatal("close")
	}
}

func TestMMOModalTickDoesNotFallThrough(t *testing.T) {
	g, api, _ := makeMMOCommandQA(t)
	g.controls.focused = true
	g.controls.keys[e.KeyB].pressed = true
	g.controls.keys[e.KeyI].pressed = true
	if !g.routeFarmPanels() || !g.building.open || g.shipping.open {
		t.Fatal("opening priority")
	}
	if !g.routeFarmPanels() || g.building.open || g.shipping.open {
		t.Fatal("closing edge leaked to inventory")
	}
	g.shipping.open = true
	g.controls.keys[e.KeyI] = mmoButton{}
	if !g.routeFarmPanels() || !g.shipping.open || g.building.open {
		t.Fatal("B escaped shipping")
	}
	g.farmMap.phase = mapPhaseReading
	g.controls.keys[e.KeyF4].pressed = true
	if !g.routeModalInput(true, false, g.recovery, time.Unix(1, 0)) || !g.farmMap.abandoned || !g.shipping.open || len(api.requests) != 0 {
		t.Fatal("map lost ownership while reading")
	}
}
