package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"sync"

	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
)

// One fixed action worker and one existing movement writer per negotiated
// socket. Reliable events are separate from latest-only movement poses.
type farmV3Socket struct {
	actions                   chan protocol.FarmV3Action
	events                    chan []byte
	lastOp                    uint64 // reader-owned
	mu                        sync.Mutex
	eventSeq                  uint64
	queuedBytes, queuedEvents int
	lastAsyncUnknown          string
	delta                     bool // immutable negotiated capability
	deltaIntent               farmV31Intent
}

func newFarmV3Socket() *farmV3Socket {
	return &farmV3Socket{
		actions: make(chan protocol.FarmV3Action, protocol.MaxFarmV3QueueEvents),
		events:  make(chan []byte, protocol.MaxFarmV3QueueEvents),
	}
}
func (s *farmV3Socket) written(n int) {
	s.mu.Lock()
	s.queuedBytes -= n
	s.queuedEvents--
	s.mu.Unlock()
}

// Never block a due worker/account gate on writing to a network peer. A slow
// consumer closes and recovers by exact owner/UUID HTTP status, not dropped ACKs.
func (s *farmSocket) enqueueV3(v protocol.FarmV3Event) {
	if s.v3 == nil || s.ctx.Err() != nil {
		return
	}
	q := s.v3
	q.mu.Lock()
	defer q.mu.Unlock()
	if s.ctx.Err() != nil {
		return
	}
	if v.OpSeq == 0 && v.Type == protocol.FarmV3UnknownType {
		// Transient gate contention can reattempt the same pending action.
		// One advisory unknown per ID is enough; retain the receipt path.
		if q.lastAsyncUnknown == v.RequestID {
			return
		}
		q.lastAsyncUnknown = v.RequestID
	}
	if q.eventSeq >= math.MaxInt64 {
		s.cancel()
		return
	}
	v.EventSeq = q.eventSeq + 1
	raw, e := json.Marshal(v)
	if e != nil || len(raw) > protocol.MaxFarmV3EventBytes || q.queuedBytes+len(raw) > protocol.MaxFarmV3QueueBytes || q.queuedEvents >= protocol.MaxFarmV3QueueEvents {
		s.cancel()
		return
	}
	select {
	case q.events <- raw:
		q.eventSeq++
		q.queuedBytes += len(raw)
		q.queuedEvents++
	default:
		s.cancel()
	}
}
func (h *TownHTTP) runFarmV3Actions(s *farmSocket) {
	for {
		select {
		case <-s.ctx.Done():
			return
		case a := <-s.v3.actions:
			if s.ctx.Err() != nil {
				return
			}
			h.serveFarmV3Action(s, a)
		}
	}
}
func (h *TownHTTP) serveFarmV3Action(s *farmSocket, a protocol.FarmV3Action) {
	q := a.Request
	v := protocol.FarmV3Event{Type: protocol.FarmV3UnknownType, Generation: s.generation, OpSeq: a.OpSeq, RequestID: q.RequestID, ExpectedRevision: &q.ExpectedRevision}
	unknown := func(err error) { v.Code = protocol.ErrorCodeOf(mapFarmError(err)); s.enqueueV3(v) }
	ctx, stop := context.WithTimeout(s.ctx, requestTimeout)
	defer stop()
	// Same per-account rate bucket and account/auth gate as HTTP, including
	// revalidation and fail-fast admission. No new authority from generation.
	release, e := h.admitFarmHTTP(ctx, s.p, s.token, true)
	if e != nil {
		unknown(e)
		return
	}
	lease := s.lease
	if h.farmSocketFor(s.p) != s || s.ctx.Err() != nil || a.Generation != s.generation {
		release()
		return
	}
	if present, _ := h.indoorMembership(s.p); present {
		lease = farmservice.MovementLease{}
	}
	if present, _ := h.service.Membership(s.p.AccountID, s.p.SessionID); present {
		lease = farmservice.MovementLease{}
	}
	if h.fishingActiveHeld(s.p.AccountID, s.p.FarmID) {
		lease = farmservice.MovementLease{}
	}
	if s.v3.delta && !s.v3.bindDelta(a) {
		release()
		s.cancel()
		return
	}
	path := map[string]string{"arm": protocol.RouteFarmActionArm, "release": protocol.RouteFarmActionRelease, "status": protocol.RouteFarmActionStatus, "cancel": protocol.RouteFarmActionCancel}[a.Op]
	out, e := h.dispatchToolAction(ctx, s.p, lease, q, path)
	release()
	if e != nil {
		code := protocol.ErrorCodeOf(mapFarmError(e))
		if a.Op == "arm" && out.Ack == nil && out.Receipt == nil && out.ArmRejectedGeneration == s.generation {
			if proof := protocol.FarmArmRejectionProof(q, s.generation, code); proof != "" {
				v.Type = protocol.FarmV3RejectType
				v.Proof = proof
				v.Code = code
				var cd *storage.ActionCooldownError
				if code == protocol.CodeActionCooldown {
					if !errors.As(e, &cd) || cd == nil || cd.RetryAt.IsZero() {
						v.Type = protocol.FarmV3UnknownType
						v.Proof = ""
					} else {
						v.RetryAt = protocol.UTCText(cd.RetryAt)
					}
				}
				s.enqueueV3(v)
				return
			}
		}
		unknown(e)
		return
	}
	if out.Ack != nil && out.Receipt == nil {
		ack := out.Ack
		v.Type = protocol.FarmV3AckType
		v.AckGeneration = &ack.Generation
		v.Phase = ack.Phase
		v.ServerTime = protocol.UTCText(ack.ServerTime)
		if ack.ImpactAt != nil {
			v.ImpactAt = protocol.UTCText(*ack.ImpactAt)
		}
		if ack.ExpiresAt != nil {
			v.ExpiresAt = protocol.UTCText(*ack.ExpiresAt)
		}
		s.enqueueV3(v)
		return
	}
	if out.Ack == nil && out.Receipt != nil {
		hash, e := protocol.ToolIntentHash(q)
		if e == nil && s.enqueueV3Receipt(a.OpSeq, q.RequestID, q.ExpectedRevision, hash, out.Receipt) {
			return
		}
	}
	unknown(storage.ErrUnavailable)
}
func (s *farmSocket) receiptV3Event(op uint64, id string, base int64, hash [32]byte, rec *storage.Receipt) (protocol.FarmV3Event, bool) {
	if rec == nil || rec.RequestID != id || rec.BaseRevision != base || rec.Revision != base+1 || len(rec.Response) > protocol.MaxFarmV3ReceiptBytes {
		return protocol.FarmV3Event{}, false
	}
	var body protocol.CommandResponse
	if protocol.DecodeResponseJSON(bytes.NewReader(rec.Response), protocol.MaxFarmV3ReceiptBytes, &body) != nil || body.Revision != rec.Revision || body.ServerTime.IsZero() {
		return protocol.FarmV3Event{}, false
	}
	why := "no_base"
	if rec.Replayed {
		why = "replay"
	}
	return protocol.FarmV3Event{Type: protocol.FarmV3CommittedType, Generation: s.generation, OpSeq: op, RequestID: id, FarmID: s.p.FarmID, RequestHash: protocol.ToolIntentHashText(hash), BaseRevision: &base, Revision: &rec.Revision, ServerTime: protocol.UTCText(body.ServerTime), ReceiptB64: base64.StdEncoding.EncodeToString(rec.Response), PatchMode: "receipt_only", Reason: why}, true
}
func (s *farmSocket) enqueueV3Receipt(op uint64, id string, base int64, hash [32]byte, rec *storage.Receipt) bool {
	v, ok := s.receiptV3Event(op, id, base, hash, rec)
	if !ok {
		return false
	}
	s.enqueueV3(v)
	return true
}
func (h *TownHTTP) publishFarmV3Completion(c farmservice.ActionCompletion) {
	fm := h.farmMovement
	fm.mu.Lock()
	s := fm.byFarm[c.FarmID]
	fm.mu.Unlock()
	if s == nil || s.v3 == nil || s.ctx.Err() != nil || s.p.AccountID != c.OwnerID || s.p.SessionID != c.SessionID || s.p.FarmID != c.FarmID || s.generation != c.Generation {
		return
	}
	if c.Err == nil {
		if v, ok := s.receiptV3Event(0, c.RequestID, c.BaseRevision, c.RequestHash, c.Receipt); ok {
			if s.v3.delta {
				h.populateFarmV31(&v, s, c)
			}
			if h.farmSocketFor(s.p) == s && s.ctx.Err() == nil {
				s.enqueueV3(v)
			}
			return
		}
	}
	// A due worker can report a retryable failure; no terminal claim.
	code := protocol.CodeUnavailable
	if c.Err != nil {
		code = protocol.ErrorCodeOf(mapFarmError(c.Err))
	}
	s.enqueueV3(protocol.FarmV3Event{Type: protocol.FarmV3UnknownType, Generation: s.generation, RequestID: c.RequestID, ExpectedRevision: &c.BaseRevision, Code: code})
}
