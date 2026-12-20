package desktop

import (
	"testing"

	"cozyfarm.local/golang/internal/errands"
	nav "cozyfarm.local/golang/internal/navigation"
	"cozyfarm.local/golang/internal/world"
)

func TestM8ErrandThroughAtlasAndManualDone(t *testing.T) {
	g := testDesktop()
	before := g.state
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
	if g.navView.guide.Pin.Place != nav.Field {
		t.Fatal("initial field pin missing")
	}
	key(input{errand: errandKeys{open: true}})
	key(input{})
	if !g.navView.errand.active {
		t.Fatal("T should open errand notebook from Map")
	}
	d := &g.navView.errand.plan
	key(input{down: true, ok: true})
	if d.Count != 0 || d.Focus != errands.Animals {
		t.Fatal("same-frame navigation must not add unseen row")
	}
	key(input{ok: true})
	key(input{up: true})
	key(input{ok: true})
	key(input{bagLeft: true})
	if d.Order[0] != errands.Seeds || d.Count != 2 {
		t.Fatal(d.Progress)
	}
	key(input{errand: errandKeys{done: true}, ok: true})
	if d.Next() != errands.Animals || d.Count != 2 || !d.Done[errands.Seeds] {
		t.Fatal("LB+A must mark done without removing row")
	}
	key(input{errand: errandKeys{back: true}})
	key(input{errand: errandKeys{back: true}})
	key(input{errand: errandKeys{shortest: true}})
	key(input{errand: errandKeys{speed: true}})
	for range 38 {
		key(input{})
	}
	if d.Trip(&g.state).Total.State != errands.Found || !d.Sprint || d.Back != errands.Bed || g.state != before {
		t.Fatal("notebook changed world or timings missing")
	}
	key(input{errand: errandKeys{pin: true}, navLine: true})
	if g.navView.guide.Pin.Place != nav.Animals || g.navView.guide.WalkLine {
		t.Fatal("LB+X should pin first remaining without toggling walk line")
	}
	key(input{back: true})
	key(input{})
	if g.menu != navPanel || g.navView.errand.active || g.state != before {
		t.Fatal("back should return to atlas, not world")
	}
	key(input{errand: errandKeys{open: true}})
	key(input{})
	if d.Next() != errands.Animals || d.Trip(&g.state).Total.State != errands.Found {
		t.Fatal("browsing atlas discarded itinerary")
	}
	key(input{errand: errandKeys{done: true}})
	if d.Done[errands.Seeds] {
		t.Fatal("undo mark")
	}
	prior := d.Progress
	key(input{errand: errandKeys{clear: true}})
	if !d.CanRestore() {
		t.Fatal("clear not undoable")
	}
	key(input{errand: errandKeys{clear: true}})
	if prior != d.Progress || g.state != before {
		t.Fatal("clear/restore changed progress")
	}
}
func TestM8ErrandPointerReviewAndWrongAreaGate(t *testing.T) {
	g := testDesktop()
	g.state.Player = world.FarmStart
	g.openNavigation(false)
	g.navStep(input{})
	g.navView.painted = true
	button := func(id int, press bool) {
		t.Helper()
		b := g.errandBox(id)
		g.step(input{slot: -1, mx: b.x + b.w/2, my: b.y + b.h/2, click: press, release: !press, mouseHold: press})
	}
	g.navAction(navErrands)
	g.navStep(input{})
	g.navView.painted = true
	before := g.state
	d := &g.navView.errand.plan
	button(eList, true)
	button(eList+1, false)
	if d.Count != 0 {
		t.Fatal("drag added wrong stop")
	}
	button(eList, true)
	g.navCancelPointer()
	button(eList, false)
	if d.Count != 0 {
		t.Fatal("uncertain pointer presented")
	}
	g.navView.painted = true
	button(eList+3, true)
	button(eList+3, false)
	if d.Next() != errands.Market {
		t.Fatal("matching click did not add market")
	}
	button(ePin, true)
	button(ePin, false)
	if g.navView.guide.Pin.Place != nav.Market {
		t.Fatal("clicked pin failed")
	}
	point, place, ok := g.navView.guide.Pin.Target(&g.state)
	if !ok || place != nav.EastGate || point != world.GateFarm || g.state != before {
		t.Fatal("errand pin must respect gate, never teleport")
	}
	button(eDone, true)
	button(eDone, false)
	if !d.Done[errands.Market] || d.Count != 1 {
		t.Fatal("clicked inner button should not toggle whole row")
	}
	button(eExit, true)
	button(eExit, false)
	if g.navView.errand.active || g.menu != navPanel {
		t.Fatal("exit lost atlas")
	}
}

func TestM8ErrandReturnLabelIsLegDurationNotFalseArrival(t *testing.T) {
	g := testDesktop()
	g.state.Clock = 471
	d := &g.navView.errand.plan
	d.Toggle(errands.Recipes)
	d.Toggle(errands.Market)
	d.Back = errands.Bed
	for i := 0; i < 38 && d.Pump(&g.state); i++ {
	}
	trip := d.Trip(&g.state)
	if trip.Return.State != errands.Found || trip.Total.Distance <= trip.Return.Distance {
		t.Fatal("invalid return fixture")
	}
	text := g.eReturnDuration(trip.Return)
	if text == g.eWhen(trip.Return) || text == g.eWhen(trip.Total) || text[len(text)-1] != 's' {
		t.Fatal("return start is after stops: only show duration, never wrong time of day", text)
	}
}
