//go:build !js

package desktop

import "cozyfarm.local/golang/internal/mmo/protocol"

// These are client input decisions. A positive decision never substitutes
// for a live lease, revision, inventory check or server-side authorization.
type mmoAction uint8

const (
	actionFarmMove mmoAction = iota
	actionFarmTool
	actionFarmReview
	actionFish
	actionJournal
	actionTownJoin
	actionTownPrediction
	actionShop
	actionMarket
	actionShip
)

type mmoBlockReason uint8

const (
	inputAllowed mmoBlockReason = iota
	blockedFocus
	blockedLocation
	blockedModal
	blockedNeutral
	blockedMotion
	blockedFishing
	blockedTool
	blockedWorker
	blockedReceipt
	blockedRecovery
)

func (g *mmoShell) farmPanelsOpen() bool {
	return g.shipping.open || g.building.open || g.productive.open
}
func (g *mmoShell) tradeOpen() bool {
	return g.townShop.open || g.townMarket.open || g.townMarket.read != nil
}
func (g *mmoShell) channelPanelOpen() bool {
	return g.town.panel != nil && g.town.panel.open
}
func (g *mmoShell) toolInProgress() bool {
	return g.cadencePending() || g.cadenceVisualActive()
}
func (g *mmoShell) onFarmSnapshot() bool {
	return g.preview != nil && g.preview.s != nil && !g.preview.s.InTown() && !g.preview.s.InInterior()
}

// Re-evaluate after poll and after modal handlers. An idle GET may be
// preempted in this tick. Only the specific action being tried matters.
func (g *mmoShell) gameplayPolicy(action mmoAction) mmoBlockReason {
	if action == actionFarmMove {
		return g.farmMovePolicy()
	}
	if g.inputFocusBlocked {
		return blockedFocus
	}
	if g.pending != nil || (action != actionFarmTool && g.commands.busy) {
		return blockedWorker
	}
	if g.commands.retry != nil {
		return blockedReceipt
	}
	if g.toolInProgress() {
		return blockedTool
	}
	// Selected tools, shipments and shop operations already have an
	// input owner. They must not be blocked by their own panel.
	switch action {
	case actionFarmTool, actionShip, actionShop:
		return inputAllowed
	case actionTownJoin:
		// Can also be called from the open channel chooser.
		if g.farmNeutral {
			return blockedNeutral
		}
		if g.indoor.mode != "" || !g.onFarmSnapshot() {
			return blockedLocation
		}
		if g.fishingLocked() {
			return blockedFishing
		}
		if g.farmMap.phase != "" || g.farmPanelsOpen() {
			return blockedModal
		}
		return inputAllowed
	case actionTownPrediction:
		if g.recovery.active {
			return blockedRecovery
		}
		if g.town.focusBlocked || g.town.requireNeutral {
			return blockedNeutral
		}
	case actionFarmReview, actionJournal, actionFish, actionMarket:
		if g.refillAnomalyLocked() || g.tracker.unresolved(g.commandOwner()) {
			return blockedReceipt
		}
	default:
		return blockedLocation
	}
	if action == actionMarket {
		if g.townShop.open || g.journal.ui.open || g.shipping.open || g.building.open {
			return blockedModal
		}
		return inputAllowed
	}
	if g.indoor.mode != "" {
		return blockedLocation
	}
	if g.helpBlocksInput() || g.farmMap.phase != "" {
		return blockedModal
	}
	if action == actionFarmReview {
		if g.farmNeutral {
			return blockedNeutral
		}
		if g.townBlocksFarm() || !g.onFarmSnapshot() {
			return blockedLocation
		}
		return inputAllowed
	}
	if g.tradeOpen() || g.farmPanelsOpen() || g.channelPanelOpen() {
		return blockedModal
	}
	// Fishing and the journal revalidate their own open state separately.
	if action != actionFish && g.fishingLocked() {
		return blockedFishing
	}
	if action != actionJournal && g.journal.ui.open {
		return blockedModal
	}
	if action == actionJournal && g.journal.read != nil {
		return blockedWorker
	}
	if action == actionFish && (g.mmoMovementInputDown() || g.townDirection() != protocol.DirectionStop) {
		return blockedMotion
	}
	return inputAllowed
}

// Preserve player animation priority even when more than one guard applies.
// This is also used by the read-only refill probe and cannot release a latch.
func (g *mmoShell) farmMovePolicy() mmoBlockReason {
	switch {
	case g.location() != locationFarm:
		return blockedLocation
	case g.farmMap.phase != "":
		return blockedModal
	case g.farmNeutral:
		return blockedNeutral
	case g.fishingLocked():
		return blockedFishing
	case g.toolInProgress():
		return blockedTool
	case g.inputFocusBlocked || !g.controls.focused:
		return blockedFocus
	case g.building.review != nil || g.productive.open || g.shipping.open:
		return blockedModal
	case g.commands.busy:
		return blockedWorker
	case !g.onFarmSnapshot():
		return blockedLocation
	}
	return inputAllowed
}
