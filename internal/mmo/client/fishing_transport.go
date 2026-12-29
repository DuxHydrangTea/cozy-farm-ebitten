package client

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

const maxFishingResponseBytes = 8 << 10

// FishingLease is a correlation echo, not authorization. It must come from
// the current authenticated server socket, never local stream generation.
// Exactly one mode is permitted. Zero is only for owner receipt recovery
// with the SAME previously issued action/start UUID, revision and intent.
type FishingLease struct {
	FarmGeneration uint64
	TownGeneration uint64
}

func (l FishingLease) valid(recover bool) bool {
	if l.FarmGeneration != 0 && l.TownGeneration != 0 {
		return false
	}
	return l.FarmGeneration != 0 || l.TownGeneration != 0 || recover
}
func (l FishingLease) live() bool { return l.valid(false) }

// FishingReceipt is detached historical evidence, not an inventory delta to
// apply locally. Reconcile an identity-checked authoritative GET at or above
// Revision before presenting any committed entitlement.
type FishingReceipt struct {
	Revision   int64
	ServerTime time.Time
	Raw        json.RawMessage
	Outcome    *FishingOutcome
}
type FishingOutcome struct {
	Rod      bool
	CastID   uint64
	ItemID   int
	Quantity int
	Released bool
}
type FishingStartResult struct {
	Receipt FishingReceipt
	Handle  *protocol.FishingHandleRequest
}
type FishingStatusResult struct {
	Phase   string
	View    *protocol.FishingView
	Catch   *protocol.FishingCatch
	Receipt *FishingReceipt
}

// FishingAPI is an optional native transport. A caller must serialize durable
// mutations by account/farm and retain the exact request on ambiguous errors.
// Never generate a replacement UUID or automatic rearm/retry/refresh. Only
// recover original receipt with identical intent; if a valid same-stream live
// handle cannot be recovered, GET the authoritative pending/serial state.
// Send input transitions with increasing sequence, never rendered frames.
// Cancel/hide on movement, focus loss, socket/lease/account change/logout,
// best-effort Close the exact handle, then reconcile by owned GET. An absent
// status or close failure does not prove no landing. A historical landed
// status is not current entitlement. No method edits local saves or economy.
type FishingAPI interface {
	FishingAction(context.Context, string, FishingLease, protocol.FishingActionRequest) (FishingReceipt, error)
	FishingStart(context.Context, string, FishingLease, protocol.FishingStartRequest) (FishingStartResult, error)
	FishingInput(context.Context, string, FishingLease, protocol.FishingInputRequest) (bool, error)
	FishingStatus(context.Context, string, FishingLease, protocol.FishingHandleRequest, int64, string, *protocol.FishingView) (FishingStatusResult, error)
	FishingClose(context.Context, string, FishingLease, protocol.FishingHandleRequest) error
}

var _ FishingAPI = (*HTTP)(nil)

// DecodeFishingTownLeaseFrame validates the opt-in first text frame. The
// town socket adapter must offer protocol.FishingTownSubprotocol, verify the
// negotiated protocol, and read this frame exactly once BEFORE normal town
// snapshots. Non-opt-in clients do not read a lease frame. Full uint64 avoids
// truncation of the server's opaque correlation value.
func DecodeFishingTownLeaseFrame(raw []byte) (uint64, error) {
	var v struct {
		Type       string `json:"type" required:"true"`
		Generation uint64 `json:"generation" required:"true"`
	}
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), 512, &v) != nil || v.Type != "town_fishing_lease" || v.Generation == 0 {
		return 0, ErrResponse
	}
	// encoding/json uint64 rejects fractions/exponents/negative; strict decoder
	// rejects duplicate, alternate casing, null, or extra fields.
	return v.Generation, nil
}

func fishingEncode(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil || len(raw) > protocol.MaxFishingBodyBytes {
		return nil, ErrResponse
	}
	rd := bytes.NewReader(raw)
	switch v.(type) {
	case protocol.FishingActionRequest:
		_, err = protocol.DecodeFishingAction(rd)
	case protocol.FishingStartRequest:
		_, err = protocol.DecodeFishingStart(rd)
	case protocol.FishingInputRequest:
		_, err = protocol.DecodeFishingInput(rd)
	case protocol.FishingHandleRequest:
		_, err = protocol.DecodeFishingHandle(rd)
	default:
		return nil, ErrResponse
	}
	if err != nil {
		return nil, ErrResponse
	}
	return raw, nil
}

