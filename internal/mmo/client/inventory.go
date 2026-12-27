package client

import (
	"bytes"
	"encoding/json"
	"math"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// NewShipmentCommand builds an exact quantity intent, never a price,
// coin change, capacity, or client-computed economic result.
func NewShipmentCommand(revision int64, kind protocol.CommandType, item, count int) (protocol.CommandRequest, error) {
	if revision < 0 || revision == math.MaxInt64 || (kind != protocol.CommandShip && kind != protocol.CommandWithdrawShip) {
		return protocol.CommandRequest{}, ErrResponse
	}
	raw, err := json.Marshal(protocol.ItemQuantityPayload{ItemID: item, Quantity: count})
	if err != nil {
		return protocol.CommandRequest{}, ErrResponse
	}
	id, err := auth.GenerateUUID()
	if err != nil {
		return protocol.CommandRequest{}, err
	}
	q := protocol.CommandRequest{Type: kind, RequestID: id, ExpectedRevision: revision, Payload: raw}
	if _, err = protocol.DecodeCommandPayload(q); err != nil {
		return protocol.CommandRequest{}, ErrResponse
	}
	return q, nil
}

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

func validateShipmentReceipt(q protocol.CommandRequest, raw json.RawMessage) error {
	p, err := protocol.DecodeCommandPayload(q)
	intent, ok := p.(protocol.ItemQuantityPayload)
	if err != nil || !ok {
		return ErrResponse
	}
	var v shipmentReceiptV2
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), 4096, &v) != nil || v.Affected != 1 ||
		v.ItemID != intent.ItemID || v.Quantity != intent.Quantity || len(v.Inventory.Bag) != 1 {
		return ErrResponse
	}
	delta := intent.Quantity
	if q.Type == protocol.CommandWithdrawShip {
		delta = -delta
	}
	if v.Inventory.ShippingDelta != delta || v.Inventory.Bag[0] != (shipmentDelta{ItemID: intent.ItemID, Delta: -delta}) {
		return ErrResponse
	}
	return nil
}
