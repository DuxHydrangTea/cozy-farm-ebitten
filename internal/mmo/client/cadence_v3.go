package client

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"sync"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

type farmV3Result struct {
	raw []byte
	err error
}
type farmV3Pending struct {
	seq    uint64
	ticket CadenceTicket
	result chan farmV3Result
}
type farmV3Client struct {
	mu              sync.Mutex
	out             chan []byte // sole movement writer drains; exactly one operation in flight
	opSeq, eventSeq uint64
	pending         *farmV3Pending
	intent          protocol.CommandRequest
	hash            string
	receipt         []byte
	delta           bool // negotiated immutable
	deltaPrime      farmV31Prime
	deltaBase       farmV31Prime
	deltaReceipt    *CadenceDelta
}

func newFarmV3Client() *farmV3Client { return &farmV3Client{out: make(chan []byte, 1)} }
func sameV3Intent(a, b protocol.CommandRequest) bool {
	return a.RequestID == b.RequestID && a.ExpectedRevision == b.ExpectedRevision && a.Type == b.Type && bytes.Equal(a.Payload, b.Payload)
}

// Advisory signal only; Update never parses a network frame. It schedules
// the normal tracker Status ticket, whose transport returns the exact receipt.
func (s *FarmSocket) CadenceReceiptReady(intent protocol.CommandRequest) bool {
	if s == nil || s.v3 == nil {
		return false
	}
	q := s.v3
	q.mu.Lock()
	defer q.mu.Unlock()
	return s.ctx.Err() == nil && len(q.receipt) > 0 && sameV3Intent(q.intent, intent)
}

