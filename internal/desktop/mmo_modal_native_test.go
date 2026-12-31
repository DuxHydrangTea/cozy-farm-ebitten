//go:build !js

package desktop

import (
	"testing"
	"time"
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
