package server

import (
	"context"
	"encoding/json"
	"net/http"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

// Bump when the visible snapshot transformation changes. Old opaque views
// are ineligible after a process restart or a different projection policy.
const farmProjectionVersion uint32 = 1

type conditionalFarmResult struct {
	full      protocol.FarmResponse
	unchanged *protocol.FarmUnchangedResponse
	issue     func() string
}
type conditionalFarmBackend interface {
	readConditional(context.Context, Principal, string) (conditionalFarmResult, error)
}

func (f farmAdapter) readConditional(ctx context.Context, p Principal, token string) (conditionalFarmResult, error) {
	r, err := f.service.ReadConditional(ctx, p.AccountID, p.FarmID, token, farmProjectionVersion)
	if err != nil {
		return conditionalFarmResult{}, mapFarmError(err)
	}
	if r.Unchanged {
		return conditionalFarmResult{unchanged: &protocol.FarmUnchangedResponse{Unchanged: true, FarmID: r.Snapshot.FarmID, SchemaVersion: r.Snapshot.SchemaVersion, Revision: r.Snapshot.Revision, ServerTime: r.ServerTime.UTC(), LastSimulatedAt: r.Snapshot.LastSimulatedAt.UTC()}}, nil
	}
	return conditionalFarmResult{full: protocol.FarmResponse{FarmID: r.Snapshot.FarmID, SchemaVersion: r.Snapshot.SchemaVersion, Revision: r.Snapshot.Revision, ServerTime: r.ServerTime.UTC(), LastSimulatedAt: r.Snapshot.LastSimulatedAt.UTC(), Snapshot: json.RawMessage(r.Snapshot.Data)}, issue: func() string { return f.service.IssueProjectedView(r) }}, nil
}

func farmViewRequest(r *http.Request) (string, bool) {
	values := r.Header.Values(protocol.FarmViewHeader)
	if len(values) == 0 {
		return "", true
	}
	if len(values) != 1 {
		return "", false
	}
	token := values[0]
	return token, token == protocol.FarmViewInit || protocol.ValidFarmViewToken(token)
}

// The caller already bound the authenticated principal and admission gate.
// Return handled=false only for a legacy backend (full response fallback).
func (h *Handler) serveConditionalFarm(ctx context.Context, w http.ResponseWriter, p Principal, token string, done func()) bool {
	b, ok := h.farm.(conditionalFarmBackend)
	if !ok {
		return false
	}
	res, err := b.readConditional(ctx, p, token)
	done() // preserve original gate release before expensive projection/JSON
	if err != nil {
		writeBackendError(w, err)
		return true
	}
	if res.unchanged != nil {
		v := res.unchanged
		if !protocol.ValidFarmViewToken(token) || !v.Unchanged || v.FarmID != p.FarmID || v.Revision < 0 || v.SchemaVersion <= 0 || v.ServerTime.IsZero() || v.LastSimulatedAt.IsZero() {
			writeError(w, protocol.CodeInternal)
			return true
		}
		w.Header().Set(protocol.FarmViewHeader, token)
		writeResult(w, http.StatusOK, *v, nil)
		return true
	}
	full := res.full
	if full.FarmID != p.FarmID || full.Revision < 0 {
		writeError(w, protocol.CodeInternal)
		return true
	}
	projected, ok := projectFarmSnapshot(full.Snapshot)
	if !ok {
		writeError(w, protocol.CodeInternal)
		return true
	}
	full.Snapshot = projected
	// Only issue a validator after the actual full read and safe seed projection.
	if res.issue != nil {
		if token := res.issue(); protocol.ValidFarmViewToken(token) {
			w.Header().Set(protocol.FarmViewHeader, token)
		}
	}
	writeResult(w, http.StatusOK, full, nil)
	return true
}
