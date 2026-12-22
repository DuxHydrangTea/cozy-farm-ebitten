package desktop

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func TestRiverManualSavePersistsUnderEachPausedScreen(t *testing.T) {
	cases := []struct {
		name      string
		open      func(*riverGame)
		stillOpen func(*riverGame) bool
	}{
		{"map", func(g *riverGame) { g.mapOpen = true }, func(g *riverGame) bool { return g.mapOpen }},
		{"ledger", func(g *riverGame) { g.openFarmPanel(farmShipping, -1) }, func(g *riverGame) bool { return g.farmPanel.open }},
		{"satchel", func(g *riverGame) { g.openRiverBag() }, func(g *riverGame) bool { return g.inv.open }},
		{"seeds", func(g *riverGame) { g.openCropPicker() }, func(g *riverGame) bool { return g.cropPicker }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := r.New()
			if !s.BuySeeds(r.CropTomato, 1) {
				t.Fatal("seed purchase")
			}
			s.Economy.Bag[r.EggItem] = 2
			if !s.Ship(r.EggItem, 2) {
				t.Fatal("stage shipment")
			}
			g := &riverGame{s: s, path: filepath.Join(t.TempDir(), "river-v1.json"), moving: -1, frame: 3600, tool: r.Hoe}
			tc.open(g)
			beforeMinute, beforeFrame, beforeFocus := s.Minutes, g.frame, g.farmPanel.focus
			calls := 0
			writer := func(path string, state *r.State) error { calls++; return save.SaveRiver(path, state) }
			frame, closing, err := g.beginRiverSaveFrame(true, false, writer)
			if err != nil || closing || !tc.stillOpen(g) || g.frame != beforeFrame || s.Minutes != beforeMinute || g.farmPanel.focus != beforeFocus {
				t.Fatal("save changed paused UI or clock", err)
			}
			if err := frame.save(g, true, true, false, writer); err != nil || calls != 1 {
				t.Fatalf("coincident toolbar and autosave ran %d writes: %v", calls, err)
			}
			if g.saveNotice.text != "Đã lưu nông trại" {
				t.Fatal("no visible confirmation")
			}
			reopened, err := save.OpenRiver(g.path)
			if err != nil || reopened.BagQty(r.SeedItem(r.CropTomato)) != 1 || reopened.ShipQty(r.EggItem) != 2 || reopened.Coins != 97 {
				t.Fatal("save did not capture the pending purchase/transaction", err)
			}
			reopened.Advance(r.Day)
			if reopened.Coins != 107 || reopened.ShipmentValue() != 0 || reopened.Economy.LatestReceipt == nil {
				t.Fatal("reopened transaction did not pay once")
			}
			reopened.Advance(r.Day)
			if reopened.Coins != 107 {
				t.Fatal("duplicate payout")
			}
			for range 195 {
				g.beginRiverSaveFrame(false, false, writer)
			}
			if g.saveNotice.ticks != 0 || s.Minutes != beforeMinute || g.frame != beforeFrame || calls != 1 {
				t.Fatal("toast lifetime was tied to farm clock or repeated save")
			}
		})
	}
}

func TestRiverManualSaveCloseCoalescesAndPreviewNeverWrites(t *testing.T) {
	s := r.New()
	g := &riverGame{s: s, farmPanel: riverFarmPanel{open: true}, moving: -1}
	calls := 0
	writer := func(path string, state *r.State) error { calls++; return save.SaveRiver(path, state) }
	_, stop, err := g.beginRiverSaveFrame(true, false, writer)
	if stop || err != nil || calls != 0 || !g.farmPanel.open || !strings.Contains(g.saveNotice.text, "không lưu") {
		t.Fatal("pathless preview not isolated", err)
	}
	_, stop, err = g.beginRiverSaveFrame(true, true, writer)
	if !stop || err != e.Termination || calls != 0 {
		t.Fatal("preview exit wrote a file or did not close")
	}
	g.path = filepath.Join(t.TempDir(), "river-v1.json")
	frame, stop, err := g.beginRiverSaveFrame(true, true, writer)
	if !stop || err != e.Termination || calls != 1 {
		t.Fatal("close and F5 should perform one write", err)
	}
	if err := frame.save(g, true, true, true, writer); err != nil || calls != 1 {
		t.Fatal("second write on same frame")
	}
}

func TestRiverManualSaveFailureKeepsPausedScreen(t *testing.T) {
	g := &riverGame{s: r.New(), path: "unused-by-failure-probe", mapOpen: true}
	writer := func(string, *r.State) error { return errors.New("test disk failure") }
	_, stop, err := g.beginRiverSaveFrame(true, true, writer)
	if !stop || err != nil || !g.mapOpen || !g.saveNotice.failed || !strings.Contains(g.saveNotice.text, "test disk failure") {
		t.Fatal("failed close did not preserve paused screen and error")
	}
}

func TestRiverGuideCompletionSurvivesEmptyDawnAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river-v1.json")
	s := r.New()
	if (&riverGame{s: s}).guideCue().phase == guideDone {
		t.Fatal("old nil receipt treated as completed")
	}
	s.Economy.Bag[r.EggItem] = 2
	if !s.Ship(r.EggItem, 2) {
		t.Fatal("ship")
	}
	s.Advance(2 * r.Day)
	if s.Economy.LastPayment != 0 || s.Economy.LatestReceipt == nil || s.Coins != 110 {
		t.Fatal("wrong payout fixture")
	}
	if err := save.SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	reopened, err := save.OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	g := &riverGame{s: reopened, guideOpen: true}
	if g.guidePaid || g.guideCue().phase != guideDone || reopened.Coins != 110 {
		t.Fatal("saved receipt did not preserve completed guide")
	}
}
