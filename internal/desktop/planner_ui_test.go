package desktop

import (
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/planner"
	"cozyfarm.local/golang/internal/world"
)

func plannerFrame(t *testing.T, g *Game, i input) {
	t.Helper()
	i.slot = -1
	if err := g.step(i); err != nil {
		t.Fatal(err)
	}
}

func plannerFind(t *testing.T, g *Game, cmd planCmd) box {
	t.Helper()
	list := g.planCommands()
	for n, c := range list {
		if c == cmd {
			return planCmdBox(g.w, n, len(list))
		}
	}
	t.Fatalf("command %v not visible in planner %v", cmd, g.planning.mode)
	return box{}
}

func plannerClick(t *testing.T, g *Game, b box) {
	t.Helper()
	x, y := b.x+b.w/2, b.y+b.h/2
	plannerFrame(t, g, input{click: true, mouseHold: true, mx: x, my: y})
	plannerFrame(t, g, input{release: true, mx: x, my: y})
}

func TestPlannerCalendarDraftKeepAndSessionOnlyProgress(t *testing.T) {
	saves, loads := 0, 0
	g := &Game{state: farm.New(), w: 840, h: 600, opt: Options{
		Save: func(_ farm.State) error { saves++; return nil },
		Load: func() (farm.State, error) { loads++; return farm.New(), nil },
	}}
	g.state.Player = world.ChestPos // no chest authority from Calendar
	before := g.state
	plannerFrame(t, g, input{openCalendar: true, ok: true})
	if g.menu != planning || g.planning.mode != planCalendar {
		t.Fatal("gameplay shortcut opens Calendar only")
	}
	g.planPaint()
	plannerFrame(t, g, input{ok: true})
	if g.planning.mode != planDraft || g.planning.draft.Plots[farm.CropWheat] != 0 {
		t.Fatal("review opens a draft, not a plant action")
	}
	g.planPaint()
	plannerClick(t, g, plannerFind(t, g, planPlotsPlus))
	g.planPaint()
	plannerClick(t, g, plannerFind(t, g, planFertPlus))
	g.planPaint()
	plannerClick(t, g, plannerFind(t, g, planKeep))
	if g.planning.mode != planPrep || g.planning.prep.Day != g.state.Day ||
		g.planning.prep.Plan.Amended[farm.CropWheat] != 1 {
		t.Fatalf("kept plan: %+v", g.planning.prep)
	}
	g.planPaint()
	if g.planning.shown.Status != planner.PickupUnavailable {
		t.Fatal("Calendar cannot use the chest even at the exact point")
	}
	plannerClick(t, g, plannerFind(t, g, planCarePlus))
	if g.planning.prep.DoneAmended[farm.CropWheat] != 1 {
		t.Fatal("explicit checkmark is missing")
	}
	plannerFrame(t, g, input{save: true, load: true})
	plannerFrame(t, g, input{back: true})
	if g.planning.mode != planDraft {
		t.Fatal("Prep returns to its Draft")
	}
	plannerFrame(t, g, input{back: true})
	if g.planning.mode != planCalendar {
		t.Fatal("Draft returns to Calendar")
	}
	g.planPaint()
	plannerClick(t, g, plannerFind(t, g, planKept))
	if g.planning.mode != planPrep || g.planning.prep.DoneAmended[farm.CropWheat] != 1 {
		t.Fatal("reopen retains the kept checklist for this session")
	}
	if g.state != before || saves != 0 || loads != 0 {
		t.Fatal("view/edit/keep/mark must not plant, transfer, save, load or tick")
	}
}

func TestPlannerChestPickupRequiresSeparateReviewedReleasedConfirmation(t *testing.T) {
	g := &Game{state: farm.New(), w: 960, h: 600, opt: Options{Smoke: true}}
	if err := g.setupPlanningSmoke("prep"); err != nil {
		t.Fatal(err)
	}
	plannerFrame(t, g, input{back: true})
	plannerFrame(t, g, input{openPrep: true})
	if g.menu != planning || g.planning.origin != chest {
		t.Fatal("actual Chest action must open the kept list")
	}
	before := g.state
	g.planPaint()
	plannerClick(t, g, plannerFind(t, g, planPickup))
	if q := g.planning.review.Quote(); q.Status != planner.PickupReady || q.Total != 5 || q.Kinds != 3 ||
		g.planning.focus != planCancel || g.state != before {
		t.Fatalf("first gesture only reviews exact supplies: %+v", q)
	}
	g.planPaint()
	plannerFrame(t, g, input{planPrev: true, padHeld: true})
	if g.planning.focus != planConfirm {
		t.Fatal("keyboard/pad review can focus confirm")
	}
	plannerFrame(t, g, input{ok: true, padHeld: true})
	if g.state != before || g.planning.review.Quote().Status != planner.PickupReady {
		t.Fatal("held input must not commit")
	}
	g.planPaint()
	plannerFrame(t, g, input{})
	plannerFrame(t, g, input{ok: true, padHeld: true})
	want := before
	for item, n := range map[int]int{farm.WheatSeed: 2, farm.BerrySeed: 1, farm.Fertilizer: 2} {
		want.Inv[item] += n
		want.Stash[item] -= n
	}
	if g.state != want || g.planning.review.Quote().Status != planner.PickupUnavailable {
		t.Fatal("one exact, atomic, single transfer")
	}
	g.planPaint()
	plannerFrame(t, g, input{ok: true})
	if g.state != want {
		t.Fatal("no repeated withdrawal")
	}
	plannerFrame(t, g, input{back: true})
	if g.menu != chest {
		t.Fatalf("nested close must return to actual Chest, got %v", g.menu)
	}
}

