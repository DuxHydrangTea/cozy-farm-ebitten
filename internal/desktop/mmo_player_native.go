//go:build !js

package desktop

import "cozyfarm.local/golang/internal/mmo/protocol"

type playerAction uint8

const (
	playerLocked playerAction = iota
	playerIdle
	playerMoving
	playerUsingTool
	playerFishing
)

// The location is part of the state: walking into a new scene must not
// reuse an old direction, even when both scenes call it Moving.
type playerState struct {
	location mmoLocation
	action   playerAction
}

// One per authenticated shell. Owns player intent only, never a server pose,
// a socket or an animation clock. The zero value is locked during handoff.
type playerFSM struct {
	current, previous playerState
	enteredTick       int
	updatedTick       int
	direction         protocol.Direction
}

func (p *playerFSM) onExit() {
	if p.current.action == playerMoving {
		p.direction = protocol.DirectionStop
	}
}

func (p *playerFSM) onEnter(next playerState, tick int) {
	p.current = next
	p.enteredTick = tick
}

// Repeated observations (including held movement) are not re-entry.
// A location change always exits the old state, including Locked -> Locked.
func (p *playerFSM) transition(tick int, next playerState) {
	p.updatedTick = tick
	if next == p.current {
		return
	}
	p.onExit()
	p.previous = p.current
	p.onEnter(next, tick)
}

func (p *playerFSM) output() protocol.Direction {
	if p.current.action == playerMoving {
		return p.direction
	}
	return protocol.DirectionStop
}

// Only a grant from the active scene can release an action or a lock.
// The first eligible movement is sent on that same tick, without an
// artificial idle tick. Merely receiving a new direction cannot unlock.
func (p *playerFSM) grant(tick int, loc mmoLocation, d protocol.Direction) protocol.Direction {
	if !d.IsValid() || (loc != locationFarm && loc != locationTown && loc != locationIndoor) {
		return p.block(tick, loc, playerLocked)
	}
	if p.current.location == loc && (p.current.action == playerMoving || p.current.action == playerIdle) {
		return p.steer(tick, d)
	}
	return p.startMotion(tick, loc, d)
}

// Direction changes within Moving preserve the entry tick. Steer alone
// cannot interrupt a non-locomotion action or grant control in a new scene.
func (p *playerFSM) steer(tick int, d protocol.Direction) protocol.Direction {
	switch p.current.action {
	case playerIdle:
		if d.IsMoving() {
			return p.startMotion(tick, p.current.location, d)
		}
	case playerMoving:
		if !d.IsMoving() {
			return p.startMotion(tick, p.current.location, protocol.DirectionStop)
		}
		p.direction = d
	default:
		return protocol.DirectionStop
	}
	p.updatedTick = tick
	return p.output()
}

func (p *playerFSM) startMotion(tick int, loc mmoLocation, d protocol.Direction) protocol.Direction {
	action := playerIdle
	if d.IsMoving() {
		action = playerMoving
	}
	p.transition(tick, playerState{loc, action})
	p.direction = d
	return p.output()
}

// Stops are idempotent. An unsupported activity fails closed.
func (p *playerFSM) block(tick int, loc mmoLocation, action playerAction) protocol.Direction {
	switch action {
	case playerFishing:
		if loc != locationFarm && loc != locationTown {
			action = playerLocked
		}
	case playerUsingTool:
		if loc != locationFarm {
			action = playerLocked
		}
	default:
		action = playerLocked
	}
	p.transition(tick, playerState{loc, action})
	return p.output()
}

