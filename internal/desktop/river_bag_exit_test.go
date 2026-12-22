package desktop

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func driveRiverQuit(g *riverGame, in riverSaveExitInput, write riverSaveWriter) error {
	saveFirst := g.saveExit.saveBeforeExit
	return g.finishRiverSaveExit(g.stepRiverSaveExit(in), saveFirst, write)
}

func riverQuitTestGame(t *testing.T) *riverGame {
	t.Helper()
	path := filepath.Join(t.TempDir(), "river-v1.json")
	s, revision, err := save.OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	g := &riverGame{s: s, path: path, saveRevision: revision, moving: -1, frame: 3599}
	s.Advance(r.Day - 1)
	g.openRiverBag()
	t.Cleanup(func() { g.closeRiverInventory("") })
	return g
}

func TestRiverBagQuitDirectionalSaveStaysSafeAndExact(t *testing.T) {
	g := riverQuitTestGame(t)
	s := g.s
	s.Economy.Bag[r.EggItem] = 1
	if !s.Ship(r.EggItem, 1) {
		t.Fatal("stage pending egg")
	}
	for _, d := range [][2]int{{1, 0}, {1, 0}, {0, 1}} {
		g.invNavigate(d[0], d[1])
	}
	if g.inv.focus != invExit {
		t.Fatal("cannot reach Quit through regular Bag navigation", g.inv.focus)
	}
	writes := 0
	writer := func(path string, s *r.State) error { writes++; return g.writeRiverObserved(path, s) }
	preserve := func() {
		t.Helper()
		if !g.inv.open || g.inv.focus != invExit || g.frame != 3599 || s.Minutes != r.Day+359 || s.ShipQty(r.EggItem) != 1 || s.Coins != 100 {
			t.Fatal("quit prompt changed the paused farm or focus")
		}
	}
	g.invAction(g.inv.focus)
	preserve()
	if !g.saveExit.open || !g.saveExit.saveBeforeExit || g.saveExit.discard || writes != 0 {
		t.Fatal("Quit must ask first; default Stay")
	}
	if err := driveRiverQuit(g, riverSaveExitInput{right: true, confirm: true}, writer); err != nil || writes != 0 || g.saveExit.open {
		t.Fatal("same-frame Right + A closed or wrote", err)
	}
	preserve()
	if _, err := os.Stat(g.path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("cancel created a save", err)
	}
	g.invAction(g.inv.focus)
	if err := driveRiverQuit(g, riverSaveExitInput{right: true}, writer); err != nil || !g.saveExit.discard || writes != 0 {
		t.Fatal("focus should not save", err)
	}
	if err := driveRiverQuit(g, riverSaveExitInput{cancel: true}, writer); err != nil || g.saveExit.open || writes != 0 {
		t.Fatal("B should stay", err)
	}
	preserve()
	g.invAction(g.inv.focus)
	if err := driveRiverQuit(g, riverSaveExitInput{right: true}, writer); err != nil {
		t.Fatal(err)
	}
	if err := driveRiverQuit(g, riverSaveExitInput{confirm: true}, writer); err != e.Termination || writes != 1 {
		t.Fatalf("Deliberate save-and-exit: %v, %d writes", err, writes)
	}
	preserved, err := save.OpenRiver(g.path)
	if err != nil || preserved.Minutes != r.Day+359 || preserved.ShipQty(r.EggItem) != 1 || preserved.Coins != 100 {
		t.Fatal("save advanced dawn or dropped queue", err)
	}
}

