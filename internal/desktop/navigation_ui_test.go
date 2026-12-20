package desktop

import (
	"testing"

	"cozyfarm.local/golang/internal/farm"
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/world"
)

// Drive real desktop dispatch with discrete logical edges, not a mutation shortcut.
func TestM7MapPinChoreVisitAndActualHarvest(t *testing.T) {
	g := testDesktop()
	g.state.Player = g.state.PlotPos(0)
	g.state.Plots[0] = farm.Plot{Crop: farm.CropBerry, Growth: 1}
	before := g.state
	key := func(i input) {
		t.Helper()
		i.slot = -1
		if err := g.step(i); err != nil {
			t.Fatal(err)
		}
	}
	key(input{openMap: true})
	if g.menu != navPanel || g.navView.chores {
		t.Fatal("world M must open atlas")
	}
	key(input{})
	key(input{bagRight: true, ok: true})
	if g.navView.guide.Pin.Place != nav.NoPin || g.navView.focus != nav.Bed {
		t.Fatal("direction + confirm must select, not pin")
	}
	key(input{ok: true})
	key(input{navLine: true})
	if g.navView.guide.Pin.Place != nav.Bed || !g.navView.guide.WalkLine {
		t.Fatal("selection was not pinned")
	}
	key(input{openChores: true})
	key(input{})
	if !g.navView.chores {
		t.Fatal("map did not open board")
	}
	key(input{navHome: true})
	if g.navView.board.Plot != 0 || g.navView.guide.Mark.Target.Kind != "" {
		t.Fatal("nearest selected/marked wrong target")
	}
	key(input{navVisit: true, ok: true, interact: true})
	if g.menu != playing || g.state != before || g.navView.guide.Mark.Target.Index != 0 || g.navView.guide.Mark.Crop != farm.CropBerry || g.navView.guide.Pin.Place != nav.Bed {
		t.Fatal("visit must return to field without moving or harvesting")
	}
	key(input{})
	key(input{ok: true, interact: true})
	if g.state.Plots[0].Crop != farm.CropNone || g.state.Inv[farm.Berry] != 1 {
		t.Fatal("explicit world harvest not executed")
	}
	key(input{})
	if g.navView.guide.Mark.Target.Kind != "" || g.navView.guide.Pin.Place != nav.Bed {
		t.Fatal("only stale job mark should be cleared")
	}
}

func TestM7MouseGuardsAndCompactLayout(t *testing.T) {
	g := testDesktop()
	g.state.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: .3}
	g.openNavigation(true)
	g.navStep(input{})
	before := g.state
	tap := func(b box, press bool) {
		i := input{mx: b.x + b.w/2, my: b.y + b.h/2, click: press, mouseHold: press, release: !press, slot: -1}
		if err := g.navStep(i); err != nil {
			t.Fatal(err)
		}
	}
	for _, w := range []int{840, 960, 1440} {
		g.w = w
		frame := g.navFrame()
		for _, id := range []int{navClose, navSwitch, navApply, navVisit, navPlots + 35, navFilters + 4} {
			b := g.navBox(id)
			if !frame.contains(b.x, b.y) || !frame.contains(b.x+b.w-1, b.y+b.h-1) {
				t.Fatalf("clipped %d width %d", id, w)
			}
		}
	}
	g.navView.painted = true
	a, c := g.navBox(navApply), g.navBox(navClear)
	tap(a, true)
	tap(c, false)
	if g.navView.guide.Mark.Target.Kind != "" {
		t.Fatal("drag selected unrelated command")
	}
	tap(a, true)
	g.navCancelPointer()
	tap(a, false)
	if g.navView.guide.Mark.Target.Kind != "" {
		t.Fatal("stale pointer after resize/focus")
	}
	g.navView.painted = true
	tap(a, true)
	tap(a, false)
	if g.navView.guide.Mark.Crop != farm.CropWheat {
		t.Fatal("matching press/release should mark growing crop")
	}
	g.navAction(navSwitch)
	if g.navView.chores {
		t.Fatal("switch did not reopen atlas")
	}
	vis := g.navView.guide.Mark
	g.navView.painted = true
	_, pt, _ := (nav.Pin{Place: nav.Field}).Landmark(&g.state)
	q := miniPoint(g.navMini(world.Farm), pt)
	h := g.navHit(int(q.X), int(q.Y))
	if h != navPlaces+int(nav.Field) {
		t.Fatal("temporary flag stole map pin hit", h)
	}
	g.navAction(h)
	if g.navView.guide.Mark != vis || g.navView.guide.Pin.Place != nav.Field || g.state != before {
		t.Fatal("pointer map pin overwrote farm or temporary flag")
	}
}

func TestM7TownVisitRefusalAndRenderedFlagCoordinates(t *testing.T) {
	g := testDesktop()
	g.state.Player = g.state.PlotPos(0)
	g.state.Plots[0] = farm.Plot{Crop: farm.CropBerry, Growth: 1}
	v := &g.navView
	v.guide.Mark = nav.Marker{Target: farm.Target{Kind: "plot", Index: 0}, Crop: farm.CropBerry}
	v.flagPoint = g.state.Player
	v.flagCam = world.Camera{Zoom: 1, Target: g.state.Player, Offset: world.Vec{X: 400, Y: 300}}
	v.flagDrawn = true
	g.camera = world.Camera{Zoom: 2, Target: g.state.Player, Offset: world.Vec{X: 820, Y: 80}}
	if !g.navWorldHit(424, 261) || g.navWorldHit(400, 300) {
		t.Fatal("world click must use actual drawn flag, not live camera or crop center")
	}
	g.navCancelPointer()
	if g.navWorldHit(424, 261) {
		t.Fatal("stale mark consumes click")
	}
	g.state.Area = farm.Town
	g.openNavigation(true)
	if g.menu != playing || v.chores {
		t.Fatal("town opens farm-only board")
	}
}

func TestM7PadChordDoesNotClearAndTriggerOpensChores(t *testing.T) {
	g := testDesktop()
	g.openNavigation(false)
	g.navStep(input{})
	g.navStep(input{ok: true})
	g.navStep(input{navLine: true, navMarkClear: true})
	if !g.navView.guide.WalkLine || g.navView.guide.Pin.Place != nav.Field {
		t.Fatal("LB+X must toggle guide, not clear pin")
	}
	g.navStep(input{navField: true})
	if !g.navView.chores {
		t.Fatal("RT must expose farm chores without mouse or keyboard")
	}
}
