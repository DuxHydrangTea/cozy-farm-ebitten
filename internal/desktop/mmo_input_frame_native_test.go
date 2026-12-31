//go:build !js

package desktop

import (
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
	e "github.com/hajimehoshi/ebiten/v2"
)

func TestMMOInputFrame(t *testing.T) {
	var g mmoShell
	f := &g.controls
	f.keys[e.KeyW].held = true
	f.keys[e.KeyS].held = true
	if !g.mmoMovementInputDown() || g.townDirection() != protocol.DirectionStop {
		t.Fatal("opposite keys must not release neutral latch")
	}
	f.keys[e.KeyE].held = true
	if f.interact() {
		t.Fatal("held E repeated")
	}
	f.keys[e.KeyE].pressed = true
	if !f.interact() || !f.interact() {
		t.Fatal("edge consumed by observer")
	}
	f.mouse[e.MouseButtonLeft].released = true
	if f.idle() {
		t.Fatal("release must preempt background GET")
	}
	f.pads = make([]mmoPad, 2)
	f.pads[1].buttons[e.StandardGamepadButtonFrontBottomLeft].pressed = true
	if !f.mapToggle() {
		t.Fatal("second standard pad ignored")
	}
}
func TestMMOCapabilitiesRefresh(t *testing.T) {
	for _, block := range []func(*mmoShell){
		func(g *mmoShell) { g.shipping.armed = true },
		func(g *mmoShell) { g.journal.ui.open = true },
		func(g *mmoShell) { g.farmMap.phase = "reading" },
		func(g *mmoShell) { g.commands.busy = true },
		func(g *mmoShell) { g.inputFocusBlocked = true },
	} {
		var g mmoShell
		if !g.farmCapabilities().refresh {
			t.Fatal("idle gate")
		}
		block(&g)
		if g.farmCapabilities().refresh {
			t.Fatal("stale permissions")
		}
	}
}

func BenchmarkMMOInputRouting(b *testing.B) {
	var g mmoShell
	g.controls.focused = true
	g.controls.pads = make([]mmoPad, 1)
	g.shipping.open = true
	b.ReportAllocs()
	for b.Loop() {
		if g.modalStack().top() != modalShipping || g.farmCapabilities().refresh || g.controls.mapToggle() {
			b.Fatal("unexpected route")
		}
	}
}

func TestMMOInputMapPin(t *testing.T) {
	f := mmoInputFrame{x: 6, y: 9, pads: make([]mmoPad, 2)}
	f.keys[e.KeyArrowLeft].held = true
	f.pads[1].buttons[e.StandardGamepadButtonRightBottom].pressed = true
	f.mouse[e.MouseButtonLeft].released = true
	if pin := f.mapPin(); pin.x != 6 || pin.y != 9 || !pin.release || pin.set || pin.dx != -1 {
		t.Fatalf("wrong pin: %+v", pin)
	}
	f.pads[0].buttons[e.StandardGamepadButtonRightBottom].pressed = true
	if !f.mapPin().set {
		t.Fatal("first controller ignored")
	}
}
