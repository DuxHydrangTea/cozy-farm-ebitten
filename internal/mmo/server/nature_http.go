package server

import (
	"context"
	"cozyfarm.local/golang/internal/mmo/storage"
)

// Only the existing authenticated Handler can install this private bearer
// context. It is never a wire field or a log value. A newly refreshed token
// must reconnect its exact town socket to make a new observation.
type natureBearerKey struct{}

// Called only in the owned fresh mutation callback, under the exact account gate
// and farm entry lock, after receipt lookup and revision CAS. Old receipt
// replay does not require the readiness policy, current town or generation.
func (h *TownHTTP) admitNatureTown(ctx context.Context, p Principal, generation uint64) error {
	if generation == 0 || !h.nature.Ready() || h.ctx.Err() != nil {
		return storage.ErrForbidden
	}
	if present, _ := h.indoorMembership(p); present {
		return storage.ErrForbidden
	}
	present, same := h.service.Membership(p.AccountID, p.SessionID)
	if !present || !same {
		return storage.ErrForbidden
	}
	h.mu.Lock()
	sock := h.sockets[p.AccountID]
	h.mu.Unlock()
	token, _ := ctx.Value(natureBearerKey{}).(string)
	if sock == nil || sock.ctx.Err() != nil || sock.p != p || sock.sessionID != p.SessionID || sock.lease.Generation() != generation || token == "" || sock.token != token {
		return storage.ErrForbidden
	}
	return nil
}
