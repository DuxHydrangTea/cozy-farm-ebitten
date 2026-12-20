package desktop

import (
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/journal"
	"cozyfarm.local/golang/internal/practice"
	"cozyfarm.local/golang/internal/quests"
	"cozyfarm.local/golang/internal/save"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
)

func academyFrame(t *testing.T, g *Game, i input) {
	t.Helper()
	i.slot = -1
	if e := g.step(i); e != nil {
		t.Fatal(e)
	}
}

func academyClick(t *testing.T, g *Game, r box) {
	t.Helper()
	mx, my := r.x+r.w/2, r.y+r.h/2
	academyFrame(t, g, input{click: true, mouseHold: true, mx: mx, my: my})
	academyFrame(t, g, input{release: true, mx: mx, my: my})
}

func academyButtonFor(t *testing.T, g *Game, action int) box {
	t.Helper()
	list := g.academyCommands()
	for n, c := range list {
		if c == action {
			return academyButton(g.w, n, len(list))
		}
	}
	t.Fatalf("no visible Academy action %d among %v", action, list)
	return box{}
}

func academyDemo(t *testing.T) *Game {
	t.Helper()
	bad := func() { t.Fatal("Practice invoked a progress/configuration callback") }
	s := farm.New()
	s.Day, s.Level, s.Coins = 7, 2, 827
	s.ToolPin = farm.BerrySeed
	s.BarCustom = true
	s.BarLayout = [9]int{farm.Hands, farm.MelonSeed, farm.WheatSeed, farm.BerrySeed, farm.PumpkinSeed, farm.Fertilizer, farm.Wheat, farm.Berry, farm.Melon}
	g := &Game{w: 960, h: 600, state: s, opt: Options{
		Demo:          true,
		Save:          func(farm.State) error { bad(); return nil },
		Load:          func() (farm.State, error) { bad(); return farm.State{}, nil },
		SavePrefs:     func(save.Preferences) error { bad(); return nil },
		InspectHealth: func() (save.BackupReview, error) { bad(); return save.BackupReview{}, nil },
		RestoreBackup: func(save.BackupReview) (farm.State, string, error) { bad(); return farm.State{}, "", nil },
	}}
	return g
}

func TestPracticeDemoOnlyAndAcademyDoesNotResetOnPreview(t *testing.T) {
	g := academyDemo(t)
	before := g.state
	g.opt.Demo = false
	g.practiceOpen()
	if g.menu != playing || g.practice.active || g.state != before {
		t.Fatal("live Play may not enter or replace its farm")
	}
	// The shortcut in actual Play remains a non-practice gameplay frame.
	academyFrame(t, g, input{openPractice: true})
	if g.menu != playing || g.practice.active || g.state.Coins != before.Coins || g.state.Inv != before.Inv {
		t.Fatal("live Play was perturbed by Academy")
	}

	g = academyDemo(t)
	before = g.state
	academyClick(t, g, academyChip(g.w))
	if g.menu != practicePanel || g.practice.active || g.state != before {
		t.Fatal("mouse entry should only open the Academy")
	}
	g.practice.painted = true
	academyFrame(t, g, input{ok: true})
	if !g.practice.preview || g.practice.active || g.state != before {
		t.Fatal("first Enter previews without swapping")
	}
	g.Layout(840, 600)
	academyFrame(t, g, input{ok: true})
	if g.practice.active || g.state != before {
		t.Fatal("resize must invalidate the Start quote")
	}
	academyFrame(t, g, input{back: true})
	if g.menu != practicePanel || g.practice.preview || g.state != before {
		t.Fatal("Back closes only the preview, not current progress")
	}
	g.practice.painted = true
	academyClick(t, g, academyButtonFor(t, g, academyResume))
	if g.menu != playing || g.practice.active || g.state != before {
		t.Fatal("initial Free Play is a non-mutating Academy close")
	}
}