// Called only on the Update-owned tracker. Avoid cloning intent payloads
// every frame, especially for default-off legacy sockets.
func (s *FarmSocket) CadenceReceiptReadyForTracker(t *CadenceTracker) bool {
	if s == nil || s.v3 == nil || t == nil || !t.Pending() || t.Phase() == CadenceReading {
		return false
	}
	return s.CadenceReceiptReady(t.intent)
}
func (s *FarmSocket) hasFarmV3Intent(intent protocol.CommandRequest) bool {
	q := s.v3
	q.mu.Lock()
	defer q.mu.Unlock()
	return sameV3Intent(q.intent, intent)
}
func (s *FarmSocket) takeFarmV3Receipt(intent protocol.CommandRequest) []byte {
	q := s.v3
	q.mu.Lock()
	defer q.mu.Unlock()
	if s.ctx.Err() != nil || !sameV3Intent(q.intent, intent) {
		return nil
	}
	raw := q.receipt
	q.receipt = nil
	return raw
}
func (s *FarmSocket) sendFarmV3(ctx context.Context, t CadenceTicket) ([]byte, error) {
	q := s.v3
	if l, ok := s.CadenceLease(); !ok || l != t.Lease {
		return nil, ErrTransport
	}
	hash, e := protocol.ToolIntentHash(protocol.ToolActionRequest(t.Intent))
	if e != nil {
		return nil, ErrResponse
	}
	q.mu.Lock()
	if q.pending != nil || q.opSeq >= math.MaxInt64 || s.ctx.Err() != nil {
		q.mu.Unlock()
		return nil, ErrTransport
	}
	if t.Operation == CadenceArm {
		q.intent = cloneIntent(t.Intent)
		q.hash = protocol.ToolIntentHashText(hash)
		q.receipt = nil
		q.deltaReceipt = nil
		q.deltaBase = farmV31Prime{}
		if q.delta && sameV3Intent(q.deltaPrime.intent, t.Intent) {
			q.deltaBase = q.deltaPrime
		}
		q.deltaPrime = farmV31Prime{}
	} else if !sameV3Intent(q.intent, t.Intent) {
		q.mu.Unlock()
		return nil, ErrTransport
	}
	seq := q.opSeq + 1
	raw, e := json.Marshal(protocol.FarmV3Action{Type: protocol.FarmV3ActionType, OpSeq: seq, Generation: t.Lease.Generation, Op: string(t.Operation), Request: protocol.ToolActionRequest(t.Intent), BaseViewHash: q.deltaBase.hash})
	if e != nil || len(raw) > protocol.MaxFarmV3ActionBytes {
		q.mu.Unlock()
		return nil, ErrResponse
	}
	t.Intent = cloneIntent(t.Intent)
	p := &farmV3Pending{seq: seq, ticket: t, result: make(chan farmV3Result, 1)}
	q.pending = p
	q.opSeq = seq
	select {
	case q.out <- raw:
	default:
		q.pending = nil
		q.mu.Unlock()
		s.close(ErrTransport)
		return nil, ErrTransport
	}
	q.mu.Unlock()
	// A timeout is ambiguous. Close the actual lease, preserve tracker UUID
	// and let the existing recovery state machine query authoritative status.
	wait, stop := context.WithTimeout(ctx, requestTimeout)
	defer stop()
	select {
	case <-wait.Done():
		s.close(ErrTransport)
		return nil, ErrTransport
	case <-s.ctx.Done():
		return nil, ErrTransport
	case r := <-p.result:
		if s.ctx.Err() != nil {
			return nil, ErrTransport
		}
		return r.raw, r.err
	}
}
func (s *FarmSocket) handleFarmV3Event(raw []byte) bool {
	decode := protocol.DecodeFarmV3Event
	if s.v3.delta {
		decode = protocol.DecodeFarmV31Event
	}
	v, e := decode(raw)
	if e != nil {
		return false
	}
	q := s.v3
	q.mu.Lock()
	defer q.mu.Unlock()
	if s.ctx.Err() != nil || v.Generation != s.lease.Generation || v.EventSeq != q.eventSeq+1 {
		return false
	}
	q.eventSeq = v.EventSeq
	if v.Type == protocol.FarmV3CommittedType && v.FarmID != s.lease.FarmID {
		return false
	}
	// Async events only describe the original intent bound by this socket.
	// An unfamiliar UUID cannot mutate state or acknowledge a pending op.
	if q.intent.RequestID == "" || v.RequestID != q.intent.RequestID {
		// A delayed asynchronous completion for a previous already-read
		// intent (or HTTP recovery) cannot affect the current tracker.
		return v.OpSeq == 0
	}
	if v.Type != protocol.FarmV3CommittedType && (v.ExpectedRevision == nil || *v.ExpectedRevision != q.intent.ExpectedRevision) {
		return false
	}
	p := q.pending
	if v.OpSeq != 0 && (p == nil || p.seq != v.OpSeq || !sameV3Intent(p.ticket.Intent, q.intent)) {
		return false
	}
	var result farmV3Result
	switch v.Type {
	case protocol.FarmV3CommittedType:
		if v.FarmID != s.lease.FarmID || v.RequestHash != q.hash || v.BaseRevision == nil || *v.BaseRevision != q.intent.ExpectedRevision {
			return false
		}
		receipt, e := base64.StdEncoding.Strict().DecodeString(v.ReceiptB64)
		if e != nil || len(receipt) == 0 || len(receipt) > protocol.MaxFarmV3ReceiptBytes || base64.StdEncoding.EncodeToString(receipt) != v.ReceiptB64 {
			return false
		}
		var body protocol.CommandResponse
		if protocol.DecodeResponseJSON(bytes.NewReader(receipt), protocol.MaxFarmV3ReceiptBytes, &body) != nil || v.Revision == nil || body.Revision != *v.Revision || !validUTC(body.ServerTime) || protocol.UTCText(body.ServerTime) != v.ServerTime {
			return false
		}
		if v.PatchMode == "delta_v1" && q.delta && q.deltaBase.hash != "" && v.BaseViewHash == q.deltaBase.hash && v.ContentDigest == q.deltaBase.contentDigest {
			q.deltaReceipt = &CadenceDelta{socket: s, lease: s.lease, intent: cloneIntent(q.intent), event: v, receipt: body}
		}
		// The tracker additionally checks action-specific result and immutable
		// surface witness before it permits an authoritative GET/FX.
		if v.OpSeq == 0 {
			if len(q.receipt) > 0 && !bytes.Equal(q.receipt, receipt) {
				return false
			}
			q.receipt = receipt
			return true
		}
		if len(q.receipt) > 0 && !bytes.Equal(q.receipt, receipt) {
			return false
		}
		q.receipt = nil
		result.raw = receipt
	case protocol.FarmV3AckType:
		if p == nil || v.OpSeq == 0 || v.AckGeneration == nil {
			return false
		}
		serverTime, e := time.Parse(time.RFC3339Nano, v.ServerTime)
		if e != nil {
			return false
		}
		ack := protocol.FarmActionAck{Type: protocol.FarmActionAckType, RequestID: v.RequestID, Generation: *v.AckGeneration, Phase: v.Phase, Revision: q.intent.ExpectedRevision, ServerTime: serverTime}
		if v.ImpactAt != "" {
			t, e := time.Parse(time.RFC3339Nano, v.ImpactAt)
			if e != nil {
				return false
			}
			ack.ImpactAt = &t
		}
		if v.ExpiresAt != "" {
			t, e := time.Parse(time.RFC3339Nano, v.ExpiresAt)
			if e != nil {
				return false
			}
			ack.ExpiresAt = &t
		}
		result.raw, e = json.Marshal(ack)
		if e != nil {
			return false
		}
		// Reject malformed ACK immediately, preserving old strict validator.
		reply, e := decodeCadenceReply(result.raw, q.intent, s.lease.Generation, SurfaceReceiptWitness{})
		if e != nil || reply.Ack == nil {
			return false
		}
		// A committed event may arrive before the delayed release ACK. Prefer
		// the exact verified envelope receipt over regressing to scheduled.
		if len(q.receipt) > 0 {
			result.raw = q.receipt
			q.receipt = nil
		}
	case protocol.FarmV3RejectType:
		if p == nil || v.OpSeq == 0 || p.ticket.Operation != CadenceArm || len(q.receipt) > 0 {
			return false
		}
		proof := protocol.FarmArmRejectionProof(protocol.ToolActionRequest(q.intent), s.lease.Generation, v.Code)
		if proof == "" || proof != v.Proof {
			return false
		}
		status := http.StatusConflict
		if v.Code == protocol.CodeInvalidAction {
			status = http.StatusBadRequest
		}
		failure := &ActionFailure{Status: status, Code: string(v.Code), armProof: proof}
		if v.Code == protocol.CodeActionCooldown {
			retry, e := time.Parse(time.RFC3339Nano, v.RetryAt)
			if e != nil || !validUTC(retry) {
				return false
			}
			failure.RetryAt = retry
		}
		result.err = failure
	case protocol.FarmV3UnknownType:
		if v.OpSeq == 0 {
			return true
		}
		if p == nil {
			return false
		}
		if len(q.receipt) > 0 {
			result.raw = q.receipt
			q.receipt = nil
		} else if v.Code == protocol.CodeActionLeaseExhausted {
			result.err = &ActionFailure{Status: http.StatusConflict, Code: string(v.Code)}
		} else {
			result.err = ErrTransport
		}
	default:
		return false
	}
	q.pending = nil
	select {
	case p.result <- result:
		return true
	default:
		return false
	}
}
