package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func atDusk(ready bool) *Game {
	g := testDesktop()
	g.state.Day = 1
	g.state.Clock = farm.Dusk
	g.state.Player = world.BedPos.Add(world.Vec{Y: 45})
	g.camera = g.fit(true, g.state.Player.X, g.state.Player.Y)
	if ready {
		g.state.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	}
	return g
}
func TestBedtimeOrdinaryMorningWithExactlyOnePrivateAutosave(t *testing.T) {
	g := atDusk(false)
	g.opt.Demo = false
	n := 0
	g.opt.Save = func(s farm.State) error {
		n++
		if s.Clock != 0 || s.Day != 2 {
			t.Fatal("save before rollover")
		}
		return nil
	}
	if e := g.step(input{slot: -1, interact: true}); e != nil || g.menu != playing || g.state.Day != 2 || n != 1 || !strings.Contains(g.notice, "Progress saved") {
		t.Fatal("ordinary bedtime", e, g.state.Day, n, g.notice)
	}
	_ = g.step(input{slot: -1, interact: true})
	if n != 1 || g.state.Day != 2 {
		t.Fatal("reused opening action")
	}
	h := atDusk(false)
	h.opt.Demo = false
	h.opt.Save = func(farm.State) error { return errors.New("test disk full") }
	_ = h.step(input{slot: -1, interact: true})
	if h.state.Day != 2 || !strings.Contains(growLower(h.notice), "failed") {
		t.Fatal("missing actual save failure", h.notice)
	}
	// Ordinary Demo and smoke never call a store, even if a deliberately
	// poisoned callback is supplied by a unit harness.
	d := atDusk(false)
	d.opt.Save = func(farm.State) error { t.Fatal("demo autosave"); return nil }
	_ = d.step(input{slot: -1, interact: true})
	if d.state.Day != 2 || !strings.Contains(d.notice, "Demo") {
		t.Fatal(d.notice)
	}
}
func growLower(s string) string { return strings.ToLower(s) }
func TestBedtimeFreshReceiptAndNoCrossConfirmation(t *testing.T) {
	g := atDusk(true)
	_ = g.step(input{slot: -1, interact: true})
	if g.menu != sleep {
		t.Fatal("ripe harvest should require separate review")
	}
	before := g.state
	_ = g.step(input{slot: -1, ok: true, confirm: true})
	_ = g.step(input{slot: -1})
	_ = g.step(input{slot: -1, ok: true})
	if g.state != before || g.menu != sleep {
		t.Fatal("unpainted or held/E edge confirmed")
	}
	r := g.restPaint()
	if r.Plots != 1 || r.Harvestable != 1 || r.Required == false || !reflect.DeepEqual(before, g.state) {
		t.Fatal(r)
	}
	a, b := g.restButtons()
	_ = g.step(input{slot: -1, click: true, mouseHold: true, mx: b.x + 6, my: b.y + 6})
	_ = g.step(input{slot: -1, release: true, mx: a.x + 6, my: a.y + 6})
	if g.state != before || g.menu != sleep {
		t.Fatal("crossed bedtime buttons")
	}
	_ = g.step(input{slot: -1, ok: true, click: true, mouseHold: true, mx: b.x + 6, my: b.y + 6})
	_ = g.step(input{slot: -1, release: true, mx: b.x + 6, my: b.y + 6})
	if g.state != before || g.menu != sleep {
		t.Fatal("same frame click/confirm leaked")
	}
	_ = g.step(input{slot: -1, interact: true})
	if g.state.Day != 2 || g.state.Clock != 0 || g.state.Plots[0].Growth != 1 || g.menu != playing {
		t.Fatal("verified sleep lost ripe crop")
	}
}
func TestBedtimeTerminalAndStalePointerReview(t *testing.T) {
	g := atDusk(false)
	g.state.Day = farm.LastDay
	g.opt.Demo = false
	g.opt.Save = func(farm.State) error { t.Fatal("terminal save"); return nil }
	_ = g.step(input{slot: -1, interact: true})
	r := g.restPaint()
	_ = g.step(input{slot: -1})
	_ = g.step(input{slot: -1, ok: true})
	if !r.Final || g.state.Day != farm.LastDay || g.menu != sleep {
		t.Fatal("terminal rest accepted")
	}
	_ = g.step(input{slot: -1, back: true})
	if g.menu != playing {
		t.Fatal("terminal screen stranded player")
	}
	for _, resize := range []bool{false, true} {
		g := atDusk(true)
		g.state.Player = world.BedPos.Add(world.Vec{Y: 95})
		g.camera = g.fit(true, g.state.Player.X, g.state.Player.Y)
		b := g.camera.Screen(world.BedPos)
		_ = g.step(input{slot: -1, click: true, mx: int(b.X), my: int(b.Y)})
		if g.menu != sleep || !g.bed.pointer {
			t.Fatal("actual clicked bed at 95", g.menu)
		}
		g.restPaint()
		_ = g.step(input{slot: -1})
		if resize {
			g.Layout(840, 600)
			g.restPaint()
			_ = g.step(input{slot: -1})
		}
		_ = g.step(input{slot: -1, ok: true})
		want := 2
		if resize {
			want = 1
		}
		if g.state.Day != want {
			t.Fatal("pointer history or revalidation", resize, g.state.Day)
		}
	}
}
func TestBedtimePointerVersusKeyboardBoundaries(t *testing.T) {
	for _, x := range []float64{75, 75.01, 100, 100.01} {
		for _, p := range []bool{false, true} {
			g := atDusk(false)
			g.state.Player = world.BedPos.Add(world.Vec{X: x})
			old := g.state
			ok := g.state.SleepAtBed(p)
			want := x <= 75 || (p && x <= 100)
			if ok != want || !ok && g.state != old {
				t.Fatal("bed radius", x, p, ok)
			}
		}
	}
}
