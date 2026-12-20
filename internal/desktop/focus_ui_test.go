package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"math"
	"reflect"
	"strings"
	"testing"
)

func focusMoveTo(t *testing.T, g *Game, p world.Vec) {
	t.Helper()
	for range 130 {
		d := p.Sub(g.state.Player)
		if math.Abs(d.X) < 1.1 && math.Abs(d.Y) < 1.1 {
			return
		}
		i := input{slot: -1}
		if math.Abs(d.X) >= 1.1 {
			i.dx = math.Copysign(1, d.X)
			i.slow = math.Abs(d.X) < 4
		} else {
			i.dy = math.Copysign(1, d.Y)
			i.slow = math.Abs(d.Y) < 4
		}
		_ = g.step(i) // digital WASD; Alt slow on the final approach
	}
	t.Fatal("ordinary move from spawn did not arrive", g.state.Player, p)
}
func TestNormalFarmWalkFocusSecondPlotSingleUse(t *testing.T) {
	g := testDesktop()
	read := g.state.Inv[farm.WheatSeed]
	_ = g.step(input{slot: 1})
	p := g.state.PlotPos(0).Add(g.state.PlotPos(1)).Scale(.5)
	// The west fence is solid. Follow the northern path, then turn into the field.
	focusMoveTo(t, g, world.Vec{X: g.state.Player.X, Y: 390})
	focusMoveTo(t, g, world.Vec{X: p.X, Y: 390})
	focusMoveTo(t, g, p)
	before := g.state
	_ = g.step(input{slot: -1, focus: focusKeys{open: true, tab: true}, interact: true})
	if g.menu != focusPanel || !reflect.DeepEqual(g.state, before) {
		t.Fatal("opening must freeze gameplay")
	}
	_ = g.step(input{slot: 7, roll: 1, bulk: true})
	if g.state.Slot != before.Slot || g.state.Clock != before.Clock {
		t.Fatal("open focus leaked hotbar or time")
	}
	// Logical paint witness, as in the real renderer. Native fixtures independently
	// exercise actual Ebitengine Draw; no physical device is claimed by this route.
	g.focusPaint()
	for j := 0; j < 4 && g.focus.selector.Last.Index != 1; j++ {
		_ = g.step(input{slot: -1, focus: focusKeys{tab: true}, interact: true})
		g.focusPaint()
	}
	if g.focus.selector.Last != (farm.Target{Kind: "plot", Index: 1}) {
		t.Fatal("could not select second reachable plot", g.focus.selector)
	}
	if g.state.Plots[0].Crop != 0 || g.state.Plots[1].Crop != 0 {
		t.Fatal("navigation planted")
	}
	_ = g.step(input{slot: -1, bulk: true, interact: true})
	if g.menu != playing || g.state.Plots[1].Crop != farm.CropWheat || g.state.Plots[0].Crop != 0 || g.state.Inv[farm.WheatSeed] != read-1 || g.state.Clock != before.Clock {
		t.Fatal("expected only displayed plot, one seed, and no day tick")
	}
	// The focus panel must not leave the ordinary hotbar or normal E dispatch captured.
	stock := g.state.Inv
	noNewCrop := func() bool { return g.state.Plots[0].Crop == farm.CropNone && g.state.Plots[1].Crop == farm.CropWheat }
	_ = g.step(input{slot: 0, interact: true})
	if g.state.Slot != 0 || g.state.Inv != stock || !noNewCrop() {
		t.Fatal("first normal slot consumed an extra action")
	}
	_ = g.step(input{slot: -1, roll: 1, interact: true})
	if g.state.Slot != 1 || g.state.Inv != stock || !noNewCrop() {
		t.Fatal("first normal wheel consumed an extra action")
	}
	focusMoveTo(t, g, g.state.PlotPos(0))
	if g.nearTarget() != (farm.Target{Kind: "plot", Index: 0}) {
		t.Fatal("normal nearest did not return to first plot", g.nearTarget())
	}
	_ = g.step(input{slot: -1, interact: true})
	if g.menu != playing || g.state.Inv[farm.WheatSeed] != read-2 || g.state.Plots[0].Crop != farm.CropWheat || g.state.Plots[1].Crop != farm.CropWheat {
		t.Fatal("ordinary E did not return to nearest first plot after Focus closed")
	}
}
func TestFocusPaintingStaleAndClickThrough(t *testing.T) {
	g := testDesktop()
	g.state.Slot = 1
	g.state.Player = g.state.PlotPos(0).Add(g.state.PlotPos(1)).Scale(.5)
	g.state.Plots[1] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	_ = g.step(input{slot: -1, focus: focusKeys{open: true}})
	_ = g.step(input{slot: -1, focus: focusKeys{tab: true}})
	_ = g.step(input{slot: -1, ok: true})
	if g.menu != focusPanel || g.state.Plots[1].Crop == 0 {
		t.Fatal("unpainted target accepted")
	}
	g.focusPaint()
	before := g.state
	x, y := int(g.state.Player.X), int(g.state.Player.Y)
	_ = g.step(input{slot: -1, mx: x, my: y, click: true})
	_ = g.step(input{slot: -1, mx: x, my: y, release: true})
	if g.menu != focusPanel || !reflect.DeepEqual(before, g.state) {
		t.Fatal("outside pointer acted on world")
	}
	u, n := g.focusButton(2), g.focusButton(1)
	_ = g.step(input{slot: -1, click: true, mouseHold: true, mx: u.x + 4, my: u.y + 4})
	_ = g.step(input{slot: -1, release: true, mx: n.x + 4, my: n.y + 4})
	if g.menu != focusPanel || !reflect.DeepEqual(before, g.state) {
		t.Fatal("cross-button pointer accepted")
	}
	_ = g.step(input{slot: -1, interact: true, focus: focusKeys{prev: true, next: true}})
	if !reflect.DeepEqual(before, g.state) {
		t.Fatal("opposed directions allowed use")
	}
	g.state.Player = world.GateFarm
	_ = g.step(input{slot: -1, ok: true})
	if g.menu != playing || g.state.Area != farm.Farm || g.state.Plots[1].Growth != 1 || !strings.Contains(strings.ToLower(g.notice), "reach") {
		t.Fatal("stale crop executed nearest or changed area")
	}
}
func TestFocusExactPenAndBlockedCropPreview(t *testing.T) {
	g := testDesktop()
	g.state.Player = g.state.PlotPos(0)
	g.state.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	g.state.Inv[farm.Wheat] = farm.InventoryLimit
	old := g.state
	s := g.focusPreview(farm.Target{Kind: "plot", Index: 0})
	if !strings.Contains(strings.ToLower(s), "bag") || !reflect.DeepEqual(old, g.state) {
		t.Fatal("blocked preview", s)
	}
	g.focusStart(false)
	g.focusPaint()
	g.Layout(840, 600)
	_ = g.step(input{slot: -1, interact: true})
	if g.menu != focusPanel || !reflect.DeepEqual(old, g.state) {
		t.Fatal("stale resize witness")
	}
	g.focusPaint()
	close := g.focusButton(3)
	_ = g.step(input{slot: -1, click: true, mouseHold: true, mx: close.x + 4, my: close.y + 4})
	_ = g.step(input{slot: -1, release: true, mx: close.x + 4, my: close.y + 4})
	if g.menu != playing {
		t.Fatal("mouse close")
	}
}

func TestFarmGatePointerReachDoesNotUseKeyboardNearest(t *testing.T) {
	for _, distance := range []float64{100, 105, 105.01} {
		g := testDesktop()
		g.state.Player = world.GateFarm.Add(world.Vec{X: -distance})
		g.camera = g.fit(true, g.state.Player.X, g.state.Player.Y)
		if g.nearTarget().Kind == "gate" {
			t.Fatal("fixture incorrectly starts inside keyboard reach")
		}
		p := g.camera.Screen(world.GateFarm)
		_ = g.step(input{slot: -1, click: true, mx: int(p.X), my: int(p.Y)})
		if got, want := g.state.Area == farm.Town, distance <= 105; got != want {
			t.Fatalf("pointer %v → %v, want %v", distance, got, want)
		}
	}
}
