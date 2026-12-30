package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

var ErrActionLeaseExhausted = errors.New("MMO action lease exhausted")

// ActionFailure is sanitized protocol metadata. A generic error is not evidence
// of a terminal outcome. Only the exact original ARM rejection proof, verified
// by the bound transport and tracker, can bypass status reconciliation.
type ActionFailure struct {
	Status   int
	Code     string
	RetryAt  time.Time
	armProof string // transport-verified only; never set by generic error decode
}

func (a *ActionFailure) Error() string { return "MMO action unavailable" }
func (a *ActionFailure) Unwrap() error {
	if a.Status == http.StatusConflict && a.Code == "ACTION_LEASE_EXHAUSTED" {
		return ErrActionLeaseExhausted
	}
	return nil
}
func decodeFarmActionError(status int, raw []byte) error {
	var envelope struct {
		Error json.RawMessage `json:"error" required:"true"`
	}
	var payload struct {
		Code    string `json:"code" required:"true"`
		Message string `json:"message" required:"true"`
		RetryAt string `json:"retry_at,omitempty"`
	}
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), 8192, &envelope) == nil && protocol.DecodeResponseJSON(bytes.NewReader(envelope.Error), 8192, &payload) == nil {
		var fields map[string]json.RawMessage
		if json.Unmarshal(envelope.Error, &fields) != nil {
			return &Error{Status: status, Code: "HTTP_ERROR"}
		}
		_, retryAtPresent := fields["retry_at"]
		switch payload.Code {
		case "INVALID_ACTION":
			if status == http.StatusBadRequest && !retryAtPresent {
				return &ActionFailure{Status: status, Code: payload.Code}
			}
		case "ACTION_LEASE_EXHAUSTED", "ACTION_BUSY", "CADENCE_REQUIRED", "BAG_FULL":
			if status == http.StatusConflict && !retryAtPresent {
				return &ActionFailure{Status: status, Code: payload.Code}
			}
		case "ACTION_COOLDOWN":
			if v, e := time.Parse(time.RFC3339Nano, payload.RetryAt); status == http.StatusConflict && e == nil && validUTC(v) {
				return &ActionFailure{Status: status, Code: payload.Code, RetryAt: v}
			}
		}
	}
	return &Error{Status: status, Code: responseErrorCode(raw)}
}

// A proxy/generic HTTP status, old server, duplicated header, or
// proof for a different request/lease is deliberately ambiguous.
func decodeBoundFarmActionError(status int, raw []byte, headers http.Header, t CadenceTicket) error {
	err := decodeFarmActionError(status, raw)
	var failure *ActionFailure
	if t.Operation == CadenceArm && errors.As(err, &failure) {
		values := headers.Values(protocol.FarmArmRejectedHeader)
		if proof := protocol.FarmArmRejectionProof(protocol.ToolActionRequest(t.Intent), t.Lease.Generation, protocol.ErrorCode(failure.Code)); proof != "" && len(values) == 1 && values[0] == proof {
			failure.armProof = proof
		}
	}
	return err
}

// BoundFarmActions is attached to a particular actual socket and token,
// not synthesized from a successful GET or a refreshed login alone.
type BoundFarmActions struct {
	http   *HTTP
	socket *FarmSocket
	auth   Auth
}
type FarmActionBinder interface {
	BindFarmActions(*FarmSocket, Auth) (CadenceTransport, error)
}

func (h *HTTP) BindFarmActions(socket *FarmSocket, a Auth) (CadenceTransport, error) {
	if socket == nil || socket.origin != h || !validAuth(a) {
		return nil, ErrResponse
	}
	digest, e := auth.DigestToken(a.AccessToken)
	if e != nil || digest != socket.accessDigest {
		return nil, ErrIdentity
	}
	l, ok := socket.CadenceLease()
	if !ok || l.AccountID != a.Account.ID || l.FarmID != a.FarmID {
		return nil, ErrIdentity
	}
	return &BoundFarmActions{http: h, socket: socket, auth: a}, nil
}
func (b *BoundFarmActions) CadenceLease() (CadenceLease, bool) {
	if b == nil || b.socket == nil {
		return CadenceLease{}, false
	}
	l, ok := b.socket.CadenceLease()
	return l, ok && l.AccountID == b.auth.Account.ID && l.FarmID == b.auth.FarmID
}
func (b *BoundFarmActions) SendCadence(ctx context.Context, t CadenceTicket) ([]byte, error) {
	l, ok := b.CadenceLease()
	if !ok || l != t.Lease {
		return nil, ErrTransport
	}
	switch t.Operation {
	case CadenceArm, CadenceRelease, CadenceStatus, CadenceCancel:
	default:
		return nil, ErrResponse
	}
	q := protocol.ToolActionRequest(t.Intent)
	data, e := json.Marshal(q)
	if e != nil {
		return nil, ErrResponse
	}
	if _, e = protocol.DecodeToolAction(bytes.NewReader(data)); e != nil {
		return nil, ErrResponse
	}
	if b.socket.v3 != nil {
		// Status is always HTTP unless this exact socket already received a
		// correlated committed receipt. Never replay an uncertain ARM by HTTP.
		if t.Operation == CadenceStatus {
			if raw := b.socket.takeFarmV3Receipt(t.Intent); raw != nil {
				return raw, nil
			}
		} else if t.Operation == CadenceArm || b.socket.hasFarmV3Intent(t.Intent) {
			return b.socket.sendFarmV3(ctx, t)
		} else if t.Operation != CadenceCancel {
			return nil, ErrTransport
		}
		// An original intent not sent on this socket (e.g. never-sent
		// ARM tombstone) may still need authoritative cancellation by HTTP.

	}
	u := *b.http.base
	switch t.Operation {
	case CadenceArm:
		u.Path = protocol.RouteFarmActionArm
	case CadenceRelease:
		u.Path = protocol.RouteFarmActionRelease
	case CadenceStatus:
		u.Path = protocol.RouteFarmActionStatus
	case CadenceCancel:
		u.Path = protocol.RouteFarmActionCancel
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(data))
	if e != nil {
		return nil, ErrTransport
	}
	req.Header.Set("Authorization", "Bearer "+b.auth.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set(protocol.FarmGenerationHeader, strconv.FormatUint(l.Generation, 10))
	// No automatic refresh/repost: token replacement does not confer a
	// live movement lease. The caller retains the UUID and uses status
	// only after reacquiring an actual authenticated connection.
	res, e := b.http.http.Do(req)
	if e != nil {
		return nil, ErrTransport
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		raw, readErr := io.ReadAll(io.LimitReader(res.Body, 8193))
		if readErr != nil || len(raw) > 8192 {
			return nil, ErrResponse
		}
		return nil, decodeBoundFarmActionError(res.StatusCode, raw, res.Header, t)
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, maxResponseMetadata+1))
	if e != nil || len(raw) == 0 || len(raw) > maxResponseMetadata {
		return nil, ErrResponse
	}
	return raw, nil
}
