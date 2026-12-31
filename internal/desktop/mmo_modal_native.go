//go:build !js

package desktop

import "time"

type mmoModal uint8

const (
	modalNone mmoModal = iota
	modalHelp
	modalHelpRelease
	modalMap
	modalFishing
	modalJournal
	modalIndoorReview
	modalIndoorBuild
	modalMarket
	modalShop
	modalTownPanel
	modalCadence
	modalProductive
	modalBuilding
	modalShipping
	modalTool
	modalSystem
)

// Derive the stack from its owners. Poll can retire a panel without user
// input. Only its owner can pop it (a pending read may only be abandoned).
type mmoModalStack struct {
	layers [modalSystem]mmoModal
	n      int
}

func (s *mmoModalStack) pushIf(show bool, id mmoModal) {
	if show {
		s.layers[s.n] = id
		s.n++
	}
}
func (s mmoModalStack) top() mmoModal {
	if s.n == 0 {
		return modalNone
	}
	return s.layers[s.n-1]
}
func (g *mmoShell) modalStack() mmoModalStack {
	var s mmoModalStack
	s.pushIf(g.location() == locationFarm && g.commands.kind != "", modalTool)
	s.pushIf(g.shipping.open || g.shipping.bag.open, modalShipping)
	s.pushIf(g.building.open, modalBuilding)
	s.pushIf(g.productive.open, modalProductive)
	s.pushIf(g.cadencePending(), modalCadence)
	s.pushIf(g.channelPanelOpen(), modalTownPanel)
	s.pushIf(g.townShop.open, modalShop)
	s.pushIf(g.townMarket.open, modalMarket)
	s.pushIf(g.indoor.build.panel.build, modalIndoorBuild)
	s.pushIf(g.indoor.build.review != nil, modalIndoorReview)
	s.pushIf(g.journal.ui.open, modalJournal)
	s.pushIf(g.fishingLocked(), modalFishing)
	s.pushIf(g.farmMap.phase != "", modalMap)
	s.pushIf(g.helpUI.releaseBlocked, modalHelpRelease)
	s.pushIf(g.helpUI.open, modalHelp)
	s.pushIf(g.systemMenu.blocks(), modalSystem)
	return s
}

// Keep the original hotkey and handoff order. Recovery and network polling
// run before input routing even while a modal owns the tick.
func (g *mmoShell) routeModalInput(inputReady, recovering bool, recoveryBefore mmoAutoRecovery, now time.Time) bool {
	x, y := g.controls.x, g.controls.y
	click, esc := g.controls.primary().pressed, g.controls.cancel()
	top := g.modalStack().top()
	if top == modalSystem {
		g.updateMMOSystemMenu(inputReady, recoveryBefore)
		return true
	}
	if recovering {
		if inputReady && !g.inputFocusBlocked && g.auth.AccessToken != "" {
			if click && mmoLogoutErrorBox.contains(x, y) {
				g.openMMOSystemMenu(true)
			} else if esc {
				g.openMMOSystemMenu(false)
			}
		}
		return true
	}
	if inputReady && esc && g.auth.AccessToken != "" {
		g.handleMMOSystemEscape(now)
		return true
	}
	// An active screen owns the tick, including the edge that closes it.
	// Map export completion is independent of whether a map is open.
	if top == modalHelp || top == modalHelpRelease {
		return g.updateMMOHelp(inputReady)
	}
	if (top == modalNone || top == modalTool) && g.updateMMOHelp(inputReady) {
		return true
	}
	if g.preview != nil {
		g.preview.pollFarmJPEG()
	}
	switch top {
	case modalMap:
		return g.updateMMOFarmMap(inputReady, g.clock.input.now())
	case modalFishing:
		return g.updateMMOFishing(inputReady, g.clock.input.now())
	case modalJournal:
		return g.updateMMOJournal(inputReady, g.clock.input.now())
	case modalIndoorBuild, modalIndoorReview:
		return g.advanceMMOIndoor(inputReady)
	case modalMarket, modalShop, modalTownPanel:
		return g.routeTownInput(inputReady)
	case modalNone, modalTool, modalCadence:
		// Opening gestures retain the existing priority. The first handler
		// that opens a screen consumes the edge before movement or commands.
		if g.updateMMOFarmMap(inputReady, g.clock.input.now()) ||
			g.updateMMOFishing(inputReady, g.clock.input.now()) ||
			g.advanceMMOIndoor(inputReady) ||
			g.updateMMOJournal(inputReady, g.clock.input.now()) {
			return true
		}
	}
	// Farm panels and active tools still need movement, channel polling
	// and cadence ticks before the post-movement input stage.
	return g.routeTownInput(inputReady)
}

func (g *mmoShell) routeTownInput(ready bool) bool {
	if !g.advanceMMOTown(ready) {
		return false
	}
	g.clearMMOFarmView()
	return true
}

func (g *mmoShell) routeTradePanel() bool {
	switch g.modalStack().top() {
	case modalMarket:
		return g.updateMMOTownMarket()
	case modalShop:
		return g.updateMMOTownShop()
	}
	return false
}

func (g *mmoShell) routeChannelPanel() bool {
	f := &g.controls
	button := f.primary()
	return g.preview.stepChannelPanel(g.town.panel, channelPanelInput{
		focused: f.focused, x: f.x, y: f.y, tap: f.tap, press: button.pressed, release: button.released, held: button.held,
	})
}

func (g *mmoShell) routeFarmPanels() bool {
	x, y := g.controls.x, g.controls.y
	click, esc := g.controls.primary().pressed, g.controls.cancel()
	// Re-read the stack after movement and network transitions. An open
	// panel receives its own close edge before any fresh hotkey.
	switch g.modalStack().top() {
	case modalShipping:
		g.closeMMOProductive()
		g.closeMMOBuild()
		return g.updateMMOShipping(x, y, click, esc)
	case modalBuilding:
		g.closeMMOProductive()
		if g.updateMMOBuild(x, y, click, esc) {
			return true
		}
		return g.updateMMOShipping(x, y, click, esc)
	}
	return g.updateMMOProductive(x, y, click, esc) || g.updateMMOBuild(x, y, click, esc) || g.updateMMOShipping(x, y, click, esc)
}
