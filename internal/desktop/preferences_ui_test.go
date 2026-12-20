package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/save"
	"errors"
	"github.com/hajimehoshi/ebiten/v2"
	"testing"
)

func keyPrefs(g *Game, i input) { i.slot = -1; _ = g.step(i) }
func TestSourcePreferencesLiveUndoPersistAndBack(t *testing.T) {
	g := testDesktop()
	g.opt.Demo = false
	writes := 0
	var saved save.Preferences
	g.opt.SavePrefs = func(p save.Preferences) error { writes++; saved = p; return nil }
	g.initializePrefs()
	keyPrefs(g, input{openPrefs: true})
	if g.menu != preferences {
		t.Fatal("F4")
	}
	keyPrefs(g, input{ok: true})
	keyPrefs(g, input{down: true, ok: true})
	if !g.reduced || g.overview {
		t.Fatal("nav applied a toggle")
	}
	keyPrefs(g, input{ok: true})
	keyPrefs(g, input{back: true})
	if g.menu != playing || !g.reduced || !g.overview || writes != 0 {
		t.Fatal("unsaved session edits lost")
	}
	keyPrefs(g, input{openPrefs: true})
	keyPrefs(g, input{ok: true})
	keyPrefs(g, input{bagEnd: true})
	keyPrefs(g, input{ok: true})
	if !g.reduced || !g.overview || writes != 0 {
		t.Fatal("undo did not restore entry snapshot")
	}
	keyPrefs(g, input{up: true})
	keyPrefs(g, input{ok: true})
	if writes != 1 || saved.ReducedMotion != g.reduced || !g.prefsSaved() {
		t.Fatal("explicit save")
	}
	keyPrefs(g, input{back: true})
	keyPrefs(g, input{toggleDiagnostics: true})
	keyPrefs(g, input{toggleMotion: true})
	if !g.diagnostics || g.reduced || writes != 1 {
		t.Fatal("session hotkeys must not write to disk")
	}
}
func TestProtectedDemoPreferencesAndStaleWrite(t *testing.T) {
	g := testDesktop()
	calls := 0
	g.opt.SavePrefs = func(save.Preferences) error { calls++; return save.ErrProtected }
	g.opt.Demo = true
	g.initializePrefs()
	g.openPrefs()
	g.prefsApply(5)
	if calls != 0 {
		t.Fatal("demo write")
	}
	g.opt.Demo = false
	g.opt.PrefsProtected = true
	g.prefsApply(5)
	if calls != 0 {
		t.Fatal("protected write")
	}
	g.prefsApply(2)
	if !g.highContrast {
		t.Fatal("session controls locked")
	}
	g.opt.PrefsProtected = false
	g.prefsApply(5)
	g.prefsApply(5)
	if calls != 1 || !g.opt.PrefsProtected || g.prefsSaved() {
		t.Fatal("stale options should not be retried/written")
	}
}
func TestLoadPreservesSessionHotbarAndChangesEpoch(t *testing.T) {
	g := testDesktop()
	g.opt.Demo = false
	layout := [9]int{farm.Hands, farm.WheatSeed, farm.BerrySeed, farm.MelonSeed, farm.PumpkinSeed, farm.WheatSeed, farm.Fertilizer, farm.Wheat, farm.Berry}
	g.opt.InitialPrefs = &save.Preferences{ReducedMotion: true, HighContrast: true, Overview: true, Vietnamese: true, BarCustom: true, BarLayout: layout}
	g.opt.Vietnamese = false
	g.initializePrefs()
	if g.vi || !g.reduced || !g.highContrast || !g.overview || g.state.BarLayout != layout {
		t.Fatal("explicit language or stored controls lost")
	}
	g.state.RosterRevision = 9
	g.state.ToolPin = farm.Berry
	next := farm.New()
	next.Day = 3
	g.replaceProgress(next)
	if g.state.Day != 3 || !g.state.BarCustom || g.state.BarLayout != layout || g.state.ToolPin != 0 || g.state.RosterRevision != 10 {
		t.Fatal("restore overwrote accessibility hotbar or retained pin/review")
	}
}
func TestPausePreferencesAndDeliberateQuit(t *testing.T) {
	g := testDesktop()
	g.opt.Demo = false
	calls := 0
	g.opt.Save = func(farm.State) error { calls++; return errors.New("busy") }
	keyPrefs(g, input{back: true})
	for range 4 {
		keyPrefs(g, input{down: true})
	}
	keyPrefs(g, input{ok: true})
	if g.menu != preferences {
		t.Fatal("pause keyboard access")
	}
	keyPrefs(g, input{back: true})
	if g.menu != paused || g.pauseUI.row != 4 {
		t.Fatal("return focus")
	}
	keyPrefs(g, input{down: true})
	keyPrefs(g, input{down: true})
	keyPrefs(g, input{ok: true})
	if !g.pauseUI.quit || g.pauseUI.choice != 0 || calls != 0 {
		t.Fatal("quit default stay")
	}
	keyPrefs(g, input{nav: true, planNext: true})
	e := g.step(input{slot: -1, ok: true})
	if e != nil || calls != 1 || !g.pauseUI.failed || g.pauseUI.choice != 0 {
		t.Fatal("failed save must not quit", e)
	}
	keyPrefs(g, input{down: true})
	keyPrefs(g, input{down: true})
	e = g.step(input{slot: -1, ok: true})
	if e != nil || !g.pauseUI.discard {
		t.Fatal("must arm discard")
	}
	e = g.step(input{slot: -1, ok: true})
	if !errors.Is(e, ebiten.Termination) || calls != 1 {
		t.Fatal("deliberate discard must not write", e)
	}
}
func TestTerrainCacheKeySeparatesScreenLocaleSeasonAndArea(t *testing.T) {
	g := testDesktop()
	seen := map[int]bool{}
	for a := 0; a < 2; a++ {
		for season := 0; season < 4; season++ {
			for _, vi := range []bool{false, true} {
				for _, hc := range []bool{false, true} {
					g.state.Area = a
					g.state.Day = 1 + season*7
					g.vi = vi
					g.highContrast = hc
					k := g.terrainBackdropKey()
					if seen[k] {
						t.Fatal("terrain cache alias", k)
					}
					seen[k] = true
				}
			}
		}
	}
}
