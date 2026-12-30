package client

import (
	"bytes"
	"context"
	"cozyfarm.local/golang/internal/mmo/auth"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"errors"
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

// The transport will route these separately from direct M1 commands. No
// client clock, charge level, pose, quantity or result is added to Intent.
type CadenceOperation string

const (
	CadenceArm     CadenceOperation = "arm"
	CadenceRelease CadenceOperation = "release"
	CadenceStatus  CadenceOperation = "status"
	CadenceCancel  CadenceOperation = "cancel"
)

// This context is local correlation, NOT additional authority. The transport
// authenticates the actual connection; never serialize Connection or identity
// as a client-supplied gameplay position/owner. Generation is only an echo.
type CadenceLease struct {
	AccountID, FarmID      string
	Connection, Generation uint64
}

func (l CadenceLease) sameOwner(o CadenceLease) bool {
	return l.AccountID != "" && l.FarmID != "" && l.AccountID == o.AccountID && l.FarmID == o.FarmID
}

type CadencePhase string

const (
	CadenceIdle        CadencePhase = "idle"
	CadenceArming      CadencePhase = "arming"
	CadenceArmed       CadencePhase = "armed"
	CadenceReleasing   CadencePhase = "releasing"
	CadenceScheduled   CadencePhase = "scheduled"
	CadenceCancelling  CadencePhase = "cancelling"
	CadenceUnresolved  CadencePhase = "unresolved"
	CadenceReconciling CadencePhase = "reconciling"
	CadenceReading     CadencePhase = "reading"
)

type CadenceAck = protocol.FarmActionAck

// NewToolIntent is M2 only, and deliberately excludes legacy water_pattern.
func NewToolIntent(revision int64, kind protocol.CommandType, row, col int, crop uint8) (protocol.CommandRequest, error) {
	var p any
	switch kind {
	case protocol.CommandSow:
		p = protocol.SowPayload{Row: row, Col: col, CropID: crop}
	case protocol.CommandWater, protocol.CommandHarvest, protocol.CommandHoe, protocol.CommandClear, protocol.CommandStrikeSurface:
		p = protocol.TilePayload{Row: row, Col: col}
	default:
		return protocol.CommandRequest{}, ErrResponse
	}
	raw, e := json.Marshal(p)
	if e != nil {
		return protocol.CommandRequest{}, ErrResponse
	}
	id, e := auth.GenerateUUID()
	if e != nil {
		return protocol.CommandRequest{}, e
	}
	q := protocol.ToolActionRequest{RequestID: id, ExpectedRevision: revision, Type: kind, Payload: raw}
	if _, e = protocol.DecodeToolIntent(q); e != nil {
		return protocol.CommandRequest{}, ErrResponse
	}
	return protocol.CommandRequest(q), nil
}

// SurfaceReceiptWitness is a read-only catalog witness from the
// server projection at arm, never part of the wire intent.
type SurfaceReceiptWitness struct{ ItemID, Quantity int }

func (w SurfaceReceiptWitness) valid() bool {
	return (w.ItemID == int(r.StoneItem) || w.ItemID == int(r.OreItem)) && w.Quantity > 0
}
func validateCadenceReceipt(q protocol.CommandRequest, result protocol.CommandResponse) error {
	return validateCadenceReceiptWithWitness(q, result, SurfaceReceiptWitness{})
}
func validateCadenceReceiptWithWitness(q protocol.CommandRequest, result protocol.CommandResponse, surface SurfaceReceiptWitness) error {
	if q.ExpectedRevision < 0 || q.ExpectedRevision == math.MaxInt64 || result.Revision != q.ExpectedRevision+1 || !validUTC(result.ServerTime) {
		return ErrResponse
	}
	switch q.Type {
	case protocol.CommandSow, protocol.CommandHarvest:
		return validateCommandReceipt(q, result)
	case protocol.CommandWater, protocol.CommandHoe:
		var v singleTileResultV1
		maximum := 25
		if q.Type == protocol.CommandHoe {
			maximum = 2
		}
		if protocol.DecodeResponseJSON(bytes.NewReader(result.Result), 4096, &v) != nil || v.Affected < 1 || v.Affected > maximum {
			return ErrResponse
		}
		return nil
	case protocol.CommandClear, protocol.CommandStrikeSurface:
		var v struct {
			Affected int  `json:"affected" required:"true"`
			ItemID   *int `json:"item_id,omitempty"`
			Quantity *int `json:"quantity,omitempty"`
		}
		if protocol.DecodeResponseJSON(bytes.NewReader(result.Result), 4096, &v) != nil || v.Affected != 1 {
			return ErrResponse
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(result.Result, &fields) != nil {
			return ErrResponse
		}
		for _, key := range []string{"item_id", "quantity"} {
			if raw, ok := fields[key]; ok && bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
				return ErrResponse
			}
		}
		if v.ItemID == nil && v.Quantity == nil {
			return nil
		}
		if v.ItemID == nil || v.Quantity == nil {
			return ErrResponse
		}
		if q.Type == protocol.CommandClear {
			if *v.ItemID == int(r.RationItem) && *v.Quantity == 1 {
				return nil
			}
		} else if surface.valid() && *v.ItemID == surface.ItemID && *v.Quantity == surface.Quantity {
			return nil
		}
		return ErrResponse
	}
	return ErrResponse
}

type cadenceReply struct {
	Ack     *CadenceAck
	Receipt *protocol.CommandResponse
}

func decodeCadenceReply(raw []byte, q protocol.CommandRequest, generation uint64, surface SurfaceReceiptWitness) (cadenceReply, error) {
	if len(raw) == 0 || len(raw) > maxResponseMetadata {
		return cadenceReply{}, ErrResponse
	}
	var root map[string]json.RawMessage
	if json.Unmarshal(raw, &root) != nil || root == nil {
		return cadenceReply{}, ErrResponse
	}
	if _, ok := root["type"]; !ok {
		var receipt protocol.CommandResponse
		if protocol.DecodeResponseJSON(bytes.NewReader(raw), maxResponseMetadata, &receipt) != nil || validateCadenceReceiptWithWitness(q, receipt, surface) != nil {
			return cadenceReply{}, ErrResponse
		}
		return cadenceReply{Receipt: &receipt}, nil
	}
	// Decode optional timestamps as strict strings, then parse them.
	// The server response decoder intentionally allows exact time.Time,
	// not arbitrary pointer/custom-codec types.
	var wire struct {
		Type       string               `json:"type" required:"true"`
		RequestID  string               `json:"request_id" required:"true"`
		Generation uint64               `json:"generation" required:"true"`
		Phase      protocol.ActionPhase `json:"phase" required:"true"`
		Revision   int64                `json:"revision" required:"true"`
		ServerTime time.Time            `json:"server_time" required:"true"`
		ImpactAt   string               `json:"impact_at,omitempty"`
		ExpiresAt  string               `json:"expires_at,omitempty"`
	}
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), maxResponseMetadata, &wire) != nil || wire.Type != "farm_action_ack" || wire.RequestID != q.RequestID || !validUTC(wire.ServerTime) || wire.Revision != q.ExpectedRevision {
		return cadenceReply{}, ErrResponse
	}
	a := CadenceAck{Type: wire.Type, RequestID: wire.RequestID, Generation: wire.Generation, Phase: wire.Phase, Revision: wire.Revision, ServerTime: wire.ServerTime}
	if _, ok := root["impact_at"]; ok {
		v, err := time.Parse(time.RFC3339Nano, wire.ImpactAt)
		if err != nil {
			return cadenceReply{}, ErrResponse
		}
		a.ImpactAt = &v
	}
	if _, ok := root["expires_at"]; ok {
		v, err := time.Parse(time.RFC3339Nano, wire.ExpiresAt)
		if err != nil {
			return cadenceReply{}, ErrResponse
		}
		a.ExpiresAt = &v
	}
	if a.ImpactAt != nil && !validUTC(*a.ImpactAt) || a.ExpiresAt != nil && !validUTC(*a.ExpiresAt) {
		return cadenceReply{}, ErrResponse
	}
	switch a.Phase {
	case "armed":
		if a.Generation != generation || a.Revision != q.ExpectedRevision || a.ImpactAt != nil || a.ExpiresAt == nil || !a.ExpiresAt.After(a.ServerTime) {
			return cadenceReply{}, ErrResponse
		}
	case "scheduled":
		if a.Generation != generation || a.Revision != q.ExpectedRevision || a.ImpactAt == nil || a.ExpiresAt == nil || !a.ExpiresAt.After(*a.ImpactAt) || !a.ExpiresAt.After(a.ServerTime) {
			return cadenceReply{}, ErrResponse
		}
	case "cancelled", "not_pending":
		if a.Phase == protocol.ActionNotPending && a.Generation != 0 || a.Phase == protocol.ActionCancelled && (generation == 0 || a.Generation != generation) {
			return cadenceReply{}, ErrResponse
		}
		// A terminal ACK is only authorized by server durable status/
		// receipt lookup and serialization. A bare timeout is not this ACK.
		if a.ImpactAt != nil || a.ExpiresAt != nil {
			return cadenceReply{}, ErrResponse
		}
	default:
		return cadenceReply{}, ErrResponse
	}
	return cadenceReply{Ack: &a}, nil
}

