package desktop

import (
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

// Exercise interfaces introduced in separate passes as one real farm loop.
// The only write is to t.TempDir when pressing the modal's save route.
func TestRiverFarmJourneySowShipSaveAndReopen(t *testing.T) {
	g := farmCheckGame()
	g.route = g.s.VisitorRoute()
	s := g.s
	s.DebugGrowth = 120
	g.tool, g.guideOpen = r.Hoe, true
	if !g.tryOpenCropPicker(true) {
		t.Fatal("G can't open from Hoe")
	}
	// Stable crop order starts with the starter wheat, as the native picker does.
	g.confirmRiverCrop(0)
	if g.tool != r.Sow || s.SelectedCrop != r.CropWheat || s.BagQty(r.SeedItem(r.CropWheat)) != 12 {
		t.Fatal("selecting a stocked starter seed was not a read-only tool change")
	}
	plot, dir := r.At(59, 94), r.At(0, 1)
	g.aim, g.dir = plot, dir
	g.applyTool(0)
	if !s.Fields[plot.ID()].Planted || s.BagQty(r.SeedItem(r.CropWheat)) != 11 {
		t.Fatal("sow did not consume exactly one seed")
	}
	g.tool = r.Pour
	g.applyTool(0)
	if s.Fields[plot.ID()].Moist != 100 {
		t.Fatal("pour did not moisten planted crop")
	}
	if err := qaGrow(s, plot, 1); err != nil {
		t.Fatal(err)
	}
	g.tool = r.Reap
	g.applyTool(0)
	crop := r.ProduceItem(r.CropWheat)
	if s.BagQty(crop) != 1 || s.Coins != 100 {
		t.Fatal("harvest must add one item and no immediate coins")
	}
	g.openFarmPanel(farmShipping, -1)
	farmClick(t, g, fShipFilter+int(shipAvailable))
	if items := g.farmGridItems(); len(items) != 1 || items[0] != crop {
		t.Fatal("Available did not show just the wheat", items)
	}
	farmClick(t, g, fCell)
	farmClick(t, g, fAct)
	farmClick(t, g, fShipFilter+int(shipQueued))
	if items := g.farmGridItems(); len(items) != 1 || items[0] != crop || s.ShipmentValue() != 6 || s.Coins != 100 {
		t.Fatal("shipment was missing, hidden or paid early", items, s.Coins)
	}
	farmClick(t, g, fClose)

	door := s.Objects[0].Door()
	s.Player, g.dir = door.Add(1, 0).Center(), r.At(-1, 0)
	if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if s.Coins != 106 || s.ShipmentValue() != 0 || s.Economy.LatestReceipt == nil || s.Economy.LatestReceipt.Total != 6 {
		t.Fatal("the first dawn did not settle exactly once", s.Coins)
	}
	s.Advance(r.Day)
	if s.Coins != 106 || s.Economy.LastPayment != 0 {
		t.Fatal("empty dawn repeated payout", s.Coins)
	}

	g.openFarmPanel(farmShipping, -1)
	farmClick(t, g, fTab+int(farmReceipt))
	clock := s.Minutes
	before := g.farmPanel
	g.path = filepath.Join(t.TempDir(), "river-v1.json")
	calls := 0
	doSave := func(path string, state *r.State) error {
		calls++
		return save.SaveRiver(path, state)
	}
	frame, closing, err := g.beginRiverSaveFrame(true, false, doSave)
	if err != nil || closing || g.farmPanel != before || s.Minutes != clock {
		t.Fatal("modal lost its focus or paused clock", err)
	}
	if err = frame.save(g, true, true, false, doSave); err != nil || calls != 1 {
		t.Fatal("duplicate writes for one frame", calls, err)
	}
	loaded, err := save.OpenRiver(g.path)
	if err != nil {
		t.Fatal(err)
	}
	check := farmCheckGame()
	check.s = loaded
	if rc := loaded.Economy.LatestReceipt; loaded.Coins != 106 || loaded.DebugGrowth != 0 ||
		rc == nil || rc.Total != 6 || len(rc.Lines) != 1 || rc.Lines[0].Item != crop || rc.Lines[0].Quantity != 1 || rc.Lines[0].UnitPrice != 6 {
		t.Fatal("reopened farm failed the journey snapshot", loaded.Coins, rc)
	}
	if got := check.guideCue(); got.phase != guideDone {
		t.Fatal("guide forgot the paid journey after reopen", got)
	}
}
