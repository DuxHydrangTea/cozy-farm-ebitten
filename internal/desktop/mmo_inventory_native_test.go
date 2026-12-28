//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMOShipmentPanelNoOptimisticMutation(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	item := r.ProduceItem(r.CropWheat)
	g.preview.s.Economy.Bag[item] = 100
	g.openMMOShipping()
	g.shipping.item = item
	g.shipping.count = 40
	g.shipping.armed = true
	before, _ := json.Marshal(g.preview.s)
	if g.shipMax() != 100 {
		t.Fatalf("preview max %d", g.shipMax())
	}
	g.confirmMMOShipment()
	if g.pending == nil || !g.commands.busy || g.shipping.armed {
		t.Fatal("shipment intent not started")
	}
	raw, _ := json.Marshal(g.preview.s)
	if !bytes.Equal(before, raw) {
		t.Fatal("client applied optimistic mutation")
	}
	// Mock deliberately returns the M1 receipt instead of a shipment result:
	// the UI must not show success or permit a different transfer.
	pollCommandQA(t, g)
	if len(m.requests) != 1 || m.requests[0].Type != protocol.CommandShip || g.commands.retry == nil {
		t.Fatal("wrong intent or malformed result not held")
	}
	var p protocol.ItemQuantityPayload
	if json.Unmarshal(m.requests[0].Payload, &p) != nil || p.ItemID != int(item) || p.Quantity != 40 {
		t.Fatal("bad typed intent")
	}
	g.shipping.withdraw = true
	g.confirmMMOShipment()
	if g.pending != nil || len(m.requests) != 1 {
		t.Fatal("unknown result opened new command")
	}
}
func TestMMOShipmentAmountAndPresets(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	g.preview.s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 5
	g.openMMOShipping()
	g.shipping.item = r.ProduceItem(r.CropWheat)
	g.shipping.count = 1
	g.confirmMMOShipment()
	if g.pending != nil {
		t.Fatal("unarmed confirmation submitted")
	}
	g.shipping.count = 6
	g.shipping.armed = true
	g.confirmMMOShipment()
	if g.pending != nil || len(m.requests) != 0 {
		t.Fatal("sent exceeding quote")
	}
	if shipPresetEnabled(1, 1, 5) || shipPresetEnabled(2, 1, 5) || !shipPresetEnabled(4, 1, 5) || shipPresetEnabled(4, 5, 5) || shipPresetEnabled(3, 1, 5) {
		t.Fatal("invalid preset enablement")
	}
}
