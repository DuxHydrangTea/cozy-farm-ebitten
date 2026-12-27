package client

import (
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
	return NewNonToolCommand(revision, kind, protocol.ItemQuantityPayload{ItemID: item, Quantity: count})
}

// NewNonToolCommand is the M2 direct route constructor for registered
// non-timed intents. Timed tools must use NewToolIntent and cadence.
func NewNonToolCommand(revision int64, kind protocol.CommandType, payload any) (protocol.CommandRequest, error) {
	if revision < 0 || revision == math.MaxInt64 || protocol.IsTimedTool(string(kind)) {
		return protocol.CommandRequest{}, ErrResponse
	}
	raw, e := json.Marshal(payload)
	if e != nil {
		return protocol.CommandRequest{}, ErrResponse
	}
	id, e := auth.GenerateUUID()
	if e != nil {
		return protocol.CommandRequest{}, e
	}
	q := protocol.CommandRequest{Type: kind, RequestID: id, ExpectedRevision: revision, Payload: raw}
	if _, e = protocol.DecodeCommandPayload(q); e != nil {
		return protocol.CommandRequest{}, ErrResponse
	}
	return q, nil
}