// CadenceTicket is local request correlation. A stale callback cannot mutate
// the tracker for a new connection/request. Only Intent (cloned) and operation
// are transported; generation may be echoed on the live authenticated lease.
type CadenceTicket struct {
	Operation CadenceOperation
	Intent    protocol.CommandRequest
	Lease     CadenceLease
	serial    uint64
}

// CadenceTransport is implemented by the authenticated M2 runtime adapter.
// Lease is an observation of the actual connection, not synthesized by UI.
// SendCadence routes operation plus the original intent; it MUST NOT turn a
// tool action into HTTP.Command or trust the local owner/connection metadata.
type CadenceTransport interface {
	CadenceLease() (CadenceLease, bool)
	SendCadence(context.Context, CadenceTicket) ([]byte, error)
}
type CadenceTracker struct {
	phase                       CadencePhase
	intent                      protocol.CommandRequest
	ownerLease                  CadenceLease
	inflight                    *CadenceTicket
	serial                      uint64
	releaseWanted, cancelWanted bool
	disconnected                bool
	ack                         *CadenceAck
	receipt                     *protocol.CommandResponse
	floor                       int64
	surface                     SurfaceReceiptWitness
}

func (c *CadenceTracker) Phase() CadencePhase {
	if c.phase == "" {
		return CadenceIdle
	}
	return c.phase
}
func (c *CadenceTracker) Pending() bool { return c.Phase() != CadenceIdle }
func cloneIntent(q protocol.CommandRequest) protocol.CommandRequest {
	q.Payload = bytes.Clone(q.Payload)
	return q
}
func (c *CadenceTracker) Intent() (protocol.CommandRequest, bool) {
	if !c.Pending() {
		return protocol.CommandRequest{}, false
	}
	return cloneIntent(c.intent), true
}
func (c *CadenceTracker) LastAck() (*CadenceAck, bool) {
	if c.ack == nil {
		return nil, false
	}
	a := *c.ack
	if a.ImpactAt != nil {
		v := *a.ImpactAt
		a.ImpactAt = &v
	}
	if a.ExpiresAt != nil {
		v := *a.ExpiresAt
		a.ExpiresAt = &v
	}
	return &a, true
}
func (c *CadenceTracker) Receipt() (*protocol.CommandResponse, bool) {
	if c.receipt == nil {
		return nil, false
	}
	r := *c.receipt
	r.Result = bytes.Clone(r.Result)
	return &r, true
}
func (c *CadenceTracker) issue(op CadenceOperation, l CadenceLease, phase CadencePhase) *CadenceTicket {
	if c.inflight != nil {
		return nil
	}
	c.serial++
	t := CadenceTicket{Operation: op, Intent: cloneIntent(c.intent), Lease: l, serial: c.serial}
	c.inflight = &t
	c.phase = phase
	out := t
	out.Intent = cloneIntent(t.Intent)
	return &out
}
func (c *CadenceTracker) Begin(q protocol.CommandRequest, l CadenceLease) (*CadenceTicket, error) {
	return c.BeginWithSurface(q, l, SurfaceReceiptWitness{})
}
func (c *CadenceTracker) BeginWithSurface(q protocol.CommandRequest, l CadenceLease, surface SurfaceReceiptWitness) (*CadenceTicket, error) {
	if c.Pending() || !l.sameOwner(l) || l.Connection == 0 || l.Generation == 0 {
		return nil, errors.New("cadence already pending or lease unavailable")
	}
	if q.Type == protocol.CommandStrikeSurface && !surface.valid() {
		return nil, ErrResponse
	}
	b, err := json.Marshal(q)
	if err != nil {
		return nil, ErrResponse
	}
	checked, err := protocol.DecodeToolAction(bytes.NewReader(b))
	if err != nil {
		return nil, ErrResponse
	}
	c.intent = cloneIntent(protocol.CommandRequest(checked))
	c.surface = surface
	c.ownerLease = l
	c.floor = q.ExpectedRevision
	c.disconnected = false
	c.releaseWanted = false
	c.cancelWanted = false
	c.ack = nil
	c.receipt = nil
	return c.issue(CadenceArm, l, CadenceArming), nil
}

