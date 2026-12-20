package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/planner"
	"cozyfarm.local/golang/internal/world"
	"testing"
)

// One uninterrupted route through normal logical keyboard edges. No direct menu openings,
// route teleports, displayed-plan assignment, or native/physical key injection.
func TestIndependentKeyboardCalendarWalkAndHousePickup(t *testing.T) {
	g := &Game{state: farm.New(), w: 960, h: 600}
	g.state.Inv[farm.WheatSeed] = 0
	for _, i := range []int{farm.WheatSeed, farm.BerrySeed, farm.Fertilizer} {
		g.state.Stash[i] = 4
	}
	original := g.state
	key := func(i input) {
		t.Helper()
		i.slot = -1
		if g.menu == planning {
			g.planPaint()
		}
		if e := g.step(i); e != nil {
			t.Fatal(e)
		}
	}
	focus := func(cmd planCmd) {
		t.Helper()
		for range 15 {
			if g.planning.focus == cmd {
				return
			}
			key(input{planNext: true})
		}
		t.Fatalf("cannot reach planner keyboard command %v", cmd)
	}
	choose := func(cmd planCmd) { t.Helper(); focus(cmd); key(input{ok: true}) }

	key(input{openCalendar: true})
	if g.menu != planning || g.planning.mode != planCalendar {
		t.Fatal("C did not open calendar")
	}
	choose(planEdit)
	choose(planPlotsPlus)
	choose(planPlotsPlus)
	choose(planFertPlus)
	key(input{down: true})
	if g.planning.row != farm.CropBerry {
		t.Fatal("Down failed to move from wheat to berry")
	}
	choose(planPlotsPlus)
	choose(planKeep)
	if g.planning.mode != planPrep || !g.planning.prep.Kept() || g.planning.prep.Plan.Plots[farm.CropWheat] != 2 || g.planning.prep.Plan.Plots[farm.CropBerry] != 1 {
		t.Fatal("draft was not preserved")
	}
	for range 3 {
		key(input{back: true})
	}
	if g.menu != playing || g.state != original {
		t.Fatal("creating a plan must not spend, plant, move, or tick the farmer")
	}
	if world.ChestNear(world.Area(g.state.Area), g.state.Player) {
		t.Fatal("fixture accidentally starts at the chest")
	}
	for frame := 0; frame < 180 && !world.ChestNear(world.Area(g.state.Area), g.state.Player); frame++ {
		key(input{dx: -1})
	}
	if g.state.Player == original.Player || !world.ChestNear(world.Area(g.state.Area), g.state.Player) {
		t.Fatal("failed to walk from normal spawn to chest")
	}
	key(input{openChest: true})
	if g.menu != chest {
		t.Fatal("B failed to open the actual farmhouse chest")
	}
	before := g.state
	key(input{openPrep: true})
	if g.menu != planning || g.planning.origin != chest {
		t.Fatal("chest could not open the retained list")
	}
	choose(planPickup)
	q := g.planning.review.Quote()
	if q.Status != planner.PickupReady || q.Kinds != 3 || q.Total != 4 || g.planning.focus != planCancel || g.state != before {
		t.Fatal("review must show exactly three lines without moving stock")
	}
	key(input{planPrev: true, confirm: true})
	if g.planning.focus != planConfirm {
		t.Fatal("left arrow could not focus confirm")
	}
	key(input{ok: true, confirm: true})
	if g.state != before {
		t.Fatal("held Enter transferred supplies")
	}
	key(input{})
	key(input{ok: true, confirm: true})
	want := before
	for item, n := range map[int]int{farm.WheatSeed: 2, farm.BerrySeed: 1, farm.Fertilizer: 1} {
		want.Inv[item] += n
		want.Stash[item] -= n
	}
	if g.state != want {
		t.Fatal("expected only the four requested inputs to move from chest to bag")
	}
	key(input{back: true})
	if g.menu != chest {
		t.Fatal("Esc should return to chest")
	}
	key(input{openPrep: true})
	if g.menu != planning {
		t.Fatal("could not reopen the retained list")
	}
	g.planPaint()
	if g.planning.shown.Status != planner.PickupNothing {
		t.Fatalf("expected nothing left to fetch; status=%d", g.planning.shown.Status)
	}
	choose(planPickup)
	if g.state != want || g.planning.review.Quote().Status == planner.PickupReady {
		t.Fatal("reopening cannot transfer twice")
	}
}