func fishingDecode(raw []byte, dst any) error {
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), maxFishingResponseBytes, dst) != nil {
		return ErrResponse
	}
	return nil
}

func fishingErrorCode(raw []byte) string {
	// Shared whitelist predates fishing; recognize its one additional code
	// with the same closed, bounded envelope. Never include remote messages.
	var v struct {
		Error struct {
			Code    protocol.ErrorCode `json:"code" required:"true"`
			Message string             `json:"message" required:"true"`
		} `json:"error" required:"true"`
	}
	if fishingDecode(raw, &v) == nil && v.Error.Code == protocol.CodeActionBusy {
		return string(v.Error.Code)
	}
	return responseErrorCode(raw)
}

func (h *HTTP) fishingHTTP(ctx context.Context, token, path string, lease FishingLease, input any, recover bool) ([]byte, error) {
	if !lease.valid(recover) {
		return nil, ErrResponse
	}
	if _, err := auth.DigestToken(token); err != nil {
		return nil, ErrResponse
	}
	raw, err := fishingEncode(input)
	if err != nil {
		return nil, err
	}
	u := *h.base
	u.Path = path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(raw))
	if err != nil {
		return nil, ErrTransport
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if lease.FarmGeneration != 0 {
		req.Header.Set(protocol.FarmGenerationHeader, strconv.FormatUint(lease.FarmGeneration, 10))
	}
	if lease.TownGeneration != 0 {
		req.Header.Set(protocol.TownGenerationHeader, strconv.FormatUint(lease.TownGeneration, 10))
	}
	// Disable net/http's replay optimization for POST with a rewindable body.
	req.GetBody = nil
	res, err := h.http.Do(req)
	if err != nil {
		return nil, ErrTransport
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxFishingResponseBytes+1))
	if err != nil || len(b) > maxFishingResponseBytes {
		return nil, ErrResponse
	}
	if res.StatusCode != http.StatusOK {
		if res.StatusCode >= 200 && res.StatusCode < 300 {
			return nil, ErrResponse
		}
		return nil, &Error{Status: res.StatusCode, Code: fishingErrorCode(b)}
	}
	return b, nil
}

func fishingReceipt(raw []byte, rev int64, stamp time.Time) (FishingReceipt, error) {
	if rev < 0 || !validUTC(stamp) {
		return FishingReceipt{}, ErrResponse
	}
	return FishingReceipt{Revision: rev, ServerTime: stamp, Raw: bytes.Clone(raw)}, nil
}
func approvedFishItem(id int) bool {
	return id == int(r.CommonFishItem) || id == int(r.RiverFishItem) || id == int(r.RareFishItem)
}

func decodeFishingAction(raw []byte, req protocol.FishingActionRequest) (FishingReceipt, error) {
	var v struct {
		Revision   int64           `json:"revision" required:"true"`
		ServerTime time.Time       `json:"server_time" required:"true"`
		Outcome    json.RawMessage `json:"outcome" required:"true"`
	}
	if fishingDecode(raw, &v) != nil || v.Revision != req.ExpectedRevision+1 {
		return FishingReceipt{}, ErrResponse
	}
	out, err := fishingReceipt(raw, v.Revision, v.ServerTime)
	if err != nil {
		return FishingReceipt{}, err
	}
	switch req.Action {
	case "introduce":
		var a struct {
			Rod bool `json:"rod" required:"true"`
		}
		if fishingDecode(v.Outcome, &a) != nil || !a.Rod {
			return FishingReceipt{}, ErrResponse
		}
		out.Outcome = &FishingOutcome{Rod: true}
	case "claim":
		var a struct {
			Rod      bool   `json:"rod" required:"true"`
			CastID   uint64 `json:"cast_id" required:"true"`
			ItemID   int    `json:"item_id" required:"true"`
			Quantity int    `json:"quantity" required:"true"`
		}
		if fishingDecode(v.Outcome, &a) != nil || !a.Rod || a.CastID != req.CastID || a.Quantity != 1 || !approvedFishItem(a.ItemID) {
			return FishingReceipt{}, ErrResponse
		}
		out.Outcome = &FishingOutcome{Rod: true, CastID: a.CastID, ItemID: a.ItemID, Quantity: a.Quantity}
	case "release":
		var a struct {
			Rod      bool   `json:"rod" required:"true"`
			CastID   uint64 `json:"cast_id" required:"true"`
			Released bool   `json:"released" required:"true"`
		}
		if fishingDecode(v.Outcome, &a) != nil || !a.Rod || a.CastID != req.CastID || !a.Released {
			return FishingReceipt{}, ErrResponse
		}
		out.Outcome = &FishingOutcome{Rod: true, CastID: a.CastID, Released: true}
	default:
		return FishingReceipt{}, ErrResponse
	}
	return out, nil
}

