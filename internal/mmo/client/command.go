package client

import (
	"bytes"
	"context"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"errors"
	"math"
	"net/http"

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
	if err := validateCommandReceipt(q, out); err != nil {
		return protocol.CommandResponse{}, err
	}
	return out, nil
}

// V1/M1 receipts are terminal only. Pending arm/release ACKs are not
// CommandResponses and must not be accepted as economic commits.
type singleTileResultV1 struct {
	Affected int `json:"affected" required:"true"`
}
type harvestResultV1 struct {
	Affected int `json:"affected" required:"true"`
	ItemID   int `json:"item_id" required:"true"`
	Quantity int `json:"quantity" required:"true"`
}

func validateCommandReceipt(q protocol.CommandRequest, receipt protocol.CommandResponse) error {
	if q.ExpectedRevision < 0 || q.ExpectedRevision == math.MaxInt64 ||
		receipt.Revision != q.ExpectedRevision+1 || !validUTC(receipt.ServerTime) {
		return ErrResponse
	}
	switch q.Type {
	case protocol.CommandSow, protocol.CommandWater:
		var v singleTileResultV1
		if protocol.DecodeResponseJSON(bytes.NewReader(receipt.Result), 4096, &v) != nil || v.Affected != 1 {
			return ErrResponse
		}
	case protocol.CommandHarvest:
		var v harvestResultV1
		if protocol.DecodeResponseJSON(bytes.NewReader(receipt.Result), 4096, &v) != nil || v.Affected != 1 {
			return ErrResponse
		}
		// Validate the item/yield pair against the shared V12 rules, not
		// arbitrary positive values. The receipt remains server-owned.
		item := r.FarmItem(v.ItemID)
		valid := false
		for _, crop := range r.Crops() {
			if r.ProduceItem(crop) == item {
				valid = true
				break
			}
		}
		rules := r.State{Version: r.UnitEconomySaveVersion, UnitEconomy: true}
		if !valid || v.Quantity != rules.ItemYield(item) || v.Quantity <= 0 {
			return ErrResponse
		}
	case protocol.CommandShip, protocol.CommandWithdrawShip:
		return validateShipmentReceipt(q, receipt.Result)
	default:
		return ErrResponse
	}
	return nil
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

// A recognized terminal rejection requires both the exact status and code.
// A proxy/malformed/unknown 4xx is not evidence that no commit occurred.
func terminalCommand(err error) bool {
	var he *Error
	if !errors.As(err, &he) {
		return false
	}
	switch protocol.ErrorCode(he.Code) {
	case protocol.CodeForbidden:
		return he.Status == http.StatusForbidden
	case protocol.CodeStaleRevision, protocol.CodeRequestConflict, protocol.CodeBagFull:
		return he.Status == http.StatusConflict
	case protocol.CodeInvalidAction, protocol.CodeInvalidRequest, protocol.CodeInvalidJSON:
		return he.Status == http.StatusBadRequest
	case protocol.CodeRequestTooLarge:
		return he.Status == http.StatusRequestEntityTooLarge
	default:
		return false
	}
}
func uncertain4xx(err error) bool {
	var he *Error
	return errors.As(err, &he) && he.Status >= 400 && he.Status < 500 && !terminalCommand(err) &&
		!(he.Status == http.StatusTooManyRequests && he.Code == string(protocol.CodeRateLimited))
}

// ExecuteCommand uses the same UUID/payload/revision through refresh and
// retry. It never mutates a local State or writes a local save. The receipt
// is authoritative; after a successful POST only GET is retried.
func ExecuteCommand(ctx context.Context, api CommandAPI, a Auth, q protocol.CommandRequest) CommandOutcome {
	out := CommandOutcome{Auth: a}
	if !validAuth(a) {
		out.Auth = Auth{}
		out.CommandErr = ErrResponse
		out.RetrySame = true
		return out
	}
	// Do not lend adapters the retained payload's backing array. Refresh/
	// replay must use the original immutable bytes, even if an adapter
	// accidentally edits a request value.
	post := func(token string) (protocol.CommandResponse, error) {
		copyQ := q
		copyQ.Payload = bytes.Clone(q.Payload)
		return api.Command(ctx, token, copyQ)
	}
	receipt, err := post(a.AccessToken)
	if IsUnauthenticated(err) {
		b, e := api.Refresh(ctx, a.RefreshToken)
		if e != nil {
			out.Auth = Auth{}
			out.CommandErr = e
			out.RetrySame = true
			return out
		}
		if !validAuth(b) || b.Account != a.Account || b.FarmID != a.FarmID {
			out.Auth = Auth{}
			out.CommandErr = ErrIdentity
			out.RetrySame = true
			return out
		}
		out.Auth = b
		receipt, err = post(b.AccessToken)
		if IsUnauthenticated(err) {
			out.Auth = Auth{}
			out.CommandErr = err
			out.RetrySame = true
			return out
		}
	}
	if err == nil {
		// CommandAPI adapters are not trusted merely because HTTP validated.
		err = validateCommandReceipt(q, receipt)
	}
	if err != nil {
		out.CommandErr = err
		out.RetrySame = !terminalCommand(err)
		// Unknown 4xx requires a fresh read, but still retain exact intent.
		// Transport/malformed receipt retries the original POST directly.
		if out.RetrySame && !uncertain4xx(err) {
			return out
		}
		var he *Error
		if errors.As(err, &he) && he.Status == http.StatusForbidden && terminalCommand(err) {
			return out
		}
	} else {
		out.Receipt = &receipt
	}
	// Refresh the validated snapshot after a receipt or terminal rejection,
	// and reconcile an unknown 4xx without resolving its intent. Do not alter a command's expected revision and resend it.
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
