package desktop

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/save"
	"github.com/hajimehoshi/ebiten/v2"
)

func newHealthFixture(t *testing.T) (*Game, save.Store, *int, int) {
	t.Helper()
	st, e := save.OpenStore(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	backup := farm.New()
	backup.Day, backup.Coins = 6, 80
	old, e := save.FromFarm(backup, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = st.SaveNew(old); e != nil {
		t.Fatal(e)
	}
	s := backup
	s.Day, s.Coins = 7, 115
	v, e := save.FromFarm(s, &old)
	if e != nil {
		t.Fatal(e)
	}
	if e = st.Save(v); e != nil {
		t.Fatal(e)
	}
	uses := 0
	g := &Game{w: 960, h: 600, state: s, menu: paused, opt: Options{
		InspectHealth: st.Health,
		RestoreBackup: func(v save.BackupReview) (farm.State, string, error) {
			uses++
			r, e := st.RestoreBackup(v)
			if e != nil {
				return farm.State{}, r.Archived, e
			}
			state, e := r.Snapshot.Farm()
			return state, r.Archived, e
		},
	}}
	g.healthOpen()
	return g, st, &uses, backup.Day
}

func healthFrame(t *testing.T, g *Game, i input) {
	t.Helper()
	i.slot = -1
	if e := g.step(i); e != nil {
		t.Fatal(e)
	}
}

func healthClick(t *testing.T, g *Game, cmd healthCmd) {
	t.Helper()
	cmds := g.healthCommands()
	for n, c := range cmds {
		if c != cmd {
			continue
		}
		r := healthActionBox(g.w, n, len(cmds))
		mx, my := r.x+r.w/2, r.y+r.h/2
		healthFrame(t, g, input{click: true, mouseHold: true, mx: mx, my: my})
		healthFrame(t, g, input{release: true, mx: mx, my: my})
		return
	}
	t.Fatalf("missing visible health action %d", cmd)
}

func healthFiles(t *testing.T, st save.Store) ([]byte, []byte) {
	t.Helper()
	a, e := os.ReadFile(st.Path())
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(st.Path() + ".bak")
	if e != nil {
		t.Fatal(e)
	}
	return a, b
}

func TestSaveHealthFreshReviewAndReleasedConfirmUsingRealGoProfile(t *testing.T) {
	g, st, uses, wantDay := newHealthFixture(t)
	a, b := healthFiles(t, st)
	if g.menu != healthPanel || !g.health.readOK || !g.health.pair.CanRestore() || g.health.pair.Primary.Day != 7 ||
		g.health.pair.Backup.Day != wantDay {
		t.Fatalf("wrong initial review: %+v", g.health)
	}
	g.healthPaint()
	healthClick(t, g, healthReview)
	if !g.health.armed || g.health.focus != healthCancel || *uses != 0 {
		t.Fatal("first click must only review, safe focus")
	}
	g.healthPaint()
	healthFrame(t, g, input{padHeld: true, planPrev: true})
	g.healthPaint()
	healthFrame(t, g, input{ok: true, padHeld: true})
	primary, backup := healthFiles(t, st)
	if *uses != 0 || !bytes.Equal(primary, a) || !bytes.Equal(backup, b) {
		t.Fatal("held control replaced progress")
	}
	healthFrame(t, g, input{})
	healthFrame(t, g, input{ok: true, padHeld: true})
	if *uses != 1 || g.state.Day != wantDay || g.health.armed || g.health.archived == "" || !g.health.pair.Same {
		t.Fatalf("reviewed restoration did not refresh the session: %+v", g.health)
	}
	primary, backup = healthFiles(t, st)
	arch, e := os.ReadFile(filepath.Join(filepath.Dir(st.Path()), g.health.archived))
	if e != nil || !bytes.Equal(arch, a) || !bytes.Equal(primary, b) || !bytes.Equal(backup, b) {
		t.Fatal("previous primary or backup changed unexpectedly")
	}
	g.healthPaint()
	healthFrame(t, g, input{ok: true, padHeld: true})
	if *uses != 1 || g.menu != paused {
		t.Fatal("old confirmation repeated, or Back retained the wrong scene")
	}
}

func TestSaveHealthStaleAndViewportChangesFailClosed(t *testing.T) {
	g, st, uses, _ := newHealthFixture(t)
	g.healthPaint()
	healthClick(t, g, healthReview)
	g.healthPaint()
	g.Layout(840, 600)
	if g.health.armed {
		t.Fatal("actual Layout must clear any pending confirmation")
	}
	g.healthPaint()
	healthFrame(t, g, input{ok: true})
	if *uses != 0 || g.menu != paused {
		t.Fatal("resize compared state must no longer be confirmable")
	}
	g.healthOpen()
	g.healthPaint()
	healthClick(t, g, healthReview)
	snap, e := st.Load()
	if e != nil {
		t.Fatal(e)
	}
	snap.Coins += 20
	if e = st.Save(snap); e != nil {
		t.Fatal(e)
	}
	wantA, wantB := healthFiles(t, st)
	g.healthPaint()
	healthFrame(t, g, input{})
	healthClick(t, g, healthConfirm)
	gotA, gotB := healthFiles(t, st)
	if *uses != 1 || g.health.armed || g.health.info != "The save or backup changed. Review again." ||
		g.health.pair.Primary.Coins != snap.Coins || !bytes.Equal(wantA, gotA) || !bytes.Equal(wantB, gotB) {
		t.Fatal("stale review must show a fresh compare without changing either file")
	}
}

func TestSaveHealthDemoHasNoSaveAccessAndRecoveryOnlyCanQuit(t *testing.T) {
	g := &Game{w: 960, h: 600, state: farm.New(), opt: Options{Demo: true,
		InspectHealth: func() (save.BackupReview, error) { t.Fatal("Demo read progress"); return save.BackupReview{}, nil },
		RestoreBackup: func(save.BackupReview) (farm.State, string, error) {
			t.Fatal("Demo restored progress")
			return farm.State{}, "", nil
		},
	}}
	g.healthOpen()
	g.healthPaint()
	healthClick(t, g, healthReview)
	if g.health.readOK || g.health.armed || g.health.info == "" {
		t.Fatal("Demo must explain its read-only scope")
	}
	recovery, st, uses, _ := newHealthFixture(t)
	recovery.opt.StartHealth = true
	a, b := healthFiles(t, st)
	recovery.healthPaint()
	healthClick(t, recovery, healthReview)
	healthFrame(t, recovery, input{back: true})
	if recovery.health.armed || recovery.menu != healthPanel {
		t.Fatal("first Back cancels the review, not the app")
	}
	if e := recovery.step(input{slot: -1, back: true}); !errors.Is(e, ebiten.Termination) {
		t.Fatal("recovery must quit, not open placeholder gameplay", e)
	}
	gotA, gotB := healthFiles(t, st)
	if *uses != 0 || !bytes.Equal(a, gotA) || !bytes.Equal(b, gotB) {
		t.Fatal("cancel/quit changed a file")
	}
}

func TestSaveHealthCompactSyntheticReviewAfterLayout(t *testing.T) {
	for _, scene := range []string{"health", "health-review"} {
		g := &Game{w: 960, h: 600, state: farm.New(), opt: Options{Smoke: true, Demo: true}}
		if e := g.setupHealthSmoke(scene); e != nil {
			t.Fatal(e)
		}
		before := g.state
		g.Layout(840, 600)
		g.healthPaint()
		isReview := scene == "health-review"
		cmds := g.healthCommands()
		if g.health.armed != isReview || (len(cmds) == 2) != isReview || g.state != before {
			t.Fatal("synthetic compare and armed review must render distinct controls")
		}
		panel := healthBounds(g.w)
		for n, c := range cmds {
			r := healthActionBox(g.w, n, len(cmds))
			if r.w < 92 || !panel.contains(r.x, r.y) || !panel.contains(r.x+r.w-1, r.y+r.h-1) ||
				g.healthHit(r.x, r.y) != healthHitBase+int(c) {
				t.Fatal("health controls overlap or clip at 840")
			}
		}
	}
}

func TestSaveHealthRecoveryOnlySuccessStillExitsWithoutGameplay(t *testing.T) {
	g, _, uses, wantDay := newHealthFixture(t)
	g.opt.StartHealth = true
	g.state.RosterRevision = 41
	g.state.BarCustom = true
	g.state.ToolPin = farm.Wheat
	g.state.BarLayout = [9]int{farm.Wheat, farm.WheatSeed, farm.BerrySeed, farm.MelonSeed, farm.PumpkinSeed, farm.Fertilizer, farm.Hands, farm.Berry, farm.Melon}
	oldBar := g.state.BarLayout
	g.healthPaint()
	healthClick(t, g, healthReview)
	g.healthPaint()
	healthFrame(t, g, input{})
	healthClick(t, g, healthConfirm)
	if *uses != 1 || g.menu != healthPanel || g.state.Day != wantDay || g.state.ToolPin != 0 ||
		g.state.RosterRevision != 42 || !g.state.BarCustom || g.state.BarLayout != oldBar {
		t.Fatal("recovery must apply actual saved progress, invalidate runtime selection, preserve layout, and remain in Health")
	}
	if err := g.step(input{slot: -1, back: true}); !errors.Is(err, ebiten.Termination) {
		t.Fatal("recovery success must never route directly to a playable save session", err)
	}
}
