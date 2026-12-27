package server

import (
	"context"
	"cozyfarm.local/golang/internal/mmo/storage"
)

// Called only in the owned fresh mutation callback, under the exact account gate
// and farm entry lock, after receipt lookup and revision CAS. Old receipt
// replay does not require the readiness policy, current town or generation.
func (h *TownHTTP) admitNatureTown(ctx context.Context, p Principal, echo commandModeEcho) error {
	if echo.town == 0 || !h.nature.Ready() || h.ctx.Err() != nil {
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
	if sock == nil || sock.ctx.Err() != nil || sock.p != p || sock.sessionID != p.SessionID || sock.lease.Generation() != echo.town || echo.bearer == "" || sock.token != echo.bearer {
		return storage.ErrForbidden
	}
	return nil
}
