//go:build !js

package desktop

import (
	"testing"

	e "github.com/hajimehoshi/ebiten/v2"
)

func TestMMOGameplayPolicy(t *testing.T) {
	g, _, _ := makeMMOCommandQA(t)
	g.controls.focused = true
	for a := actionFarmMove; a <= actionShip; a++ {
		if got := g.gameplayPolicy(a); got != inputAllowed {
			t.Fatalf("idle action %d blocked by %d", a, got)
		}
		g.inputFocusBlocked = true
		if g.gameplayPolicy(a) != blockedFocus {
			t.Fatalf("focus leak on %d", a)
		}
		g.inputFocusBlocked = false
	}
	g.shipping.open = true
	if g.gameplayPolicy(actionFish) != blockedModal || g.gameplayPolicy(actionFarmReview) != inputAllowed {
		t.Fatal("shipment must keep its own review and block fishing")
	}
	if g.shipLocked() {
		t.Fatal("shipment blocked itself")
	}
	g.shipping.open = false
	g.pending = &mmoPending{backgroundView: true}
	if g.gameplayPolicy(actionFish) != blockedWorker || g.gameplayPolicy(actionFarmMove) != inputAllowed {
		t.Fatal("preemption")
	}
	g.pending = nil
	g.controls.keys[e.KeyW].held = true
	g.controls.keys[e.KeyS].held = true
	if g.gameplayPolicy(actionFish) != blockedMotion || g.gameplayPolicy(actionJournal) != inputAllowed {
		t.Fatal("physical direction vs intent")
	}
	g.controls = mmoInputFrame{focused: true}
	g.townMarket.open = true
	if g.marketLocked() || g.gameplayPolicy(actionTownPrediction) != blockedModal {
		t.Fatal("market blocked itself or leaked prediction")
	}
	g.townMarket.open = false
	g.fishing.open = true
	if g.gameplayPolicy(actionFarmMove) != blockedFishing || g.gameplayPolicy(actionJournal) != blockedFishing {
		t.Fatal("fishing")
	}
	g.farmNeutral = true
	if g.gameplayPolicy(actionFarmMove) != blockedNeutral {
		t.Fatal("latch priority")
	}
}

func TestMMOGameplayPolicyAllocation(t *testing.T) {
	var g mmoShell
	var got mmoBlockReason
	if n := testing.AllocsPerRun(1000, func() {
		for a := actionFarmMove; a <= actionShip; a++ {
			got = g.gameplayPolicy(a)
		}
	}); n != 0 || got != inputAllowed {
		t.Fatal(n, got)
	}
}
