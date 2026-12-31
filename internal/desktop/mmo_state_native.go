//go:build !js

package desktop

import (
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

type mmoFarmAction uint8

const (
	farmLocked mmoFarmAction = iota
	farmIdle
	farmMoving
	farmUsingTool
	farmFishing
)

// Resolve intent only. Walk animation and network reconciliation have their
// own clocks and may continue after a local movement edge.
func (g *mmoShell) stepFarmAction() (mmoFarmAction, protocol.Direction) {
	const stop = protocol.DirectionStop
	if g.farmMap.phase != "" {
		return farmLocked, stop
	}
	if g.farmNeutral {
		if g.controls.focused && !g.inputFocusBlocked && g.indoorDirection() == stop {
			g.farmNeutral = false
		}
		return farmLocked, stop
	}
	if g.indoor.mode != "" {
		return farmLocked, stop
	}
	if g.fishingLocked() {
		return farmFishing, stop
	}
	if g.cadencePending() || g.cadenceVisualActive() {
		return farmUsingTool, stop
	}
	if g.inputFocusBlocked || g.building.review != nil || g.productive.open || g.shipping.open ||
		g.commands.busy || g.preview == nil || g.preview.s.InTown() || g.preview.s.InInterior() || !g.controls.focused {
		return farmLocked, stop
	}
	if d := g.mmoKeyboardDirection(); d != stop {
		return farmMoving, d
	}
	return farmIdle, stop
}
func (g *mmoShell) farmInputDirection() protocol.Direction {
	action, d := g.stepFarmAction()
	if action == farmMoving {
		return d
	}
	return protocol.DirectionStop
}

// Return true only on entry. Repeated observations of the same failure
// must not restart backoff or close a newly established socket.
func (r *mmoAutoRecovery) enter(kind string, now time.Time) bool {
	if r.active && r.kind == kind {
		return false
	}
	r.active = true
	r.kind = kind
	r.attempts = 0
	r.next = now.Add(mmoRecoveryDelay(r.owner, r.epoch, 0))
	return true
}

func (r *mmoAutoRecovery) ready(now time.Time, waiting bool) bool {
	if waiting {
		return false
	}
	if r.next.IsZero() {
		r.next = now.Add(mmoRecoveryDelay(r.owner, r.epoch, r.attempts))
		return false
	}
	return !now.Before(r.next)
}

// Mode handoffs are deliberately not playable locations. Connection recovery
// is orthogonal: it must not erase the location being recovered.
type mmoLocation uint8

const (
	locationTransition mmoLocation = iota
	locationFarm
	locationTown
	locationIndoor
)

func (g *mmoShell) location() mmoLocation {
	switch {
	case g.indoor.mode == "room" && g.town.mode == "":
		return locationIndoor
	case g.town.mode == "town" && g.indoor.mode == "":
		return locationTown
	case g.town.mode == "" && g.indoor.mode == "":
		return locationFarm
	default:
		return locationTransition
	}
}