func TestPlannerStaleReceiptAndFocusCancelDoNotMoveStock(t *testing.T) {
	g := &Game{state: farm.New(), w: 840, h: 600, opt: Options{Smoke: true}}
	if err := g.setupPlanningSmoke("pickup"); err != nil {
		t.Fatal(err)
	}
	g.planPaint()
	if g.planning.review.Quote().Status != planner.PickupReady {
		t.Fatal("smoke starts armed, not confirmed")
	}
	b := plannerFind(t, g, planConfirm)
	g.state.Stash[farm.Fertilizer]++
	before := g.state
	plannerFrame(t, g, input{})
	plannerClick(t, g, b)
	if g.state != before || g.planning.review.Quote().Status != planner.PickupUnavailable ||
		g.planning.result != "The plan changed. Review it again." {
		t.Fatal("stale displayed transfer did not fail closed")
	}
	g.planPaint()
	plannerClick(t, g, plannerFind(t, g, planPickup))
	if g.planning.review.Quote().Status != planner.PickupReady {
		t.Fatal("could not re-review")
	}
	g.planPaint()
	b = plannerFind(t, g, planConfirm)
	x, y := b.x+b.w/2, b.y+b.h/2
	plannerFrame(t, g, input{})
	plannerFrame(t, g, input{click: true, mouseHold: true, mx: x, my: y})
	g.planClear() // also invoked by real focus/locale/viewport handling
	plannerFrame(t, g, input{release: true, mx: x, my: y})
	if g.state != before || g.pressedButton != 0 || g.planning.review.Quote().Status != planner.PickupUnavailable {
		t.Fatal("focus/layout change must cancel the quote and pending click")
	}
}

func TestPlannerControlsStayWithinCompactViewport(t *testing.T) {
	for _, w := range []int{840, 960, 1440} {
		g := &Game{state: farm.New(), w: w, h: 600}
		for _, mode := range []planStage{planCalendar, planDraft, planPrep} {
			g.planning.mode = mode
			b, list := planBox(w), g.planCommands()
			for n, c := range list {
				r := planCmdBox(w, n, len(list))
				if r.w < 72 || !b.contains(r.x, r.y) || !b.contains(r.x+r.w-1, r.y+r.h-1) || g.planHit(r.x, r.y) != planHitCmd+int(c) {
					t.Fatalf("width %d / mode %v: bad command hit target %+v", w, mode, r)
				}
			}
			r := planRowBox(w, planner.CropCount-1)
			if !b.contains(r.x, r.y) || !b.contains(r.x+r.w-1, r.y+r.h-1) {
				t.Fatal("last row outside panel")
			}
		}
	}
}

func TestPlannerSmokePickupKeepsASeparateReviewAfterFirstLayout(t *testing.T) {
	for _, scene := range []string{"prep", "pickup"} {
		g := &Game{state: farm.New(), w: 960, h: 600, opt: Options{Smoke: true}}
		if err := g.setupPlanningSmoke(scene); err != nil {
			t.Fatal(err)
		}
		before := g.state
		if w, _ := g.Layout(840, 600); w != 840 {
			t.Fatal("fixture requires a fresh compact Layout")
		}
		g.planPaint()
		commands := g.planCommands()
		isReview := g.planning.review.Quote().Status == planner.PickupReady
		if scene == "pickup" && (!isReview || len(commands) != 2 || commands[0] != planConfirm || commands[1] != planCancel) {
			t.Fatalf("pickup capture must display separate review and confirmation: %v", commands)
		}
		if scene == "prep" && (isReview || len(commands) == 2) {
			t.Fatalf("standard prep must not display confirmation: %v", commands)
		}
		if g.state != before {
			t.Fatalf("%s smoke paint must not transfer or change farm state", scene)
		}
	}
}
