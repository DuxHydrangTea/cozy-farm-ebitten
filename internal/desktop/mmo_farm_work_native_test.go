//go:build !js

package desktop

import (
	"bytes"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func (f *mmoProductionFixture) workQuote(action protocol.CommandType, recipe, batches int) mmoProductiveReview {
	f.t.Helper()
	before := f.raw()
	p, reason := mmoFarmWorkQuote(f.view(), action, recipe, batches)
	if reason != "" || !bytes.Equal(before, f.raw()) {
		f.t.Fatalf("work quote %s: %s", action, reason)
	}
	return p
}
func TestMMOFarmWorkActualGlobalActions(t *testing.T) {
	f := newMMOProductionFixture(t)
	wheat, milk := r.ProduceItem(r.CropWheat), r.MilkItem
	f.s.Economy.Bag = map[r.FarmItem]int{wheat: 400, milk: 20}
	// Exact V12 whole-lot input and output, no fabricated unit count.
	for i, want := range []struct {
		item r.FarmItem
		qty  int
	}{{r.RationItem, 3}, {r.FlourItem, 1}, {r.CheeseItem, 1}} {
		p := f.workQuote(protocol.CommandFarmProcess, i, 1)
		res := f.run(p.action, p.payload)
		if res.ItemID == nil || *res.ItemID != int(want.item) || res.Quantity != want.qty {
			t.Fatal("wrong workshop yield")
		}
	}
	if f.s.BagQty(wheat) != 200 || f.s.BagQty(milk) != 0 {
		t.Fatal("wrong workshop input")
	}
	if f.s.CutFodderStatus() != r.FodderReady {
		t.Fatal("no daily fodder in starter fixture")
	}
	p := f.workQuote(protocol.CommandCutFodder, 0, 0)
	f.run(p.action, p.payload)
	if f.s.BagQty(r.RationItem) != 6 {
		t.Fatal("wrong daily fodder")
	}
	if _, reason := mmoFarmWorkQuote(f.view(), protocol.CommandCutFodder, 0, 0); reason == "" {
		t.Fatal("repeat daily fodder preview")
	}
	order := f.s.LocalOrder()
	for _, line := range order.Lines {
		f.s.Economy.Bag[line.Item] = line.Quantity
	}
	coins := f.s.Coins
	p = f.workQuote(protocol.CommandLocalOrder, 0, 0)
	if p.payload.(protocol.LocalOrderPayload).Sequence != order.Sequence {
		t.Fatal("wrong stable order sequence")
	}
	f.run(p.action, p.payload)
	if f.s.Coins-coins != order.Reward {
		t.Fatal("wrong local order reward")
	}
	if _, reason := mmoFarmWorkQuote(f.view(), protocol.CommandLocalOrder, 0, 0); reason == "" {
		t.Fatal("repeat order preview")
	}
	f.s.Coins = 100000
	f.s.Can = 1
	old := f.s.Level
	capacity := f.s.Capacity()
	p = f.workQuote(protocol.CommandWateringUpgrade, 0, 0)
	f.run(p.action, p.payload)
	if f.s.Level != old+1 || f.s.Can != capacity+20 || f.s.Coins != 97500 {
		t.Fatal("actual watering upgrade")
	}
	f.s.Level = 4
	f.s.Can = f.s.Capacity()
	if _, reason := mmoFarmWorkQuote(f.view(), protocol.CommandWateringUpgrade, 0, 0); reason == "" {
		t.Fatal("max tier upgrade preview")
	}
}
func TestMMOFarmWorkTabPreservesShipmentAndRequiresLease(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	g.loaded.Farm.ModeCommandsBound = true
	g.shipping = mmoShippingUI{open: true, armed: true, count: 7, item: r.ProduceItem(r.CropWheat)}
	if !g.updateMMOShipping(mmoShipWorkBox.x+1, mmoShipWorkBox.y+1, true, false) || !g.shipping.work.open || g.shipping.armed {
		t.Fatal("work tab did not isolate shipment")
	}
	g.beginMMOFarmWork(protocol.CommandWateringUpgrade)
	if g.pending != nil || g.shipping.work.review != nil || len(m.requests) != 0 {
		t.Fatal("work action without authoritative stopped lease")
	}
	if !g.updateMMOShipping(mmoShipWorkBox.x+1, mmoShipWorkBox.y+1, true, false) || g.shipping.work.open || g.shipping.count != 7 || !g.shipping.open {
		t.Fatal("return to shipment lost original tab")
	}
	g.shipping.work = mmoFarmWorkUI{open: true, batches: 1}
}
