package desktop

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/save"
)

func TestRiverSaveConflictRequiresExplicitDiscard(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river-v1.json")
	older, oldRevision, err := save.OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	newer, newRevision, err := save.OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	newer.Coins += 7
	if err := save.SaveRiverObserved(path, newer, &newRevision); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	g := farmCheckGame()
	g.s, g.path, g.saveRevision = older, path, oldRevision
	g.s.Coins += 24
	g.openFarmPanel(farmShipping, -1)
	focus, min := g.farmPanel.focus, g.s.Minutes
	writer := g.writeRiverObserved
	_, closing, err := g.beginRiverSaveFrame(true, false, writer)
	if closing || err != nil || !g.saveConflict || g.saveExit.open || !g.farmPanel.open || g.farmPanel.focus != focus || g.s.Minutes != min {
		t.Fatalf("manual conflict disturbed current play: %v %v", closing, err)
	}

	frame, _, _ := g.beginRiverSaveFrame(false, false, writer)
	if err := frame.save(g, false, true, false, writer); err != nil || !g.saveConflict || g.saveExit.open {
		t.Fatalf("autosave conflict closed or hid session: %v", err)
	}
	closeWindow := func() {
		t.Helper()
		_, closing, err := g.beginRiverSaveFrame(false, true, writer)
		if !closing || err != nil || !g.saveExit.open || g.saveExit.discard {
			t.Fatalf("failed close did not open safe confirmation: %v %v", closing, err)
		}
	}
	closeWindow()
	if g.stepRiverSaveExit(riverSaveExitInput{right: true, confirm: true}) || g.saveExit.open || !g.saveConflict || g.farmPanel.focus != focus {
		t.Fatal("same-frame movement and confirmation must keep the window and preserve underlying focus")
	}
	closeWindow()
	if g.stepRiverSaveExit(riverSaveExitInput{click: true, mx: 3, my: 3}) || !g.saveExit.open {
		t.Fatal("click outside should not choose an exit action")
	}
	if g.stepRiverSaveExit(riverSaveExitInput{cancel: true}) || g.saveExit.open || !g.saveConflict {
		t.Fatal("cancel should return to the current farm ledger")
	}
	closeWindow()
	if g.stepRiverSaveExit(riverSaveExitInput{right: true}) || !g.saveExit.open || !g.saveExit.discard {
		t.Fatal("direction should move focus, never discard by itself")
	}
	if !g.stepRiverSaveExit(riverSaveExitInput{confirm: true}) || g.saveExit.open {
		t.Fatal("intentional confirmation did not indicate quit without saving")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, raw) {
		t.Fatalf("manual/autosave/close/discard changed newer disk bytes: %v", err)
	}
	if g.s.Coins != 124 || g.s.Minutes != min || g.farmPanel.focus != focus {
		t.Fatal("the latest disk failure changed unsaved memory")
	}
}

func TestRiverSaveExitMouseActions(t *testing.T) {
	g := farmCheckGame()
	g.saveExit = riverSaveExit{open: true}
	click := func(b box) bool {
		return g.stepRiverSaveExit(riverSaveExitInput{click: true, mx: b.x + 1, my: b.y + 1})
	}
	if click(riverSaveStayBox) || g.saveExit.open {
		t.Fatal("stay should retain this window")
	}
	g.saveExit = riverSaveExit{open: true}
	if !click(riverSaveDiscardBox) || g.saveExit.open {
		t.Fatal("only the explicit discard button should quit")
	}
}