func TestPracticeRealFieldThroughHUDContinuesAndRestoresExactDemo(t *testing.T) {
	g := academyDemo(t)
	g.vi = true
	g.planning.draft.Focus = farm.CropBerry
	g.planning.draft.Plots[farm.CropBerry] = 2
	g.journal.epoch = 5
	stamp := journal.Probe(&g.state)
	g.state.Coins += 2
	g.journal.book.Record(stamp, &g.state, journal.Trade)
	before, book := g.state, g.journal.book
	academyFrame(t, g, input{openPractice: true, interact: true})
	academyFrame(t, g, input{ok: true})
	g.practice.painted = true
	academyFrame(t, g, input{ok: true})
	if g.menu != playing || !g.practiceRunning() || g.state.Day != 1 || g.state.SelectedItem() != farm.WheatSeed ||
		g.opt.Save != nil || g.opt.Load != nil || g.opt.SavePrefs != nil || g.opt.RestoreBackup != nil || g.opt.InspectHealth != nil {
		t.Fatal("explicit Start must launch a fresh, capability-free planting lesson")
	}
	safe := g.state
	for _, i := range []input{{save: true}, {load: true}, {openHealth: true}} {
		academyFrame(t, g, i)
		if g.state != safe || g.menu != playing {
			t.Fatal("blocked I/O chord changed the disposable state")
		}
	}
	academyFrame(t, g, input{interact: true})
	if !g.practice.progress.Planted || g.practice.progress.Done() || g.state.Inv[farm.WheatSeed] != 2 {
		t.Fatal("normal world E must actually plant the empty tile first")
	}
	// Deterministic elapsed ticks through the real update. No growth override.
	for i := 0; i < 305; i++ {
		academyFrame(t, g, input{})
	}
	pt := g.camera.Screen(g.state.PlotPos(practice.RipePlot))
	academyFrame(t, g, input{mx: int(pt.X), my: int(pt.Y), click: true})
	if !g.practice.progress.Done() || g.state.Inv[farm.Wheat] != 1 {
		t.Fatal("real adjacent harvest must complete the lesson")
	}
	learned := g.state
	academyFrame(t, g, input{openPractice: true})
	g.practice.painted = true
	academyClick(t, g, academyButtonFor(t, g, academyResume))
	if g.menu != playing || g.state != learned || !g.practice.progress.Done() {
		t.Fatal("Continue reset the active lesson")
	}
	academyFrame(t, g, input{openPractice: true})
	academyFrame(t, g, input{openPrefs: true})
	if g.menu != preferences {
		t.Fatal("Academy settings should use the ordinary options view")
	}
	g.prefsUI.row = 4
	academyFrame(t, g, input{ok: true})
	academyFrame(t, g, input{back: true})
	if g.menu != practicePanel || g.vi || g.state != learned {
		t.Fatal("session settings should return to Academy without replacing the lesson")
	}
	g.practice.painted = true
	academyClick(t, g, academyButtonFor(t, g, academyFreePlay))
	if g.menu != playing || g.practiceRunning() || g.state != before || !g.vi || g.planning.draft.Plots[farm.CropBerry] != 2 ||
		g.journal.book != book || g.journal.epoch <= 5 || g.opt.Save == nil || g.opt.Load == nil {
		t.Fatal("Free Play must restore prior Demo farm/settings/journal and discard practice events")
	}
}

func TestPracticeR23NativeNeighborAcceptReturnAndActualHandIn(t *testing.T) {
	g := academyDemo(t)
	academyFrame(t, g, input{openPractice: true})
	for i := 0; i < int(practice.Neighbors); i++ {
		academyFrame(t, g, input{down: true})
	}
	academyFrame(t, g, input{ok: true})
	g.practice.painted = true
	academyFrame(t, g, input{ok: true})
	if !g.practiceRunning() || g.practice.progress.Lesson != practice.Neighbors || g.state.Inv[farm.Wheat] != 2 {
		t.Fatal("actual sample fixture missing")
	}
	academyFrame(t, g, input{interact: true})
	if g.menu != neighbor || g.neighborIndex != town.Mira {
		t.Fatal("ordinary live reach must find Mira")
	}
	before := g.state
	if q := g.questPaint(); q.action != questAccept {
		t.Fatal("the one live sample is not offered", q)
	}
	academyFrame(t, g, input{ok: true})
	if !g.practice.progress.Accepted || g.practice.progress.Done() || g.state.Inv != before.Inv || g.state.Coins != before.Coins {
		t.Fatal("the real accept must not pre-pay or complete before returning")
	}
	academyFrame(t, g, input{back: true})
	if g.menu != playing || !g.practice.progress.Done() || g.practice.progress.Delivered {
		t.Fatal("return to town should complete required steps without a payout")
	}
	academyFrame(t, g, input{interact: true})
	if g.menu != neighbor || g.questPaint().action != questDeliver {
		t.Fatal("ordinary revisit must show real delivery")
	}
	academyFrame(t, g, input{ok: true})
	if !g.practice.progress.Delivered || g.state.Inv[farm.Wheat] != 0 || g.state.Coins != before.Coins+30 {
		t.Fatal("actual R23 turn-in must exchange the disposable goods for exact demo payment")
	}
	g.questPaint()
	academyFrame(t, g, input{ok: true})
	if g.state.Coins != before.Coins+30 || g.state.Quests[town.Mira][0].Status != quests.Complete {
		t.Fatal("same record must not pay again")
	}
}

func TestPracticeNamedSmokeScenesAndCompactHitboxes(t *testing.T) {
	for _, name := range []string{"practice", "practice-field", "practice-neighbor"} {
		g := academyDemo(t)
		g.opt.Smoke = true
		if e := g.setupPracticeSmoke(name); e != nil {
			t.Fatal(e)
		}
		g.Layout(840, 600)
		if name == "practice" && (!g.practice.preview || g.menu != practicePanel || g.practiceRunning()) {
			t.Fatal("academy smoke must preview without starting")
		}
		if name != "practice" && (!g.practiceRunning() || g.menu != playing) {
			t.Fatal("lesson smoke not running")
		}
		b := academyBounds(g.w)
		for l := practice.Lesson(0); l < practice.LessonCount; l++ {
			r := academyRows(g.w, l)
			if !b.contains(r.x, r.y) || !b.contains(r.x+r.w-1, r.y+r.h-1) || g.academyHit(r.x+1, r.y+1) != academyRow+int(l) {
				t.Fatalf("clipped compact row %d", l)
			}
		}
		if !academyPrompt(g.w).contains(g.w/2, 100) || g.opt.StartHealth {
			t.Fatal("no room for safe prompt")
		}
	}
	// Sanity check source coordinates rather than a fixture-only action API.
	s := farm.New()
	if world.Dist2(s.PlotPos(0), s.PlotPos(1)) != 16*16 {
		t.Fatal("adjacent lesson is no longer adjacent")
	}
}