// Only the supplied FSM changes here. Refill probes a copy and must not
// release the live movement latch or change the player's transition history.
func (g *mmoShell) applyFarmInput(p *playerFSM) protocol.Direction {
	if loc := g.location(); loc != locationFarm {
		return p.block(g.frame, loc, playerLocked)
	}
	if g.farmMap.phase != "" || g.farmNeutral {
		return p.block(g.frame, locationFarm, playerLocked)
	}
	if g.fishingLocked() {
		return p.block(g.frame, locationFarm, playerFishing)
	}
	if g.cadencePending() || g.cadenceVisualActive() {
		return p.block(g.frame, locationFarm, playerUsingTool)
	}
	if g.inputFocusBlocked || g.building.review != nil || g.productive.open || g.shipping.open ||
		g.commands.busy || g.preview == nil || g.preview.s == nil || g.preview.s.InTown() || g.preview.s.InInterior() || !g.controls.focused {
		return p.block(g.frame, locationFarm, playerLocked)
	}
	return p.grant(g.frame, locationFarm, g.mmoKeyboardDirection())
}
func (g *mmoShell) farmInputDirection() protocol.Direction {
	actual := g.applyFarmInput(&g.player)
	// Prediction and the FSM both see the lock on the release tick.
	if g.farmNeutral && g.location() == locationFarm && g.farmMap.phase == "" &&
		g.controls.focused && !g.inputFocusBlocked && g.indoorDirection() == protocol.DirectionStop {
		g.farmNeutral = false
	}
	return actual
}

// A focus/modal interruption requires a neutral physical state before
// accepting another held direction.
func townInputEdge(d protocol.Direction, focused, blocked bool, neutral *bool) protocol.Direction {
	if !focused || blocked {
		*neutral = true
		return protocol.DirectionStop
	}
	if *neutral {
		if d == protocol.DirectionStop {
			*neutral = false
		}
		return protocol.DirectionStop
	}
	return d
}

// The transport receives actual intent, while prediction also needs the
// original physical direction. Stop on the release tick, even if that tick
// clears the latch for the next input.
func (g *mmoShell) stepTownPlayer(physical protocol.Direction, focused, blocked bool) protocol.Direction {
	if loc := g.location(); loc != locationTown {
		return g.player.block(g.frame, loc, playerLocked)
	}
	waiting := g.town.requireNeutral
	actual := townInputEdge(physical, focused, blocked, &g.town.requireNeutral)
	if waiting || g.town.requireNeutral {
		return g.player.block(g.frame, locationTown, playerLocked)
	}
	return g.player.grant(g.frame, locationTown, actual)
}

// Return whether the transport may confirm a physical release AFTER writing
// the direction. Busy, build and pending requests only send a synthetic Stop.
func (g *mmoShell) stepIndoorPlayer(physical protocol.Direction, ready, busy bool) (actual protocol.Direction, confirm bool) {
	loc := g.location()
	if !ready || busy || loc != locationIndoor {
		g.indoor.neutral = true
		return g.player.block(g.frame, loc, playerLocked), false
	}
	confirm = physical == protocol.DirectionStop
	if g.indoor.neutral {
		return g.player.block(g.frame, loc, playerLocked), confirm
	}
	return g.player.grant(g.frame, loc, physical), confirm
}

// Some Update paths consume the tick before movement (fishing, recovery,
// shop, map). Others enter a tool or change location after movement. Resolve
// these boundaries once, without writing a second packet or reading input.
func (g *mmoShell) finishPlayerTick() {
	if g.auth.AccessToken == "" {
		g.player = playerFSM{}
		return
	}
	loc := g.location()
	switch {
	case loc == locationTransition || g.recovery.active || !g.controls.focused || g.inputFocusBlocked ||
		g.helpBlocksInput() || g.farmMap.phase != "" || g.journal.ui.open:
		g.player.block(g.frame, loc, playerLocked)
	case g.fishingLocked():
		g.player.block(g.frame, loc, playerFishing)
	case loc == locationFarm && (g.cadencePending() || g.cadenceVisualActive()):
		g.player.block(g.frame, loc, playerUsingTool)
	case g.player.updatedTick != g.frame || g.player.current.location != loc:
		g.player.block(g.frame, loc, playerLocked)
	case loc == locationFarm && (g.farmNeutral || g.shipping.open || g.productive.open || g.building.review != nil || g.commands.busy):
		g.player.block(g.frame, loc, playerLocked)
	}
}
