package server

import (
	"encoding/json"
	"errors"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/farmdelta"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

type farmV31Intent struct {
	id, baseHash string
	baseRevision int64
	requestHash  [32]byte
}

// Called only after actual account/bearer/lease admission. Binding is
// correlation for possible delta, never an admission or economic check.
func (q *farmV3Socket) bindDelta(a protocol.FarmV3Action) bool {
	hash, e := protocol.ToolIntentHash(a.Request)
	if e != nil {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	next := farmV31Intent{a.Request.RequestID, a.BaseViewHash, a.Request.ExpectedRevision, hash}
	if a.Op == "arm" {
		if q.deltaIntent.id == next.id && q.deltaIntent != next {
			return false
		}
		q.deltaIntent = next
	} else if (q.deltaIntent.id == next.id || a.BaseViewHash != "") && q.deltaIntent != next {
		return false
	}
	return true
}
func (q *farmV3Socket) matchingDelta(c farmservice.ActionCompletion) string {
	q.mu.Lock()
	defer q.mu.Unlock()
	i := q.deltaIntent
	if !q.delta || i.id != c.RequestID || i.requestHash != c.RequestHash || i.baseRevision != c.BaseRevision {
		return ""
	}
	return i.baseHash
}

// Reserve before copying either transaction image. Two 2MiB pairs maximum
// retained; diff runs synchronously outside account/farm gates on the existing
// bounded due worker, never on movement tick or socket writer.
func (h *TownHTTP) captureFarmV31(c farmservice.ActionCompletion) farmservice.ActionDeltaCapture {
	fm := h.farmMovement
	fm.mu.Lock()
	s := fm.byFarm[c.FarmID]
	fm.mu.Unlock()
	if s == nil || s.v3 == nil || !s.v3.delta || s.ctx.Err() != nil || s.p.AccountID != c.OwnerID || s.p.SessionID != c.SessionID || s.p.FarmID != c.FarmID || s.generation != c.Generation {
		return farmservice.ActionDeltaCapture{}
	}
	hash := s.v3.matchingDelta(c)
	if !protocol.ValidFarmViewHash(hash) {
		return farmservice.ActionDeltaCapture{}
	}
	digest := rc.Active().Digest()
	if digest == "" {
		return farmservice.ActionDeltaCapture{Reason: "unsupported_schema"}
	}
	select {
	case fm.deltaSlots <- struct{}{}:
		return farmservice.ActionDeltaCapture{BaseViewHash: hash, ContentDigest: digest, Release: func() { <-fm.deltaSlots }}
	default:
		return farmservice.ActionDeltaCapture{Reason: "budget"}
	}
}
func (h *TownHTTP) populateFarmV31(v *protocol.FarmV3Event, s *farmSocket, c farmservice.ActionCompletion) {
	if c.Receipt == nil || c.Receipt.Replayed {
		return
	}
	if c.DeltaReason != "" {
		v.Reason = c.DeltaReason
	}
	d := c.Delta
	if d == nil {
		return
	}
	if s.ctx.Err() != nil || s.v3.matchingDelta(c) != d.BaseViewHash || d.ContentDigest != rc.Active().Digest() || d.Before.OwnerID != c.OwnerID || d.After.OwnerID != c.OwnerID || d.Before.FarmID != c.FarmID || d.After.FarmID != c.FarmID || d.Before.Revision != c.BaseRevision || d.After.Revision != c.Receipt.Revision || d.Before.SchemaVersion != d.After.SchemaVersion {
		v.Reason = "authority_refresh_required"
		return
	}
	// Redact BOTH actual transaction images before canonicalization, hash or
	// diff. Never allow raw private seed values/hashes into the wire.
	before, ok := projectFarmSnapshot(d.Before.Data)
	if !ok {
		v.Reason = "projection_failed"
		return
	}
	after, ok := projectFarmSnapshot(d.After.Data)
	if !ok {
		v.Reason = "projection_failed"
		return
	}
	patch, base, result, e := farmdelta.Diff(before, after)
	if e != nil {
		switch {
		case errors.Is(e, farmdelta.ErrBudget):
			v.Reason = "oversized"
		case errors.Is(e, farmdelta.ErrSchema):
			v.Reason = "unsupported_schema"
		default:
			v.Reason = "projection_failed"
		}
		return
	}
	if base != d.BaseViewHash {
		v.Reason = "base_mismatch"
		return
	}
	if s.ctx.Err() != nil || s.v3.matchingDelta(c) != base || d.ContentDigest != rc.Active().Digest() {
		v.Reason = "authority_refresh_required"
		return
	}
	schema, projection := d.After.SchemaVersion, farmdelta.ProjectionVersion
	nature, bound := h.base.nature.Ready(), h.base.modeCommandsBound
	delta := *v
	delta.PatchMode = "delta_v1"
	delta.Reason = ""
	delta.SchemaVersion = &schema
	delta.ProjectionVersion = &projection
	delta.ContentDigest = d.ContentDigest
	delta.LastSimulatedAt = protocol.UTCText(d.After.LastSimulatedAt)
	delta.NatureReady = &nature
	delta.ModeCommandsBound = &bound
	delta.BaseViewHash = base
	delta.ResultViewHash = result
	delta.Patch = patch
	// Even a large valid patch plus base64 receipt may exceed event limit.
	// Keep the known durable receipt and use GET rather than close for size.
	raw, e := json.Marshal(delta)
	if e != nil || len(raw)+32 > protocol.MaxFarmV3EventBytes {
		v.Reason = "oversized"
		return
	}
	*v = delta
}
