package client

import (
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

type shipmentDelta struct {
	ItemID int `json:"item_id" required:"true"`
	Delta  int `json:"delta" required:"true"`
}
type shipmentInventory struct {
	Bag           []shipmentDelta `json:"bag" required:"true"`
	ShippingDelta int             `json:"shipping_delta" required:"true"`
}
type shipmentReceiptV2 struct {
	Affected  int               `json:"affected" required:"true"`
	ItemID    int               `json:"item_id" required:"true"`
	Quantity  int               `json:"quantity" required:"true"`
	Inventory shipmentInventory `json:"inventory" required:"true"`
}

func TestShipmentReceiptExactDelta(t *testing.T) {
	for _, kind := range []protocol.CommandType{protocol.CommandShip, protocol.CommandWithdrawShip} {
		q, err := NewShipmentCommand(9, kind, 32, 40)
		if err != nil {
			t.Fatal(err)
		}
		delta := 40
		if kind == protocol.CommandWithdrawShip {
			delta = -40
		}
		v := shipmentReceiptV2{Affected: 1, ItemID: 32, Quantity: 40, Inventory: shipmentInventory{Bag: []shipmentDelta{{32, -delta}}, ShippingDelta: delta}}
		raw, _ := json.Marshal(v)
		out := protocol.CommandResponse{Revision: 10, ServerTime: time.Now().UTC(), Result: raw}
		if err = validateCommandReceipt(q, out); err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{`{"affected":1,"item_id":32,"quantity":40}`, `{"affected":1,"item_id":32,"quantity":40,"inventory":{"bag":[{"item_id":32,"delta":-40}],"shipping_delta":40,"coin_delta":99}}`, `{"affected":1,"item_id":32,"quantity":40,"inventory":{"bag":[{"item_id":31,"delta":-40}],"shipping_delta":40}}`, `{"affected":1,"item_id":32,"quantity":40,"inventory":{"bag":[{"item_id":32,"delta":-40},{"item_id":32,"delta":-40}],"shipping_delta":40}}`, `{"affected":1,"item_id":32,"quantity":400,"inventory":{"bag":[{"item_id":32,"delta":-400}],"shipping_delta":400}}`} {
			out.Result = json.RawMessage(s)
			if validateCommandReceipt(q, out) == nil {
				t.Fatalf("forged %s", s)
			}
		}
	}
	if _, err := NewShipmentCommand(1, protocol.CommandShip, 31, 40); err == nil {
		t.Fatal("invalid item")
	}
	if _, err := NewShipmentCommand(1, protocol.CommandShip, 32, 0); err == nil {
		t.Fatal("zero intent")
	}
	if _, err := NewShipmentCommand(1, protocol.CommandSow, 32, 1); err == nil {
		t.Fatal("not shipment intent")
	}
}
