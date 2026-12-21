package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"testing"
)

func testDesktop() *Game {
	g := &Game{state: farm.New(), w: 960, h: 600, opt: Options{Demo: true}}
	g.camera = g.fit(true, g.state.Player.X, g.state.Player.Y)
	return g
}
func TestFieldInputEdgesAndHUD(t *testing.T) {
	g := testDesktop()
	g.state.Player = g.state.PlotPos(0)
	g.camera = g.fit(true, g.state.Player.X, g.state.Player.Y)
	g.step(input{slot: 1, interact: true})
	if g.state.Slot != 1 || g.state.Inv[1] != 6 {
		t.Fatal("select consumes frame")
	}
	g.step(input{slot: -1, interact: true})
	if g.state.Inv[1] != 5 || g.state.Plots[0].Crop == 0 {
		t.Fatal("E plants selected wheat")
	}
	g.step(input{slot: -1, click: true, mouseHold: true, mx: slots(960, 600)[0].x + 5, my: 548})
	if g.state.Slot != 0 {
		t.Fatal("hotbar click did not select hands")
	}
	for range 5200 {
		g.step(input{slot: -1})
	}
	if g.state.Plots[0].Growth < 1 {
		t.Fatal("elapsed daylight did not ripen wheat")
	}
	g.step(input{slot: -1, interact: true})
	if g.state.Inv[5] != 1 || g.state.Plots[0].Crop != 0 {
		t.Fatal("E harvest failed")
	}
}
func TestGuardedSleepAndPause(t *testing.T) {
	g := testDesktop()
	g.state.Player = farm.BedPos
	g.state.Clock = 480
	g.state.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1} // Real ripe crop gives the review a reason to open.
	g.step(input{slot: -1, interact: true})
	g.restPaint()
	if g.menu != sleep {
		t.Fatal("missing sleep confirmation")
	}
	g.step(input{slot: -1, nav: true, ok: true})
	if g.state.Day != 1 {
		t.Fatal("navigation also triggered confirm")
	}
	g.step(input{slot: -1, back: true, ok: true})
	if g.state.Day != 1 || g.menu != playing {
		t.Fatal("cancel has priority")
	}
	g.step(input{slot: -1, interact: true})
	g.restPaint()
	g.step(input{slot: -1})
	g.step(input{slot: -1, nav: true})
	g.step(input{slot: -1, ok: true})
	if g.state.Day != 2 || g.state.Clock != 0 {
		t.Fatal("separate confirm did not sleep")
	}
	g.step(input{slot: -1, back: true})
	g.step(input{slot: -1, dx: 1})
	if g.state.Clock != 0 || g.menu != paused {
		t.Fatal("pause changed time")
	}
}
func TestSaveAndLoadRoutes(t *testing.T) {
	g := testDesktop()
	var stored farm.State
	var saves, loads int
	g.opt.Save = func(s farm.State) error { saves++; stored = s; return nil }
	g.opt.Load = func() (farm.State, error) { loads++; return stored, nil }
	g.step(input{save: true, slot: -1, interact: true})
	if saves != 1 || stored.Inv[1] != 6 {
		t.Fatal("F5")
	}
	g.state.Coins++
	g.step(input{load: true, slot: -1})
	g.step(input{ok: true, slot: -1})
	if loads != 0 || g.state.Coins != 25 {
		t.Fatal("default canceled load")
	}
	g.step(input{load: true, slot: -1})
	g.step(input{nav: true, slot: -1})
	g.step(input{ok: true, slot: -1})
	if loads != 1 || g.state.Coins != 24 {
		t.Fatal("explicit resume")
	}
}
func TestClockHUD(t *testing.T) {
	for v, expect := range map[float64]string{0: "06:00", 480: "20:00", 600: "23:59"} {
		if timeText(v) != expect {
			t.Fatalf("%v → %s", v, timeText(v))
		}
	}
}
