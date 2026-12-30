package client

import (
	"bytes"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/farmdelta"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// A verified delta reconstructed canonical bytes. Reuse its hash only if
// the exact current immutable snapshot hashes to that same digest again;
// no trust in a pointer or mutable local preview.
type verifiedDeltaView struct {
	hash, contentDigest, account, farm string
	revision                           int64
}
type farmV31Prime struct {
	intent              protocol.CommandRequest
	hash, contentDigest string
}

func (s *FarmSocket) CadenceDeltaEnabled() bool { return s != nil && s.v3 != nil && s.v3.delta }

// PrepareCadenceDelta is called by the foreground action worker (never
// Update/Draw) with the already installed, detached server view. The hash
// describes raw projected durable JSON, not mutable preview simulation.
func (s *FarmSocket) PrepareCadenceDelta(t CadenceTicket, prior Loaded) {
	if !s.CadenceDeltaEnabled() || t.Operation != CadenceArm {
		return
	}
	l, ok := s.CadenceLease()
	if !ok || l != t.Lease || prior.Profile.Account.ID != l.AccountID || prior.Profile.FarmID != l.FarmID || prior.Farm.FarmID != l.FarmID || prior.Farm.Revision != t.Intent.ExpectedRevision {
		return
	}
	digest := rc.Active().Digest()
	if digest == "" {
		return
	}
	var hash string
	if p := prior.deltaProof; p != nil && p.contentDigest == digest && p.account == l.AccountID && p.farm == l.FarmID && p.revision == prior.Farm.Revision && farmdelta.Hash(prior.Farm.Snapshot) == p.hash {
		hash = p.hash
	} else {
		_, h, e := farmdelta.Canonical(prior.Farm.Snapshot)
		if e != nil {
			return
		}
		hash = h
	}
	q := s.v3
	q.mu.Lock()
	defer q.mu.Unlock()
	if s.ctx.Err() == nil && q.pending == nil {
		q.deltaPrime = farmV31Prime{cloneIntent(t.Intent), hash, digest}
	}
}

// Give an eligible post-impact projection a bounded opportunity to arrive
// before HTTP status races it. No extra wait on legacy/no-base/reconnect.
func (s *FarmSocket) CadenceDeltaAwaitingForTracker(t *CadenceTracker) bool {
	if !s.CadenceDeltaEnabled() || t == nil || !t.Pending() || t.disconnected {
		return false
	}
	q := s.v3
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.deltaBase.hash != "" && sameV3Intent(q.deltaBase.intent, t.intent)
}

// Opaque, immutable candidate evidence. Only the validated negotiated
// receipt path creates this object. Taking it does not authorize installing
// a state; the caller must validate its detached reconstructed post-image.
type CadenceDelta struct {
	socket  *FarmSocket
	lease   CadenceLease
	intent  protocol.CommandRequest
	event   protocol.FarmV3Event
	receipt protocol.CommandResponse
}

func (s *FarmSocket) TakeCadenceDelta(t *CadenceTracker) *CadenceDelta {
	if !s.CadenceDeltaEnabled() || t == nil || t.Phase() != CadenceReading || t.receipt == nil {
		return nil
	}
	q := s.v3
	q.mu.Lock()
	defer q.mu.Unlock()
	d := q.deltaReceipt
	q.deltaReceipt = nil
	if d == nil || s.ctx.Err() != nil || !sameV3Intent(d.intent, t.intent) || d.lease != t.ownerLease || d.receipt.Revision != t.receipt.Revision || !d.receipt.ServerTime.Equal(t.receipt.ServerTime) || !bytes.Equal(d.receipt.Result, t.receipt.Result) {
		return nil
	}
	return d
}

// Apply reconstructs a detached projected candidate on a worker. The
// caller must run its usual typed schema/cursor/domain validation and then
// recheck exact session/socket/base/revision on Update before installing.
func (d *CadenceDelta) Apply(a Auth, prior Loaded) (Loaded, error) {
	if d == nil || d.socket == nil || !validAuth(a) {
		return Loaded{}, ErrResponse
	}
	s := d.socket
	digest, e := auth.DigestToken(a.AccessToken)
	if e != nil || digest != s.accessDigest {
		return Loaded{}, ErrIdentity
	}
	l, ok := s.CadenceLease()
	if !ok || l != d.lease || l.AccountID != a.Account.ID || l.FarmID != a.FarmID || prior.Profile.Account != a.Account || prior.Profile.FarmID != a.FarmID || prior.Farm.FarmID != a.FarmID {
		return Loaded{}, ErrIdentity
	}
	v := d.event
	if v.BaseRevision == nil || v.Revision == nil || v.SchemaVersion == nil || v.ProjectionVersion == nil || *v.ProjectionVersion != farmdelta.ProjectionVersion || v.ContentDigest != rc.Active().Digest() || *v.BaseRevision != prior.Farm.Revision || *v.SchemaVersion != prior.Farm.SchemaVersion || v.NatureReady == nil || v.ModeCommandsBound == nil || *v.NatureReady != prior.Farm.NatureReady || *v.ModeCommandsBound != prior.Farm.ModeCommandsBound {
		return Loaded{}, ErrResponse
	}
	if pose, ok := s.LatestPose(); !ok || pose.Revision > *v.Revision {
		return Loaded{}, ErrResponse
	}
	server, e := time.Parse(time.RFC3339Nano, v.ServerTime)
	if e != nil || !validUTC(server) || !server.Equal(d.receipt.ServerTime) || server.Before(prior.Farm.ServerTime) {
		return Loaded{}, ErrResponse
	}
	cursor, e := time.Parse(time.RFC3339Nano, v.LastSimulatedAt)
	if e != nil || !validUTC(cursor) || cursor.Before(prior.Farm.LastSimulatedAt) || server.Before(cursor) {
		return Loaded{}, ErrResponse
	}
	snapshot, e := farmdelta.Apply(prior.Farm.Snapshot, v.Patch, v.BaseViewHash, v.ResultViewHash)
	if e != nil {
		return Loaded{}, ErrResponse
	}
	// A later pose/checkpoint observed while reconstructing means never
	// apply this older committed view; use the full authoritative read.
	if pose, ok := s.LatestPose(); !ok || pose.Revision > *v.Revision || v.ContentDigest != rc.Active().Digest() {
		return Loaded{}, ErrResponse
	}
	prior.Farm.Snapshot = snapshot
	prior.Farm.Revision = *v.Revision
	prior.Farm.LastSimulatedAt = cursor
	prior.Farm.ServerTime = server
	prior.deltaProof = &verifiedDeltaView{hash: v.ResultViewHash, contentDigest: v.ContentDigest, account: l.AccountID, farm: l.FarmID, revision: *v.Revision}
	return prior, nil
}
