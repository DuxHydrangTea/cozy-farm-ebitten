//go:build !js

package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/client"
	r "cozyfarm.local/golang/internal/world/river"
)

// Update-owned base identity, captured before the worker starts. The raw
// snapshot backing array is immutable and never read/mutated by Draw.
type mmoCadenceDeltaScope struct {
	owner                    mmoCommandOwner
	epoch                    uint64
	access                   string
	socket                   *client.FarmSocket
	lease                    client.CadenceLease
	baseRevision, revision   int64
	baseRaw                  []byte
	baseState                *r.State
	requestID, contentDigest string
}

func (g *mmoShell) takeCadenceDelta() (*client.CadenceDelta, *mmoCadenceDeltaScope) {
	s := g.movement.socket
	t := g.cadenceTracker()
	if s == nil || !s.CadenceDeltaEnabled() || t == nil || g.preview == nil || g.indoor.mode != "" || g.townBlocksFarm() || g.recovery.active {
		return nil, nil
	}
	l, ok := g.cadenceLive()
	q, has := t.Intent()
	rec, committed := t.Receipt()
	if !ok || !has || !committed || g.loaded.Farm.Revision != q.ExpectedRevision || rec.Revision != q.ExpectedRevision+1 {
		return nil, nil
	}
	d := s.TakeCadenceDelta(t)
	if d == nil {
		return nil, nil
	}
	return d, &mmoCadenceDeltaScope{owner: g.commandOwner(), epoch: g.sessionEpoch, access: g.auth.AccessToken, socket: s, lease: l, baseRevision: q.ExpectedRevision, revision: rec.Revision, baseRaw: g.loaded.Farm.Snapshot, baseState: g.preview.s, requestID: q.RequestID, contentDigest: rc.Active().Digest()}
}
func sameCadenceBase(a, b []byte) bool { return len(a) > 0 && len(a) == len(b) && &a[0] == &b[0] }
func (g *mmoShell) validCadenceDeltaInstall(v mmoResult) bool {
	s := v.cadenceDelta
	if s == nil || v.err != nil || v.state == nil || g.preview == nil || g.preview.s != s.baseState || g.commandOwner() != s.owner || g.sessionEpoch != s.epoch || g.auth.AccessToken != s.access || v.auth != g.auth ||
		g.movement.socket != s.socket || g.loaded.Farm.Revision != s.baseRevision || !sameCadenceBase(g.loaded.Farm.Snapshot, s.baseRaw) || s.contentDigest != rc.Active().Digest() || g.indoor.mode != "" || g.townBlocksFarm() || g.recovery.active {
		return false
	}
	l, ok := g.cadenceLive()
	if !ok || l != s.lease {
		return false
	}
	t := g.cadenceTracker()
	if t == nil || t.Phase() != client.CadenceReading {
		return false
	}
	q, has := t.Intent()
	rec, committed := t.Receipt()
	if !has || !committed || q.RequestID != s.requestID || q.ExpectedRevision != s.baseRevision || rec.Revision != s.revision || v.loaded.Farm.Revision != s.revision {
		return false
	}
	pose, ok := s.socket.LatestPose()
	if !ok || pose.Generation != s.lease.Generation || pose.Revision > s.revision {
		return false
	}
	if g.movement.hasPose && g.movement.pose.Revision > s.revision {
		return false
	}
	if s.revision < max(g.lastRevision, g.acknowledgedFloor[s.owner], g.observedFloor[s.owner]) {
		return false
	}
	return true
}
