package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// CommandAPI is separate from the account/bootstrap API, allowing M1-only
// mocks to remain small and preventing local command execution fallback.
type CommandAPI interface {
	API
	Command(context.Context, string, protocol.CommandRequest) (protocol.CommandResponse, error)
}

// NewCommand constructs a single immutable intent. Preserve the returned
// value on uncertain delivery; never generate another UUID for a retry.
func NewCommand(revision int64, kind protocol.CommandType, row, col int, crop uint8) (protocol.CommandRequest, error) {
	if revision < 0 || revision == math.MaxInt64 || row < 0 || row >= protocol.FarmRows || col < 0 || col >= protocol.FarmCols {
		return protocol.CommandRequest{}, errors.New("invalid command target/revision")
	}
	var payload any
	switch kind {
	case protocol.CommandSow:
		if crop > protocol.MaxCropID {
			return protocol.CommandRequest{}, errors.New("invalid crop ID")
		}
		payload = protocol.SowPayload{Row: row, Col: col, CropID: crop}
	case protocol.CommandWater, protocol.CommandHarvest:
		payload = protocol.TilePayload{Row: row, Col: col}
	default:
		return protocol.CommandRequest{}, errors.New("unsupported command")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return protocol.CommandRequest{}, err
	}
	id, err := auth.GenerateUUID()
	if err != nil {
		return protocol.CommandRequest{}, err
	}
	return protocol.CommandRequest{RequestID: id, ExpectedRevision: revision, Type: kind, Payload: raw}, nil
}

func (h *HTTP) Command(ctx context.Context, token string, q protocol.CommandRequest) (protocol.CommandResponse, error) {
	if q.ExpectedRevision < 0 || q.ExpectedRevision == math.MaxInt64 {
		return protocol.CommandResponse{}, ErrResponse
	}
	var out protocol.CommandResponse
	if err := h.request(ctx, "POST", protocol.RouteFarmCommands, token, q, &out); err != nil {
		return protocol.CommandResponse{}, err
	}
	raw := bytes.TrimSpace(out.Result)
	if out.Revision != q.ExpectedRevision+1 || out.ServerTime.IsZero() || len(raw) == 0 || raw[0] != '{' {
		return protocol.CommandResponse{}, ErrResponse
	}
	return out, nil
}

// CommandOutcome distinguishes an unacknowledged command from an accepted
// command whose follow-up read failed. Only the former may retry the POST.
type CommandOutcome struct {
	Auth       Auth
	Loaded     Loaded
	Receipt    *protocol.CommandResponse
	RetrySame  bool
	CommandErr error
	ReadErr    error
}

func uncertainCommand(err error) bool {
	if errors.Is(err, ErrTransport) || errors.Is(err, ErrResponse) {
		return true
	}
	var he *Error
	return errors.As(err, &he) && (he.Status >= 500 || he.Status == 429 || he.Status == 408)
}
func commandNeedsRead(err error) bool {
	var he *Error
	return errors.As(err, &he) && (he.Code == string(protocol.CodeStaleRevision) || he.Code == string(protocol.CodeRequestConflict))
}

// ExecuteCommand uses the same UUID/payload/revision through refresh and
// retry. It never mutates a local State or writes a local save. The receipt
// is authoritative; after a successful POST only GET is retried.
func ExecuteCommand(ctx context.Context, api CommandAPI, a Auth, q protocol.CommandRequest) CommandOutcome {
	out := CommandOutcome{Auth: a}
	if !validAuth(a) {
		out.Auth = Auth{}
		out.CommandErr = ErrResponse
		return out
	}
	receipt, err := api.Command(ctx, a.AccessToken, q)
	if IsUnauthenticated(err) {
		b, e := api.Refresh(ctx, a.RefreshToken)
		if e != nil {
			out.Auth = Auth{}
			out.CommandErr = e
			return out
		}
		if !validAuth(b) || b.Account != a.Account || b.FarmID != a.FarmID {
			out.Auth = Auth{}
			out.CommandErr = ErrIdentity
			return out
		}
		out.Auth = b
		receipt, err = api.Command(ctx, b.AccessToken, q)
		if IsUnauthenticated(err) {
			out.Auth = Auth{}
			out.CommandErr = err
			return out
		}
	}
	if err != nil {
		out.CommandErr = err
		out.RetrySame = uncertainCommand(err)
		if !commandNeedsRead(err) {
			return out
		}
	} else {
		out.Receipt = &receipt
	}
	// Refresh the validated snapshot after receipt, or after explicit stale
	// rejection. Do not alter a command's expected revision and resend it.
	var loaded Loaded
	out.Auth, loaded, out.ReadErr = Fetch(ctx, api, out.Auth)
	if out.ReadErr != nil {
		return out
	}
	if out.Receipt != nil && loaded.Farm.Revision < out.Receipt.Revision {
		out.ReadErr = ErrResponse
		return out
	}
	out.Loaded = loaded
	return out
}
