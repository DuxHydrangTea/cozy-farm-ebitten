package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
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
		if !closing || err != nil || !g.saveExit.open || g.saveExit.discard || g.saveExit.failure != riverSaveExitConflict {
			t.Fatalf("failed close did not open safe conflict confirmation: %v %v %+v", closing, err, g.saveExit)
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

func TestRiverBusyCloseKeepsFarmForRetryOrExplicitDiscard(t *testing.T) {
	for _, discard := range []bool{false, true} {
		t.Run(fmt.Sprintf("discard=%t", discard), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "river-v1.json")
			state, revision, err := save.OpenRiverObserved(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := save.SaveRiverObserved(path, state, &revision); err != nil {
				t.Fatal(err)
			}
			old, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			lease := filepath.Join(filepath.Dir(path), ".river-v1.json.write.lock")
			marker, err := os.ReadFile(lease)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			markerExists := err == nil
			if err := os.WriteFile(lease, nil, 0600); err != nil {
				t.Fatal(err)
			}
			g := farmCheckGame()
			g.s, g.path, g.saveRevision = state, path, revision
			g.s.Coins += 23
			g.openFarmPanel(farmShipping, -1)
			panel, min := g.farmPanel, g.s.Minutes
			if err := g.writeRiverObserved(path, state); !errors.Is(err, save.ErrBusy) {
				t.Fatalf("native lease did not fail with ErrBusy: %v", err)
			}
			calls := 0
			writer := func(path string, state *r.State) error {
				calls++
				return g.writeRiverObserved(path, state)
			}
			checkPreserved := func() {
				t.Helper()
				after, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(after, old) || g.s.Minutes != min ||
					!g.farmPanel.open || g.farmPanel.focus != panel.focus || g.saveRevision != revision || g.saveConflict {
					t.Fatal("failed save changed disk/revision, clock, panel or stale advisory", err)
				}
			}
			_, closing, err := g.beginRiverSaveFrame(true, false, writer)
			if closing || err != nil || g.saveExit.open || !g.saveNotice.failed {
				t.Fatal("busy F5 must report failure without an exit modal", err)
			}
			frame, _, _ := g.beginRiverSaveFrame(false, false, writer)
			if err := frame.save(g, false, true, false, writer); err != nil || g.saveExit.open {
				t.Fatal("busy autosave must not interrupt with an exit modal", err)
			}
			closeBusy := func() {
				t.Helper()
				_, closing, err := g.beginRiverSaveFrame(true, true, writer)
				if !closing || err != nil || !g.saveExit.open || g.saveExit.discard || g.saveExit.failure != riverSaveExitBusy {
					t.Fatalf("busy close did not show safe persistent reason: %+v %v", g.saveExit, err)
				}
				checkPreserved()
			}
			closeBusy()
			if calls != 3 {
				t.Fatal("F5 and close in one frame must coalesce to one write", calls)
			}
			g.saveNotice = riverSaveNotice{} // Close copy must not depend on the toast.
			_, reason, _ := g.saveExit.failure.labels()
			if reason != "Bản lưu đang bận, chưa ghi được." {
				t.Fatal("busy reason disappeared")
			}
			if discard {
				if g.stepRiverSaveExit(riverSaveExitInput{right: true, confirm: true}) || g.saveExit.open {
					t.Fatal("same-frame Right and confirm must stay")
				}
				closeBusy()
				g.stepRiverSaveExit(riverSaveExitInput{right: true})
				if g.stepRiverSaveExit(riverSaveExitInput{left: true, confirm: true}) || g.saveExit.open {
					t.Fatal("moving back to Stay while confirming must never discard")
				}
				closeBusy()
				if g.stepRiverSaveExit(riverSaveExitInput{right: true}) ||
					!g.stepRiverSaveExit(riverSaveExitInput{confirm: true}) {
					t.Fatal("only explicit discard focus and subsequent confirm exit")
				}
				if calls != 5 {
					t.Fatal("selecting stay/discard must not invoke the writer", calls)
				}
				checkPreserved()
				return
			}
			if g.stepRiverSaveExit(riverSaveExitInput{cancel: true}) || g.saveExit.open {
				t.Fatal("Esc should stay in the current farm")
			}
			checkPreserved()
			if markerExists {
				err = os.WriteFile(lease, marker, 0600)
			} else {
				err = os.Remove(lease)
			}
			if err != nil {
				t.Fatal(err)
			}
			if calls != 3 {
				t.Fatal("staying must not invoke the writer", calls)
			}
			_, closing, err = g.beginRiverSaveFrame(false, true, writer)
			if !closing || err != e.Termination || g.saveExit.open || calls != 4 || g.saveRevision == revision {
				t.Fatalf("ordinary close must succeed with the same revision after busy clears: %v %v", closing, err)
			}
			latest, err := save.OpenRiver(path)
			if err != nil || latest.Coins != state.Coins {
				t.Fatal("retry failed to write the retained farm once", err)
			}
		})
	}
}

func TestRiverCloseFailureShowsSafeNonConflictReason(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want riverSaveExitFailure
	}{
		{"disk", &os.PathError{Op: "write", Path: "personal-path", Err: errors.New("io failure")}, riverSaveExitGeneral},
		{"permission", &os.PathError{Op: "write", Path: "personal-path", Err: fs.ErrPermission}, riverSaveExitPermission},
		{"protected", fmt.Errorf("personal-path: %w", save.ErrProtected), riverSaveExitProtected},
		{"conflict takes precedence", errors.Join(save.ErrRiverSaveConflict, save.ErrProtected), riverSaveExitConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := farmCheckGame()
			g.path = "only passed to test callback"
			_, closing, err := g.beginRiverSaveFrame(false, true, func(string, *r.State) error { return tc.err })
			if !closing || err != nil || !g.saveExit.open || g.saveExit.discard || g.saveExit.failure != tc.want ||
				g.saveConflict != (tc.want == riverSaveExitConflict) {
				t.Fatalf("wrong close policy: %+v %v", g.saveExit, err)
			}
			title, reason, help := g.saveExit.failure.labels()
			if title == "" || reason == "" || help == "" {
				t.Fatal("close policy needs persistent title, reason and next step")
			}
		})
	}
}
