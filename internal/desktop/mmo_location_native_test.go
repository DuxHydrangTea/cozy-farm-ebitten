//go:build !js

package desktop

import "testing"

func TestMMOLocationSuspendExit(t *testing.T) {
	var g mmoShell
	g.movement.enabled = true
	g.movement.hasPose = true
	g.suspendLocation()
	if !g.farmNeutral || !g.indoor.neutral || !g.town.requireNeutral || g.movement.hasPose || !g.movement.enabled {
		t.Fatal("lost stop or rollout")
	}
	g.town.mode = "recover_leave"
	g.suspendLocation()
	if g.location() != locationTransition || g.town.mode != "recover_leave" {
		t.Fatal("lost uncertain leave")
	}
	g.exitSessionLocations()
	g.exitSessionLocations()
	if g.location() != locationFarm || g.farmNeutral || g.town.requireNeutral || g.indoor.neutral {
		t.Fatal("stale session")
	}
}
