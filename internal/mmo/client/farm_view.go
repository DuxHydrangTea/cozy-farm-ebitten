package client

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// FarmViewMode is the locally confirmed server mode. Unknown or indoor
// deliberately uses ordinary full reads, never an exterior proof.
type FarmViewMode uint8

const (
	FarmViewUnknown FarmViewMode = iota
	FarmViewFarm
	FarmViewTown
	FarmViewIndoor
)

// FarmViewScope identifies the caller's current confirmed live socket, not
// a requested/optimistic mode. Connection is the local stream generation,
// Generation the server lease. RevisionFloor includes the last applied
// snapshot and any acknowledged receipt or newer authoritative pose.
type FarmViewScope struct {
	Mode                   FarmViewMode
	Connection, Generation uint64
	RevisionFloor          int64
}

func (s FarmViewScope) eligible() bool {
	return (s.Mode == FarmViewFarm || s.Mode == FarmViewTown) && s.Connection != 0 && s.Generation != 0
}

type farmViewBinding struct {
	origin                 string
	account                Account
	farm                   string
	access                 [32]byte
	mode                   FarmViewMode
	connection, generation uint64
}

// ValidatedFarmView is an opaque, immutable proof tied to an applied full
// view. It holds only metadata and the server's opaque token, never snapshot
// bytes or a digest of the private farm. Keep in RAM; discard on transitions,
// socket close, auth change, commands and any unresolved revision.
type ValidatedFarmView struct {
	binding  farmViewBinding
	token    string
	metadata protocol.FarmUnchangedResponse
}

// FarmViewResult is an exclusive full/unchanged union. No unchanged result
// can manufacture a full snapshot. Call AcceptFull only upon actual domain
// validation and application, or AcceptUnchanged after applying metadata to
// the identical currently applied snapshot. Serialize application with
// mode/revision changes; do not accept from a superseded request.
type FarmViewResult struct {
	binding   farmViewBinding
	full      *Farm
	unchanged *protocol.FarmUnchangedResponse
	prior     *ValidatedFarmView
	token     string
}
type FarmViewAPI interface {
	FarmView(context.Context, Auth, FarmViewScope, *ValidatedFarmView) (FarmViewResult, error)
}

func (h *HTTP) viewBinding(a Auth, s FarmViewScope) (farmViewBinding, error) {
	if !validAuth(a) || s.RevisionFloor < 0 || s.Mode > FarmViewIndoor {
		return farmViewBinding{}, ErrResponse
	}
	digest, err := auth.DigestToken(a.AccessToken)
	if err != nil {
		return farmViewBinding{}, ErrResponse
	}
	return farmViewBinding{h.base.Scheme + "://" + h.base.Host, a.Account, a.FarmID, digest, s.Mode, s.Connection, s.Generation}, nil
}
func (v FarmViewResult) Full() (Farm, bool) {
	if v.full == nil {
		return Farm{}, false
	}
	f := *v.full
	f.Snapshot = bytes.Clone(f.Snapshot)
	return f, true
}
func (v FarmViewResult) Unchanged() (protocol.FarmUnchangedResponse, bool) {
	if v.unchanged == nil {
		return protocol.FarmUnchangedResponse{}, false
	}
	return *v.unchanged, true
}
func viewMetadata(f Farm) protocol.FarmUnchangedResponse {
	return protocol.FarmUnchangedResponse{Unchanged: true, FarmID: f.FarmID, SchemaVersion: f.SchemaVersion, Revision: f.Revision, ServerTime: f.ServerTime, LastSimulatedAt: f.LastSimulatedAt, NatureReady: f.NatureReady, ModeCommandsBound: f.ModeCommandsBound}
}
func (v FarmViewResult) current(h *HTTP, a Auth, s FarmViewScope, revision int64) error {
	b, e := h.viewBinding(a, s)
	if e != nil {
		return e
	}
	if b != v.binding {
		return ErrIdentity
	}
	if revision < s.RevisionFloor {
		return ErrResponse
	}
	return nil
}

// AcceptFull validates and applies the exact decoded full, using a detached
// snapshot copy. A failed callback never yields a proof. Call even without a
// valid response token to apply the full; nil proof means next read stays full.
func (v FarmViewResult) AcceptFull(h *HTTP, a Auth, s FarmViewScope, validateAndApply func(Farm) error) (*ValidatedFarmView, error) {
	f, ok := v.Full()
	if !ok || validateAndApply == nil {
		return nil, ErrResponse
	}
	if e := v.current(h, a, s, f.Revision); e != nil {
		return nil, e
	}
	if e := validateAndApply(f); e != nil {
		return nil, e
	}
	if !s.eligible() || !protocol.ValidFarmViewToken(v.token) {
		return nil, nil
	}
	return &ValidatedFarmView{v.binding, v.token, viewMetadata(*v.full)}, nil
}

// AcceptUnchanged must receive the current applied proof (the one provided
// to FarmView), not an older copy. The caller applies current metadata only;
// this method has no state mutation or fallback to a reconstructed snapshot.
func (v FarmViewResult) AcceptUnchanged(h *HTTP, a Auth, s FarmViewScope, current *ValidatedFarmView, applyMetadata func(protocol.FarmUnchangedResponse) error) (*ValidatedFarmView, error) {
	m, ok := v.Unchanged()
	if !ok || !s.eligible() || current == nil || current != v.prior || applyMetadata == nil || s.RevisionFloor != m.Revision {
		return nil, ErrResponse
	}
	if e := v.current(h, a, s, m.Revision); e != nil {
		return nil, e
	}
	if e := applyMetadata(m); e != nil {
		return nil, e
	}
	return &ValidatedFarmView{v.binding, v.token, m}, nil
}