func (h *HTTP) FishingAction(ctx context.Context, token string, lease FishingLease, req protocol.FishingActionRequest) (FishingReceipt, error) {
	// A new introduction can only occur in town; zero lease is recovery only.
	if req.Action == "introduce" && lease.FarmGeneration != 0 {
		return FishingReceipt{}, ErrResponse
	}
	raw, err := h.fishingHTTP(ctx, token, protocol.RouteFishingAction, lease, req, true)
	if err != nil {
		return FishingReceipt{}, err
	}
	return decodeFishingAction(raw, req)
}

type fishingHandleWire struct {
	StartRequestID string `json:"start_request_id" required:"true"`
	Generation     uint64 `json:"generation" required:"true"`
}

func decodeFishingStart(raw []byte, req protocol.FishingStartRequest, lease FishingLease) (FishingStartResult, error) {
	var env struct {
		Receipt json.RawMessage `json:"receipt" required:"true"`
		Handle  json.RawMessage `json:"handle,omitempty"`
	}
	if fishingDecode(raw, &env) != nil {
		return FishingStartResult{}, ErrResponse
	}
	var rec struct {
		Revision   int64     `json:"revision" required:"true"`
		ServerTime time.Time `json:"server_time" required:"true"`
		Started    bool      `json:"started" required:"true"`
	}
	if fishingDecode(env.Receipt, &rec) != nil || rec.Revision != req.ExpectedRevision+1 || !rec.Started {
		return FishingStartResult{}, ErrResponse
	}
	receipt, err := fishingReceipt(env.Receipt, rec.Revision, rec.ServerTime)
	if err != nil {
		return FishingStartResult{}, err
	}
	out := FishingStartResult{Receipt: receipt}
	if len(env.Handle) != 0 {
		var handle fishingHandleWire
		if fishingDecode(env.Handle, &handle) != nil {
			return FishingStartResult{}, ErrResponse
		}
		a := protocol.FishingHandleRequest{StartRequestID: handle.StartRequestID, Generation: handle.Generation}
		if !lease.live() || a.StartRequestID != req.RequestID {
			return FishingStartResult{}, ErrResponse
		}
		if _, err = fishingEncode(a); err != nil {
			return FishingStartResult{}, err
		}
		out.Handle = &a
	}
	return out, nil
}
func (h *HTTP) FishingStart(ctx context.Context, token string, lease FishingLease, req protocol.FishingStartRequest) (FishingStartResult, error) {
	raw, err := h.fishingHTTP(ctx, token, protocol.RouteFishingStart, lease, req, true)
	if err != nil {
		return FishingStartResult{}, err
	}
	return decodeFishingStart(raw, req, lease)
}
func (h *HTTP) FishingInput(ctx context.Context, token string, lease FishingLease, req protocol.FishingInputRequest) (bool, error) {
	raw, err := h.fishingHTTP(ctx, token, protocol.RouteFishingInput, lease, req, false)
	if err != nil {
		return false, err
	}
	var v struct {
		Accepted bool `json:"accepted" required:"true"`
	}
	if fishingDecode(raw, &v) != nil {
		return false, ErrResponse
	}
	return v.Accepted, nil
}

type fishingViewWire struct {
	Phase           uint8  `json:"phase" required:"true"`
	Spot            string `json:"spot" required:"true"`
	Tick            int64  `json:"tick" required:"true"`
	Deadline        int64  `json:"deadline" required:"true"`
	ReelRound       uint8  `json:"reel_round" required:"true"`
	ReelHits        uint8  `json:"reel_hits" required:"true"`
	ReelTargetStart int64  `json:"reel_target_start" required:"true"`
	ReelTargetEnd   int64  `json:"reel_target_end" required:"true"`
}
type fishingCatchWire struct {
	CastID   uint64 `json:"cast_id" required:"true"`
	Spot     string `json:"spot" required:"true"`
	Species  string `json:"species" required:"true"`
	Quantity int    `json:"quantity" required:"true"`
}

