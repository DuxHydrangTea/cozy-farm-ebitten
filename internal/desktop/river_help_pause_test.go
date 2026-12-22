package desktop

import (
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverHelpPausesPendingDawnAndPreservesF5(t *testing.T) {
	g := farmCheckGame()
	path := filepath.Join(t.TempDir(), "river-v1.json")
	s, rev, err := save.OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	g.s, g.path, g.saveRevision = s, path, rev
	s.Advance(r.Day - 1)
	s.Economy.Bag[r.EggItem] = 1
	if !s.Ship(r.EggItem, 1) {
		t.Fatal("could not queue fixture egg")
	}
	preDawn := s.Minutes
	g.frame, g.held, g.armedHUD, g.pressedHUD, g.mouseWorld = 3599, 23, rhAct, rhHelp, true
	if !g.riverHelpFrame(true, false) || !g.help || g.held != 0 || g.mouseWorld || g.pressedHUD != 0 || g.armedHUD != 0 {
		t.Fatal("opening help must consume the input and release uncommitted charge")
	}
	for range 240 {
		if !g.riverHelpFrame(false, false) {
			t.Fatal("help frame unexpectedly ran the world branch")
		}
	}
	if g.frame != 3599 || s.Minutes != preDawn || s.Coins != 100 || s.ShipQty(r.EggItem) != 1 {
		t.Fatal("paused minute elapsed or queued money paid")
	}
	_, closing, err := g.beginRiverSaveFrame(true, false, g.writeRiverObserved)
	if err != nil || closing || !g.help {
		t.Fatal("F5 did not save without closing Help", err)
	}
	disk, err := save.OpenRiver(path)
	if err != nil || disk.Minutes != preDawn || disk.Coins != 100 || disk.ShipQty(r.EggItem) != 1 || disk.Economy.LatestReceipt != nil {
		t.Fatal("F5 while paused must preserve exact pre-dawn snapshot", err)
	}

	if !g.riverHelpFrame(true, false) || g.help || g.frame != 3599 || s.Minutes != preDawn {
		t.Fatalf("dismiss input consumed a game tick: help %v, frame %d, minute %d", g.help, g.frame, s.Minutes)
	}
	g.advanceRiverFrame()
	if g.frame != 3600 || s.Minutes != preDawn+1 || s.Coins != 105 || s.ShipQty(r.EggItem) != 0 || s.Economy.LatestReceipt == nil {
		t.Fatal("the exact first resumed tick should settle dawn once")
	}
	auto, closing, err := g.beginRiverSaveFrame(false, false, g.writeRiverObserved)
	if closing || err != nil {
		t.Fatal(err)
	}
	if err = auto.save(g, false, g.frame%3600 == 0, false, g.writeRiverObserved); err != nil {
		t.Fatal(err)
	}
	disk, err = save.OpenRiver(path)
	if err != nil || disk.Coins != 105 || disk.Economy.LatestReceipt == nil || disk.Economy.LatestReceipt.Total != 5 {
		t.Fatal("resumed autosave did not preserve the new receipt", err)
	}
	g.build = true
	if !g.riverHelpFrame(true, false) || !g.help || !g.riverHelpFrame(false, true) || g.help || g.frame != 3600 || !g.build {
		t.Fatal("reopening and escaping Help changed the pending time")
	}
	g.advanceRiverFrame()
	if s.Coins != 105 || s.Minutes != preDawn+1 {
		t.Fatal("reopening must not settle twice")
	}
}

func TestRiverHelpKeepsAnAlreadyCommittedSwingPaused(t *testing.T) {
	g := farmCheckGame()
	q := r.At(59, 94)
	g.s.Player, g.dir, g.tool = q.Add(-1, 0).Center(), r.At(1, 0), r.Pour
	can := g.s.Can
	if err := g.stepRiver(riverInput{use: true}, 0, 0, false); err != nil || g.swing == nil {
		t.Fatal("pour must schedule an impact", err)
	}
	swing, tick := g.swing, g.swing.tick
	if !g.riverHelpFrame(true, false) || !g.help {
		t.Fatal("couldn't open Help during a committed swing")
	}
	for range 60 {
		g.riverHelpFrame(false, false)
	}
	if g.swing != swing || g.swing.tick != tick || g.s.Can != can {
		t.Fatal("paused swing spent water or advanced its impact")
	}
	if !g.riverHelpFrame(false, true) || g.help {
		t.Fatal("Escape must close only Help")
	}
	for range 7 * poseTicks {
		if err := g.stepRiver(riverInput{}, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	if g.swing != nil || g.s.Can != can-1 || g.s.Fields[q.ID()].Moist != 100 {
		t.Fatal("resumed pour must impact exactly once")
	}
}
