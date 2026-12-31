//go:build !js

package desktop

// Recompute at point of use: poll and modal handlers can change eligibility
// within one tick. An open map may validate its own lease, but must block
// prediction and background reads. A pending idle read can be preempted.
type mmoCapabilities struct{ predict, mapContext, refresh, help bool }

func (g *mmoShell) farmCapabilities() mmoCapabilities {
	unresolved := g.tracker.unresolved(g.commandOwner())
	if g.helpBlocksInput() || g.inputFocusBlocked || g.fishingLocked() ||
		g.shipping.open || g.shipping.armed || g.journal.ui.open || g.journal.read != nil ||
		g.productive.open || g.building.open || g.building.review != nil || g.building.source != nil ||
		g.building.specialSource != nil || g.refillAnomalyLocked() || g.commands.busy ||
		g.commands.retry != nil || unresolved || g.cadencePending() || g.cadenceVisualActive() {
		return mmoCapabilities{}
	}
	_, indoorUnresolved := g.indoorUnresolved()
	outside := g.indoor.mode == ""
	farm := outside && !indoorUnresolved && !g.townBlocksFarm() && g.preview != nil && g.preview.s != nil && !g.preview.s.InTown() && !g.preview.s.InInterior()
	noTrade := !g.townShop.open && !g.townMarket.open && g.townMarket.read == nil
	return mmoCapabilities{
		predict: farm && g.farmMap.phase == "" && g.farmPredictionEnabled && !g.farmNeutral && !g.recovery.active && g.pending == nil && !g.movement.opening && !g.movement.reading,
		mapContext: farm && noTrade && g.auth.AccessToken != "" && g.loaded.Profile.Account == g.auth.Account &&
			g.loaded.Profile.FarmID == g.auth.FarmID && g.loaded.Farm.FarmID == g.auth.FarmID && g.preview.cropReview == nil && g.movement.enabled && g.movement.socket != nil,
		refresh: outside && noTrade && g.farmMap.phase == "",
		help: noTrade && g.farmMap.phase == "" && g.pending == nil && !indoorUnresolved &&
			!g.indoor.build.panel.build && g.indoor.build.review == nil && (g.town.panel == nil || !g.town.panel.open),
	}
}
