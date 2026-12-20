package desktop

import (
	"cozyfarm.local/golang/internal/farm"
)

func (g *Game) initializePrefs() {
	// Hotbar is a preference, not an implicit import from the progress snapshot.
	g.state.BarCustom = false
	g.state.BarLayout = [9]int{}
	g.state.ToolPin = 0
	if !g.opt.Demo && g.opt.InitialPrefs != nil {
		q := *g.opt.InitialPrefs
		g.setPrefs(q, true)
		g.prefsUI.baseline = q
		g.prefsUI.baselineOnDisk = true
	} else {
		g.prefsUI.baseline = g.prefsNow()
	}
	g.vi = g.opt.Vietnamese
}
func (g *Game) replaceProgress(s farm.State) {
	s.BarCustom, s.BarLayout = g.state.BarCustom, g.state.BarLayout
	s.ToolPin = 0
	s.RosterRevision = g.state.RosterRevision + 1
	g.state = s
	g.navReset()
	g.plazaReset()
	g.journalReset()
	g.favor = favorsView{}
	g.planning = plannerView{}
	g.bag = bagView{}
	g.market = shopView{}
	g.questsView = questView{}
	g.activityClear()
	g.commerceClear()
	g.rehomeClear()
	g.lastNPCValid = false
	g.camera = g.fit(true, s.Player.X, s.Player.Y)
}
func (g *Game) setupPrefsSmoke(contrast bool) error {
	g.state.Player = g.state.PlotPos(0)
	g.state.Clock = 140
	if contrast {
		g.highContrast = true
		g.state.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1, Fertilized: true}
		return nil
	}
	g.openPrefs()
	g.prefsUI.row = 2
	return nil
}
