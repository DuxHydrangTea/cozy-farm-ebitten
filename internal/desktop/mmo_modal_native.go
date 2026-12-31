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
	s.pushIf(g.town.panel != nil && g.town.panel.open, modalTownPanel)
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
	if g.systemMenu.blocks() {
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
	if g.updateMMOHelp(inputReady) {
		return true
	}
	if g.updateMMOFarmMap(inputReady, time.Now()) {
		return true
	}
	if g.updateMMOFishing(inputReady, time.Now()) {
		return true
	}
	if g.advanceMMOIndoor(inputReady) {
		return true
	}
	if g.updateMMOJournal(inputReady, time.Now()) {
		return true
	}
	if g.advanceMMOTown(inputReady) {
		g.clearMMOFarmView()
		return true
	}
	return false
}

func (g *mmoShell) routeFarmPanels() bool {
	x, y := g.controls.x, g.controls.y
	click, esc := g.controls.primary().pressed, g.controls.cancel()
	return g.updateMMOProductive(x, y, click, esc) || g.updateMMOBuild(x, y, click, esc) || g.updateMMOShipping(x, y, click, esc)
}