// Release is an input edge, not a client duration. If the ARM is still in
// flight, remember this edge only within the same live lease. No re-arm.
func (c *CadenceTracker) Release(l CadenceLease) *CadenceTicket {
	if c.disconnected || l != c.ownerLease || c.cancelWanted {
		return nil
	}
	switch c.Phase() {
	case CadenceArming:
		c.releaseWanted = true
	case CadenceArmed:
		return c.issue(CadenceRelease, l, CadenceReleasing)
	}
	return nil
}
func (c *CadenceTracker) Cancel(l CadenceLease) *CadenceTicket {
	if c.disconnected || l != c.ownerLease {
		return nil
	}
	switch c.Phase() {
	case CadenceArming, CadenceReleasing, CadenceReconciling:
		c.cancelWanted = true
		c.releaseWanted = false
	case CadenceArmed, CadenceScheduled:
		return c.issue(CadenceCancel, l, CadenceCancelling)
	}
	return nil
}

// Disconnect invalidates queued input edges and the in-flight callback.
// Durable intent remains; a new connection can only query/replay status.
func (c *CadenceTracker) Disconnect() {
	if !c.Pending() || c.Phase() == CadenceReading {
		return
	}
	c.disconnected = true
	c.releaseWanted = false
	c.cancelWanted = false
	c.inflight = nil
	c.phase = CadenceUnresolved
}
func (c *CadenceTracker) Status(l CadenceLease) *CadenceTicket {
	if !c.Pending() || c.Phase() == CadenceReading || !l.sameOwner(c.ownerLease) || l.Connection == 0 || c.inflight != nil {
		return nil
	}
	switch c.Phase() {
	case CadenceScheduled, CadenceUnresolved, CadenceArmed:
		if c.Phase() == CadenceArmed && !c.disconnected && l == c.ownerLease {
			return nil
		}
		if l != c.ownerLease {
			c.disconnected = true
			c.releaseWanted = false
			c.cancelWanted = false
		}
		return c.issue(CadenceStatus, l, CadenceReconciling)
	}
	return nil
}
func (c *CadenceTracker) matches(t CadenceTicket) bool {
	return c.inflight != nil && t.serial == c.inflight.serial && t.Operation == c.inflight.Operation && t.Lease == c.inflight.Lease &&
		t.Intent.RequestID == c.intent.RequestID && t.Intent.Type == c.intent.Type && t.Intent.ExpectedRevision == c.intent.ExpectedRevision && bytes.Equal(t.Intent.Payload, c.intent.Payload)
}