func TestRiverBagQuitFailureDoesNotDiscardAndCanRetry(t *testing.T) {
	g := riverQuitTestGame(t)
	if err := g.writeRiverObserved(g.path, g.s); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(g.path)
	if err != nil {
		t.Fatal(err)
	}
	g.s.Coins += 8
	lease := filepath.Join(filepath.Dir(g.path), "."+filepath.Base(g.path)+".write.lock")
	if err := os.WriteFile(lease, nil, 0600); err != nil {
		t.Fatal(err)
	}
	writes := 0
	g.invAction(invExit)
	writer := func(path string, s *r.State) error { writes++; return g.writeRiverObserved(path, s) }
	exit := riverSaveExitInput{click: true, mx: riverSaveDiscardBox.x + 10, my: riverSaveDiscardBox.y + 10}
	if err := driveRiverQuit(g, exit, writer); err != nil || writes != 1 || !g.saveExit.open || g.saveExit.saveBeforeExit || g.saveExit.discard || g.saveExit.failure != riverSaveExitBusy || !g.inv.open {
		t.Fatal("write failure should keep the game and default to Stay", err)
	}
	unchanged, err := os.ReadFile(g.path)
	if err != nil || !bytes.Equal(raw, unchanged) {
		t.Fatal("busy save changed previous bytes", err)
	}
	if err := driveRiverQuit(g, riverSaveExitInput{confirm: true}, writer); err != nil || g.saveExit.open || writes != 1 {
		t.Fatal("default Stay must not try again or discard", err)
	}
	if err := os.Remove(lease); err != nil {
		t.Fatal(err)
	}
	g.invAction(invExit)
	if err := driveRiverQuit(g, exit, g.writeRiverObserved); err != e.Termination {
		t.Fatal("explicit same-revision retry", err)
	}
	reopened, err := save.OpenRiver(g.path)
	if err != nil || reopened.Coins != 108 {
		t.Fatal("retry failed to persist latest progress", err)
	}
}

func TestRiverBagQuitPreviewAndTransferReviewAreSafe(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1}
	g.openRiverBag()
	t.Cleanup(func() { g.closeRiverInventory("") })
	b := invBox(invExit)
	x, y := b.x+b.w/2, b.y+b.h/2
	click := func() { g.invPointer(x, y, true, true, false); g.invPointer(x, y, false, false, true) }
	g.inv.review = true
	click()
	g.invAction(invExit)
	if g.saveExit.open || g.invHit(x, y) == invExit {
		t.Fatal("Quit actionable under transfer confirmation")
	}
	g.inv.review = false
	click()
	if !g.saveExit.open || !g.saveExit.saveBeforeExit || g.inv.focus != invExit {
		t.Fatal("actual pointer quit did not ask in preview")
	}
	neverWrite := func(string, *r.State) error { t.Fatal("preview attempted to reach disk"); return nil }
	if err := driveRiverQuit(g, riverSaveExitInput{click: true, mx: riverSaveDiscardBox.x + 10, my: riverSaveDiscardBox.y + 10}, neverWrite); err != e.Termination {
		t.Fatal("explicit preview exit did not terminate", err)
	}
}

func TestRiverBagQuitStaleCanOnlyDiscardExplicitly(t *testing.T) {
	g := riverQuitTestGame(t)
	if err := g.writeRiverObserved(g.path, g.s); err != nil {
		t.Fatal(err)
	}
	newer, rev, err := save.OpenRiverObserved(g.path)
	if err != nil {
		t.Fatal(err)
	}
	newer.Coins += 9
	if err := save.SaveRiverObserved(g.path, newer, &rev); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(g.path)
	if err != nil {
		t.Fatal(err)
	}
	g.s.Coins += 3
	writes := 0
	writer := func(path string, s *r.State) error { writes++; return g.writeRiverObserved(path, s) }
	clickRight := riverSaveExitInput{click: true, mx: riverSaveDiscardBox.x + 10, my: riverSaveDiscardBox.y + 10}
	g.invAction(invExit)
	if err := driveRiverQuit(g, clickRight, writer); err != nil || writes != 1 || !g.saveExit.open || g.saveExit.saveBeforeExit || g.saveExit.discard || g.saveExit.failure != riverSaveExitConflict || !g.saveConflict {
		t.Fatal("stale save did not stop close with safe default", err)
	}
	if err := driveRiverQuit(g, clickRight, writer); err != e.Termination || writes != 1 {
		t.Fatal("explicit discard should terminate without retrying the writer", err)
	}
	if after, err := os.ReadFile(g.path); err != nil || !bytes.Equal(before, after) {
		t.Fatal("stale in-game exit overwrote latest bytes", err)
	}
}
