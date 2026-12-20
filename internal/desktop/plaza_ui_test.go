package desktop

import (
	"math"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/plaza"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
)

func TestM9FestivalBoardViaRealReachAndCalendarReturn(t *testing.T) {
	g := testDesktop()
	g.state.Area = farm.Town
	g.state.Player = world.FestivalPos
	g.state.Day = 7
	g.state.Clock = 129
	g.camera = g.fit(true, g.state.Player.X, g.state.Player.Y)
	key := func(i input) {
		t.Helper()
		i.slot = -1
		if err := g.step(i); err != nil {
			t.Fatal(err)
		}
	}
	openBaseline := g.state
	key(input{interact: true})
	if g.state != openBaseline {
		t.Fatal("opening read-only world UI must not advance the clock")
	}
	if g.menu != plazaPanel || g.plaza.page != fairPage {
		t.Fatal("ordinary E at visible board did not open festival")
	}
	key(input{})
	before := g.state
	key(input{ok: true, townUI: plazaKeys{padChord: true}})
	if g.navView.guide.Pin.Place != nav.NoPin {
		t.Fatal("chord pinned")
	}
	key(input{ok: true})
	if g.navView.guide.Pin.Place != nav.Plaza || g.state != before {
		t.Fatal("pin moved player or advanced board clock")
	}
	key(input{townUI: plazaKeys{calendar: true}})
	if g.menu != planning {
		t.Fatal("festival→calendar")
	}
	key(input{back: true})
	key(input{})
	if g.menu != plazaPanel || g.state != before {
		t.Fatal("calendar back missed festival or ticked world")
	}
	key(input{back: true})
	key(input{})
	if g.menu != playing {
		t.Fatal("board won't close")
	}
	g.state.Player = town.Positions(g.state.Day, g.state.Clock)[0]
	g.camera = g.fit(true, g.state.Player.X, g.state.Player.Y)
	key(input{interact: true})
	if g.menu != neighbor {
		t.Fatal("board stole neighbor interaction", g.nearTarget())
	}
}
func TestM9BenchSingleConfirmationAndRemoteExclusion(t *testing.T) {
	g := testDesktop()
	g.state.Area = farm.Town
	g.state.Player = plaza.Bench
	g.state.Day = 7
	g.state.Clock = 113.1
	g.state.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: .1}
	g.camera = g.fit(true, g.state.Player.X, g.state.Player.Y)
	key := func(i input) {
		t.Helper()
		i.slot = -1
		if err := g.step(i); err != nil {
			t.Fatal(err)
		}
	}
	openBaseline := g.state
	key(input{interact: true})
	if g.state != openBaseline {
		t.Fatal("opening read-only world UI must not advance the clock")
	}
	if g.menu != plazaPanel || g.plaza.page != benchPage || !g.plaza.benchWait.Opens {
		t.Fatal("reachable bench should open preview")
	}
	before := g.state
	key(input{})
	r := g.plazaBox(plRest)
	g.plaza.painted = true
	key(input{click: true, mouseHold: true, mx: r.x + 2, my: r.y + 2})
	g.plazaCancelPointer()
	key(input{release: true, mx: r.x + 2, my: r.y + 2})
	if before != g.state {
		t.Fatal("stale screen pointer can rest")
	}
	g.plaza.painted = true
	key(input{click: true, ok: true, mx: r.x + 2, my: r.y + 2})
	if before != g.state {
		t.Fatal("mixed modality rests")
	}
	key(input{back: true})
	key(input{})
	if g.menu != playing {
		t.Fatal("cancel bench")
	}
	key(input{interact: true})
	key(input{})
	before = g.state
	key(input{ok: true})
	if g.menu != playing || g.state.Clock != 120 || g.state.Day != 7 || g.state.Plots[0].Growth <= before.Plots[0].Growth || g.state.Inv != before.Inv {
		t.Fatal("explicit rest should only step ordinary daylight to fair opening", g.state.Clock)
	}
	g.state.Player = world.TownStart.Add(world.Vec{Y: 110})
	key(input{interact: true})
	if g.menu != playing {
		t.Fatal("bench interaction bypassed reach")
	}
}
func TestM9MapStrollAndCornerModesNoAutoAction(t *testing.T) {
	g := testDesktop()
	key := func(i input) {
		t.Helper()
		i.slot = -1
		if err := g.step(i); err != nil {
			t.Fatal(err)
		}
	}
	key(input{openMap: true})
	key(input{})
	key(input{ok: true})
	key(input{townUI: plazaKeys{stroll: true}})
	if !g.plaza.stroll.Active(&g.navView.guide) || g.navView.guide.Pin.Place != nav.WestGate {
		t.Fatal("stroll not selected")
	}
	key(input{navMarkClear: true})
	if g.navView.guide.Pin.Place != nav.Field || g.plaza.stroll.Stop != plaza.Off {
		t.Fatal("clear should cancel tour and restore Field")
	}
	key(input{townUI: plazaKeys{corners: true}})
	if g.menu != plazaPanel || g.plaza.page != cornersPage {
		t.Fatal("corner mode")
	}
	key(input{})
	key(input{ok: true})
	if g.menu != plazaPanel || g.navView.guide.Pin.Place != nav.Field {
		t.Fatal("cannot pin undiscovered corner")
	}
	key(input{back: true})
	key(input{})
	key(input{back: true})
	key(input{})
	g.state.Area = farm.Town
	_, goal, _ := (nav.Pin{Place: nav.FountainNook}).Landmark(&g.state)
	g.state.Player = goal.Add(world.Vec{Y: 44})
	for world.Dist2(g.state.Player, goal) > 12*12 {
		v := goal.Sub(g.state.Player)
		n := math.Hypot(v.X, v.Y)
		key(input{dx: v.X / n, dy: v.Y / n})
	}
	if g.plaza.corners.Count() != 1 || g.navView.guide.Pin.Place != nav.Field {
		t.Fatal("must discover through actual movement and preserve old pin")
	}
	key(input{openMap: true})
	key(input{})
	key(input{townUI: plazaKeys{corners: true}})
	key(input{})
	key(input{ok: true})
	if g.menu != navPanel || g.navView.guide.Pin.Place != nav.FountainNook {
		t.Fatal("pinning discovered corner returns to Map")
	}
}