// RejectArm settles only the original in-flight ARM whose bound transport
// delivered the matching server proof. An absent status, generic error,
// stale callback, or different lease never proves the original ARM ended.
func (c *CadenceTracker) RejectArm(t CadenceTicket, err error) bool {
	if !c.matches(t) || c.Phase() != CadenceArming || t.Operation != CadenceArm || c.disconnected || t.Lease != c.ownerLease {
		return false
	}
	var failure *ActionFailure
	if !errors.As(err, &failure) || failure == nil || failure.armProof == "" {
		return false
	}
	proof := protocol.FarmArmRejectionProof(protocol.ToolActionRequest(c.intent), t.Lease.Generation, protocol.ErrorCode(failure.Code))
	if proof == "" || failure.armProof != proof {
		return false
	}
	serial := c.serial
	*c = CadenceTracker{serial: serial}
	return true
}

// Fail means unknown result, not terminal rejection. Do not retry ARM,
// release or cancel blindly after transport error/expiry; only status.
func (c *CadenceTracker) Fail(t CadenceTicket) bool {
	if !c.matches(t) {
		return false
	}
	c.inflight = nil
	c.disconnected = true
	c.releaseWanted = false
	c.cancelWanted = false
	c.phase = CadenceUnresolved
	return true
}

// Accept returns an optional next edge (release/cancel queued before ARM ACK)
// and whether a server snapshot must be read. The caller must only install
// an actual validated snapshot; ACKs never mutate economy or imply success.
func (c *CadenceTracker) Accept(t CadenceTicket, raw []byte) (next *CadenceTicket, needsRead bool, err error) {
	if !c.matches(t) {
		return nil, false, errors.New("stale cadence callback")
	}
	reply, e := decodeCadenceReply(raw, c.intent, t.Lease.Generation, c.surface)
	if e != nil {
		c.Fail(t)
		return nil, false, e
	}
	if reply.Ack != nil {
		a := reply.Ack
		// ARM never establishes terminal absence. Release/status/cancel
		// use authoritative lookup; same-generation absence still needs a
		// cancel tombstone before unlocking (a delayed ARM may arrive).
		if a.Phase == "not_pending" && t.Operation == CadenceArm ||
			(a.Phase == "armed" || a.Phase == "scheduled") && t.Lease != c.ownerLease ||
			a.Phase == "armed" && (t.Operation == CadenceRelease || t.Operation == CadenceCancel || c.ack != nil && c.ack.Phase == "scheduled") {
			c.Fail(t)
			return nil, false, ErrResponse
		}
	}
	c.inflight = nil
	if reply.Receipt != nil {
		c.receipt = reply.Receipt
		c.floor = reply.Receipt.Revision
		c.phase = CadenceReading
		c.releaseWanted = false
		c.cancelWanted = false
		return nil, true, nil
	}
	a := reply.Ack
	c.ack = a
	switch a.Phase {
	case "armed":
		// Reconnect status can see an old armed request, but it cannot
		// reuse a physical input edge that belonged to a different lease.
		c.phase = CadenceArmed
		if (t.Operation == CadenceArm || t.Operation == CadenceStatus) && !c.disconnected && t.Lease == c.ownerLease {
			if c.cancelWanted {
				c.cancelWanted = false
				return c.issue(CadenceCancel, t.Lease, CadenceCancelling), false, nil
			}
			if c.releaseWanted {
				c.releaseWanted = false
				return c.issue(CadenceRelease, t.Lease, CadenceReleasing), false, nil
			}
		}
	case "scheduled":
		c.phase = CadenceScheduled
		c.releaseWanted = false
		if c.cancelWanted && (t.Operation == CadenceRelease || t.Operation == CadenceStatus) && !c.disconnected && t.Lease == c.ownerLease {
			c.cancelWanted = false
			return c.issue(CadenceCancel, t.Lease, CadenceCancelling), false, nil
		}
		c.cancelWanted = false
	case "not_pending":
		c.releaseWanted = false
		c.cancelWanted = false
		// Absence under the original still-live generation can precede a
		// delayed ARM in the network. Confirm a canonical cancellation
		// tombstone or prove the old generation is invalidated first.
		if t.Lease.Generation == 0 || t.Lease.Generation == c.ownerLease.Generation {
			if t.Operation == CadenceCancel || t.Lease.Generation == 0 {
				c.phase = CadenceUnresolved
				c.disconnected = true
				return nil, false, nil
			}
			return c.issue(CadenceCancel, t.Lease, CadenceCancelling), false, nil
		}
		c.phase = CadenceReading
		c.floor = max(c.floor, a.Revision)
		return nil, true, nil
	case "cancelled":
		c.phase = CadenceReading
		c.floor = max(c.floor, a.Revision)
		c.releaseWanted = false
		c.cancelWanted = false
		return nil, true, nil
	}
	return nil, false, nil
}

// ConfirmRead unlocks a new choice only after authoritative reconciliation.
// A known terminal receipt is not retried after read failure.
func (c *CadenceTracker) ConfirmRead(owner CadenceLease, revision int64) bool {
	if c.Phase() != CadenceReading || !owner.sameOwner(c.ownerLease) || revision < c.floor {
		return false
	}
	serial := c.serial
	*c = CadenceTracker{serial: serial}
	return true
}