// Explicit required tags distinguish missing false/zero from actual values.
type farmUnchangedWire struct {
	Unchanged         bool      `json:"unchanged" required:"true"`
	NatureReady       bool      `json:"nature_ready" required:"true"`
	ModeCommandsBound bool      `json:"mode_commands_bound" required:"true"`
	FarmID            string    `json:"farm_id" required:"true"`
	SchemaVersion     int       `json:"schema_version" required:"true"`
	Revision          int64     `json:"revision" required:"true"`
	ServerTime        time.Time `json:"server_time" required:"true"`
	LastSimulatedAt   time.Time `json:"last_simulated_at" required:"true"`
}

func decodeUnchanged(raw []byte) (protocol.FarmUnchangedResponse, bool) {
	var w farmUnchangedWire
	if len(raw) > maxResponseMetadata || protocol.DecodeResponseJSON(bytes.NewReader(raw), maxResponseMetadata, &w) != nil || !w.Unchanged || !validWireID(w.FarmID) || w.SchemaVersion <= 0 || w.Revision < 0 || !validUTC(w.ServerTime) || !validUTC(w.LastSimulatedAt) || w.LastSimulatedAt.After(w.ServerTime) {
		return protocol.FarmUnchangedResponse{}, false
	}
	return protocol.FarmUnchangedResponse(w), true
}
func (h *HTTP) FarmView(ctx context.Context, a Auth, s FarmViewScope, prior *ValidatedFarmView) (FarmViewResult, error) {
	return h.readFarmView(ctx, a, s, prior, nil)
}

// FarmViewDelta borrows the immutable applied snapshot for this read only.
// The proof remains metadata-only. Old servers ignore the optional encoding.
func (h *HTTP) FarmViewDelta(ctx context.Context, a Auth, s FarmViewScope, prior *ValidatedFarmView, base Farm) (FarmViewResult, error) {
	return h.readFarmView(ctx, a, s, prior, &base)
}

func (h *HTTP) readFarmView(ctx context.Context, a Auth, s FarmViewScope, prior *ValidatedFarmView, base *Farm) (FarmViewResult, error) {

	binding, e := h.viewBinding(a, s)
	if e != nil {
		return FarmViewResult{}, e
	}
	token := ""
	if s.eligible() {
		token = protocol.FarmViewInit
		if prior != nil && prior.binding == binding && prior.metadata.Revision == s.RevisionFloor && protocol.ValidFarmViewToken(prior.token) {
			token = prior.token
		}
	}
	u := *h.base
	u.Path = protocol.RouteFarm
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if e != nil {
		return FarmViewResult{}, ErrTransport
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.AccessToken)
	if token != "" {
		req.Header.Set(protocol.FarmViewHeader, token)
		if base != nil && len(base.Snapshot) <= protocol.FarmDeltaLimit {
			req.Header.Set(protocol.FarmDeltaHeader, protocol.FarmDeltaVersion)
		}
	}
	res, e := h.http.Do(req)
	if e != nil {
		return FarmViewResult{}, ErrTransport
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 8193))
		return FarmViewResult{}, &Error{res.StatusCode, responseErrorCode(raw)}
	}
	versions := res.Header.Values(protocol.FarmDeltaHeader)
	limit := maxResponse
	if len(versions) > 0 {
		if len(versions) != 1 || versions[0] != protocol.FarmDeltaVersion || base == nil || prior == nil || token != prior.token || prior.binding != binding || base.FarmID != a.FarmID || base.SchemaVersion != prior.metadata.SchemaVersion || base.Revision != prior.metadata.Revision || !base.LastSimulatedAt.Equal(prior.metadata.LastSimulatedAt) {
			return FarmViewResult{}, ErrResponse
		}
		limit = protocol.MaxDeltaBytes
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if e != nil || len(raw) > limit {
		return FarmViewResult{}, ErrResponse
	}
	// A malformed or duplicated response header cannot create proof. Valid
	// full snapshots still display, just as with a legacy/evicted backend.
	values := res.Header.Values(protocol.FarmViewHeader)
	echoed := ""
	if len(values) == 1 && protocol.ValidFarmViewToken(values[0]) {
		echoed = values[0]
	}
	if len(versions) > 0 {
		var ok bool
		raw, ok = protocol.ExpandFarmDelta(raw, *base, token, echoed)
		if !ok {
			return FarmViewResult{}, ErrResponse
		}
	}
	if m, ok := decodeUnchanged(raw); ok {
		if prior == nil || !protocol.ValidFarmViewToken(token) || token != echoed || token != prior.token || prior.binding != binding || m.FarmID != a.FarmID || m.SchemaVersion != prior.metadata.SchemaVersion || m.Revision != prior.metadata.Revision || m.Revision != s.RevisionFloor || !m.LastSimulatedAt.Equal(prior.metadata.LastSimulatedAt) || m.ServerTime.Before(prior.metadata.ServerTime) {
			return FarmViewResult{}, ErrResponse
		}
		return FarmViewResult{binding: binding, unchanged: &m, prior: prior, token: echoed}, nil
	}
	var f Farm
	if decodeResponse(raw, &f) != nil {
		return FarmViewResult{}, ErrResponse
	}
	if f.FarmID != a.FarmID {
		return FarmViewResult{}, ErrIdentity
	}
	if f.Revision < s.RevisionFloor || prior != nil && prior.binding == binding && (f.Revision < prior.metadata.Revision || f.ServerTime.Before(prior.metadata.ServerTime)) {
		return FarmViewResult{}, ErrResponse
	}
	if !s.eligible() {
		echoed = ""
	}
	return FarmViewResult{binding: binding, full: &f, token: echoed}, nil
}
