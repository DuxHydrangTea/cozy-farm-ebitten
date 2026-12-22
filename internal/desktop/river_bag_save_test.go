package desktop

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

func focusBagSaveForTest(g *riverGame) {
	for _, d := range [][2]int{{0, -1}, {0, -1}, {1, 0}, {1, 0}} {
		g.invNavigate(d[0], d[1])
	}
}

func TestRiverBagDirectionalSaveUsesGuardAndPauses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river-v1.json")
	s, rev, err := save.OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	g := &riverGame{s: s, path: path, saveRevision: rev, moving: -1, frame: 3599}
	s.Advance(r.Day - 1)
	s.Economy.Bag[r.EggItem] = 1
	if !s.Ship(r.EggItem, 1) {
		t.Fatal("stage shipment")
	}
	g.openRiverBag()
	selected := g.inv.selected
	focusBagSaveForTest(g)
	if g.inv.focus != invSave {
		t.Fatalf("Bag navigation cannot reach Save: %d", g.inv.focus)
	}
	g.invAction(g.inv.focus)
	calls := 0
	write := func(path string, s *r.State) error { calls++; return g.writeRiverObserved(path, s) }
	f, closing, err := g.beginRiverSaveFrame(false, false, write)
	if err != nil || closing {
		t.Fatal(err)
	}
	if err := g.saveFromRiverBag(&f, write); err != nil || calls != 1 || !g.inv.open || g.inv.focus != invSave ||
		g.inv.selected != selected || s.Minutes != r.Day+359 || g.frame != 3599 || g.saveNotice.text != "Đã lưu nông trại" {
		t.Fatalf("save did not preserve paused state: writes %d, notice %q, error %v", calls, g.saveNotice.text, err)
	}
	f, _, _ = g.beginRiverSaveFrame(false, false, write)
	if err := g.saveFromRiverBag(&f, write); err != nil || calls != 1 {
		t.Fatal("a held A triggered another save", err)
	}
	persisted, _, err := save.OpenRiverObserved(path)
	if err != nil || persisted.Minutes != r.Day+359 || persisted.ShipQty(r.EggItem) != 1 || persisted.Coins != s.Coins {
		t.Fatal("wrong retained dawn", err)
	}

	g.invAction(g.inv.focus)
	f, closing, err = g.beginRiverSaveFrame(true, false, write)
	if err != nil || closing {
		t.Fatal(err)
	}
	if err := g.saveFromRiverBag(&f, write); err != nil || calls != 2 {
		t.Fatal("F5 and Bag Save must coalesce", err)
	}
	persisted, newerRev, err := save.OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	// A second open profile must still not be overwritten by this affordance.
	persisted.Coins += 7
	if err := save.SaveRiverObserved(path, persisted, &newerRev); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	g.invAction(g.inv.focus)
	f, _, _ = g.beginRiverSaveFrame(false, false, write)
	if err := g.saveFromRiverBag(&f, write); err != nil || calls != 3 || !g.saveConflict || !g.inv.open || g.inv.focus != invSave {
		t.Fatal("Bag save bypassed stale protection or discarded current UI", err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Fatal("stale Bag save changed on-disk bytes", err)
	}
}

func TestRiverBagMouseSaveDisabledInReviewAndPreview(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1}
	g.openRiverBag()
	b := invBox(invSave)
	x, y := b.x+b.w/2, b.y+b.h/2
	click := func() { g.invPointer(x, y, true, true, false); g.invPointer(x, y, false, false, true) }
	calls := 0
	write := func(string, *r.State) error { calls++; return nil }
	for _, name := range []string{"preview", "review", "normal"} {
		t.Run(name, func(t *testing.T) {
			g.inv.review = name == "review"
			if name != "preview" {
				g.path = filepath.Join(t.TempDir(), "dummy.json")
			}
			hit := g.invHit(x, y)
			if (hit == invSave) != (name == "normal") {
				t.Fatalf("unexpected hit: %d", hit)
			}
			click()
			if name != "normal" {
				g.invAction(invSave)
			} // Even stale focus must be gated.
			f, _, _ := g.beginRiverSaveFrame(false, false, write)
			if err := g.saveFromRiverBag(&f, write); err != nil {
				t.Fatal(err)
			}
			if name == "normal" {
				if calls != 1 || g.inv.focus != invSave || !strings.Contains(g.saveNotice.text, "Đã lưu") {
					t.Fatal("click did not save once")
				}
			} else if calls != 0 {
				t.Fatal("preview or transfer review reached writer")
			}
		})
	}
}