func validFishingSite(spot string, lease FishingLease) bool {
	if lease.TownGeneration != 0 {
		return spot == r.FishingTownPond
	}
	return lease.FarmGeneration != 0 && (spot == r.FishingLakePier || spot == r.FishingRiverBridge)
}

// The server starts the native cast at tick zero and increments by exactly one
// per runtime Tick (domain.FishingRuntime.Tick). Mirror River's public V1
// windows for validation only: fishingSession.Cast wait is 2..5s at 60Hz,
// Advance adds 1.5s bite and 1.5s per standard reel round, and reelTarget
// is the middle third. No client elapsed time advances these deadlines.
const (
	fishingMinWaitTicks   int64 = 120
	fishingMaxWaitTicks   int64 = 300
	fishingBiteTicks      int64 = 90
	fishingReelRoundTicks int64 = 90
	fishingMaxReelRound         = 3
)

// reelHookTick reconstructs the original server-reported round origin, not a
// predicted input or catch. Every subsequent round has the same origin.
func reelHookTick(v protocol.FishingView) int64 {
	return v.Deadline - int64(v.ReelRound)*fishingReelRoundTicks
}

func validFishingView(v protocol.FishingView, lease FishingLease, mode string, prior *protocol.FishingView) bool {
	if (mode != "standard" && mode != "easy") || !validFishingSite(v.Spot, lease) ||
		v.Tick < 0 || v.Deadline <= v.Tick {
		return false
	}
	switch r.FishingPhase(v.Phase) {
	case r.FishingWaiting, r.FishingBite:
		if v.ReelRound != 0 || v.ReelHits != 0 || v.ReelTargetStart != 0 || v.ReelTargetEnd != 0 {
			return false
		}
		if v.Phase == uint8(r.FishingWaiting) {
			if v.Deadline < fishingMinWaitTicks || v.Deadline > fishingMaxWaitTicks {
				return false
			}
		} else {
			if v.Deadline < fishingMinWaitTicks+fishingBiteTicks || v.Deadline > fishingMaxWaitTicks+fishingBiteTicks ||
				v.Tick < v.Deadline-fishingBiteTicks {
				return false
			}
		}
	case r.FishingReeling:
		if mode != "standard" || v.ReelRound < 1 || v.ReelRound > fishingMaxReelRound || v.ReelHits > 1 ||
			v.Deadline < fishingReelRoundTicks || v.Deadline > fishingMaxWaitTicks+fishingBiteTicks-1+fishingMaxReelRound*fishingReelRoundTicks {
			return false
		}
		hook := reelHookTick(v)
		if hook < fishingMinWaitTicks || hook >= fishingMaxWaitTicks+fishingBiteTicks ||
			v.Tick < v.Deadline-fishingReelRoundTicks ||
			v.ReelTargetStart != v.Deadline-60 || v.ReelTargetEnd != v.Deadline-30 ||
			(v.ReelRound == 1 && v.ReelHits != 0 && v.Tick < v.ReelTargetStart) {
			return false
		}
	default:
		return false
	}
	if prior == nil {
		return true
	}
	// The prior frame is a caller-retained validated status for this handle.
	// Validate it too so the public helper cannot accidentally accept an
	// impossible historical shape supplied by a different adapter.
	if !validFishingView(*prior, lease, mode, nil) ||
		v.Spot != prior.Spot || v.Tick < prior.Tick || v.Phase < prior.Phase ||
		v.ReelRound < prior.ReelRound || v.ReelHits < prior.ReelHits ||
		(v.Tick == prior.Tick && v != *prior) {
		return false
	}
	if v.Phase == prior.Phase {
		if v.Phase == uint8(r.FishingReeling) {
			// Exact +90 ticks per round, including when polling skips a round.
			if reelHookTick(v) != reelHookTick(*prior) {
				return false
			}
			if v.ReelHits > prior.ReelHits {
				// An exposed hit requires at least one eligible native target tick
				// after the prior observation. This does not prove a catch.
				possible := false
				for n := int(prior.ReelRound); n <= int(v.ReelRound); n++ {
					deadline := reelHookTick(v) + int64(n)*fishingReelRoundTicks
					lo, hi := deadline-60, deadline-30
					if max(lo, prior.Tick+1) <= min(hi-1, v.Tick) {
						possible = true
						break
					}
				}
				if !possible {
					return false
				}
			}
		} else if v.Deadline != prior.Deadline {
			return false
		}
		return true
	}
	switch r.FishingPhase(prior.Phase) {
	case r.FishingWaiting:
		if v.Phase == uint8(r.FishingBite) {
			return v.Deadline == prior.Deadline+fishingBiteTicks
		}
		// Polling may skip the complete bite window and one or more reel rounds.
		hook := reelHookTick(v)
		return hook >= prior.Deadline && hook < prior.Deadline+fishingBiteTicks
	case r.FishingBite:
		// A fresh hook must be later than the previously observed bite tick and
		// strictly before expiry. Hooking on the first bite tick is valid when
		// the prior snapshot was Waiting, handled above.
		hook := reelHookTick(v)
		return hook > prior.Tick && hook < prior.Deadline
	default:
		return false
	}
}
func validFishingCatch(v protocol.FishingCatch, lease FishingLease) bool {
	if v.CastID == 0 || v.Quantity != 1 || !validFishingSite(v.Spot, lease) {
		return false
	}
	_, ok := r.FishingItemForSpecies(v.Species)
	return ok && (v.Species != "river" || v.Spot == r.FishingRiverBridge)
}
func decodeFishingStatus(raw []byte, lease FishingLease, baseRevision int64, mode string, prior *protocol.FishingView) (FishingStatusResult, error) {
	var env struct {
		Phase   string          `json:"phase" required:"true"`
		View    json.RawMessage `json:"view,omitempty"`
		Catch   json.RawMessage `json:"catch,omitempty"`
		Receipt json.RawMessage `json:"receipt,omitempty"`
	}
	if fishingDecode(raw, &env) != nil {
		return FishingStatusResult{}, ErrResponse
	}
	switch env.Phase {
	case "active":
		if len(env.View) == 0 || len(env.Catch) != 0 || len(env.Receipt) != 0 {
			return FishingStatusResult{}, ErrResponse
		}
		var wire fishingViewWire
		if fishingDecode(env.View, &wire) != nil {
			return FishingStatusResult{}, ErrResponse
		}
		v := protocol.FishingView(wire)
		if !validFishingView(v, lease, mode, prior) {
			return FishingStatusResult{}, ErrResponse
		}
		return FishingStatusResult{Phase: env.Phase, View: &v}, nil
	case "landed":
		if len(env.View) != 0 || len(env.Catch) == 0 || len(env.Receipt) == 0 {
			return FishingStatusResult{}, ErrResponse
		}
		var wire fishingCatchWire
		if fishingDecode(env.Catch, &wire) != nil {
			return FishingStatusResult{}, ErrResponse
		}
		c := protocol.FishingCatch(wire)
		if !validFishingCatch(c, lease) || prior != nil && c.Spot != prior.Spot {
			return FishingStatusResult{}, ErrResponse
		}
		var rec struct {
			Revision   int64     `json:"revision" required:"true"`
			ServerTime time.Time `json:"server_time" required:"true"`
			Landed     bool      `json:"landed" required:"true"`
		}
		if fishingDecode(env.Receipt, &rec) != nil || !rec.Landed || rec.Revision != baseRevision+2 {
			return FishingStatusResult{}, ErrResponse
		}
		receipt, err := fishingReceipt(env.Receipt, rec.Revision, rec.ServerTime)
		if err != nil {
			return FishingStatusResult{}, err
		}
		return FishingStatusResult{Phase: env.Phase, Catch: &c, Receipt: &receipt}, nil
	default:
		return FishingStatusResult{}, ErrResponse
	}
}
func (h *HTTP) FishingStatus(ctx context.Context, token string, lease FishingLease, req protocol.FishingHandleRequest, baseRevision int64, mode string, prior *protocol.FishingView) (FishingStatusResult, error) {
	if baseRevision < 0 || baseRevision >= math.MaxInt64-2 || (mode != "standard" && mode != "easy") {
		return FishingStatusResult{}, ErrResponse
	}
	raw, err := h.fishingHTTP(ctx, token, protocol.RouteFishingStatus, lease, req, false)
	if err != nil {
		return FishingStatusResult{}, err
	}
	return decodeFishingStatus(raw, lease, baseRevision, mode, prior)
}
func (h *HTTP) FishingClose(ctx context.Context, token string, lease FishingLease, req protocol.FishingHandleRequest) error {
	raw, err := h.fishingHTTP(ctx, token, protocol.RouteFishingClose, lease, req, false)
	if err != nil {
		return err
	}
	var v struct {
		Phase string `json:"phase" required:"true"`
	}
	if fishingDecode(raw, &v) != nil || v.Phase != "closed" {
		return ErrResponse
	}
	return nil
}
