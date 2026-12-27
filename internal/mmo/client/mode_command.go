package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// Every fresh plain M2 command carries exactly its current live mode
// generation. Headerless retry is receipt-only on the reviewed bound server.
// M1's legacy CommandAPI remains separate; never silently downgrade M2.
type ModeCommandScope uint8

const (
	ModeFarm ModeCommandScope = iota + 1
	ModeTown
)

var ErrModeNotReady = errors.New("mode command lease not ready")

// modePreflightError is positive local evidence that no command POST was
// started. An older uncertain intent must nevertheless retain its receipt
// recovery state when a later preflight fails.
type modePreflightError struct{ cause error }

func (e *modePreflightError) Error() string { return e.cause.Error() }
func (e *modePreflightError) Unwrap() error { return e.cause }
func modePreflight(err error) error         { return &modePreflightError{cause: err} }
func modeNotSent(err error) bool {
	var e *modePreflightError
	return errors.As(err, &e)
}

// A previously loaded capability cannot authorize a new request against a
// possibly replaced HTTP server. Read current owner metadata, then recheck
// the original live socket (never substitute a replacement generation).
func (h *HTTP) verifyCurrentMode(ctx context.Context, a Auth, revision *int64) error {
	if _, e := h.verifyIndoorIdentity(ctx, a); e != nil {
		return modePreflight(e)
	}
	f, e := h.Farm(ctx, a.AccessToken)
	if e != nil {
		return modePreflight(e)
	}
	if f.FarmID != a.FarmID || !f.ModeCommandsBound || (revision != nil && f.Revision != *revision) {
		return modePreflight(ErrModeNotReady)
	}
	return nil
}

type ModeCommandIntent struct {
	owner, farm string
	scope       ModeCommandScope
	request     protocol.CommandRequest
}

func NewModeCommandIntent(a Auth, loaded Loaded, scope ModeCommandScope, q protocol.CommandRequest) (ModeCommandIntent, error) {
	if !validAuth(a) || loaded.Profile.Account != a.Account || loaded.Profile.FarmID != a.FarmID || loaded.Farm.FarmID != a.FarmID || !loaded.Farm.ModeCommandsBound || protocol.IsTimedTool(string(q.Type)) {
		return ModeCommandIntent{}, ErrResponse
	}
	loc := domain.LocationsForCommand(q.Type)
	if !(scope == ModeFarm && (loc == domain.LocationFarm || loc == domain.LocationJournal) || scope == ModeTown && (loc == domain.LocationTown || loc == domain.LocationJournal)) {
		return ModeCommandIntent{}, ErrResponse
	}
	raw, e := json.Marshal(q)
	if e != nil {
		return ModeCommandIntent{}, ErrResponse
	}
	if _, e = protocol.DecodeCommand(bytes.NewReader(raw)); e != nil {
		return ModeCommandIntent{}, ErrResponse
	}
	q.Payload = bytes.Clone(q.Payload)
	return ModeCommandIntent{a.Account.ID, a.FarmID, scope, q}, nil
}
func (i ModeCommandIntent) Request() protocol.CommandRequest {
	q := i.request
	q.Payload = bytes.Clone(q.Payload)
	return q
}
func (i ModeCommandIntent) valid(a Auth) bool {
	return validAuth(a) && i.owner == a.Account.ID && i.farm == a.FarmID && i.request.RequestID != "" && (i.scope == ModeFarm || i.scope == ModeTown)
}

type ModeCommandAPI interface {
	API
	CommandFarmMode(context.Context, Auth, *FarmSocket, ModeCommandIntent) (protocol.CommandResponse, error)
	CommandTownMode(context.Context, Auth, *TownConnection, ModeCommandIntent) (protocol.CommandResponse, error)
	ReplayModeCommand(context.Context, Auth, ModeCommandIntent) (protocol.CommandResponse, error)
}

var _ ModeCommandAPI = (*HTTP)(nil)

func (h *HTTP) modePost(ctx context.Context, a Auth, i ModeCommandIntent, header string, generation uint64) (protocol.CommandResponse, error) {
	q := i.Request()
	raw, e := h.indoorPost(ctx, a, protocol.RouteFarmCommands, header, generation, q, http.StatusOK)
	if e != nil {
		return protocol.CommandResponse{}, e
	}
	var receipt protocol.CommandResponse
	if e = decodeResponse(raw, &receipt); e != nil {
		return protocol.CommandResponse{}, e
	}
	if e = validateCommandReceipt(q, receipt); e != nil {
		return protocol.CommandResponse{}, e
	}
	return receipt, nil
}
func (h *HTTP) CommandFarmMode(ctx context.Context, a Auth, s *FarmSocket, i ModeCommandIntent) (protocol.CommandResponse, error) {
	if !i.valid(a) || i.scope != ModeFarm {
		return protocol.CommandResponse{}, modePreflight(ErrIdentity)
	}
	gen, e := h.farmIndoorGeneration(a, s, i.request.ExpectedRevision)
	if e != nil {
		return protocol.CommandResponse{}, modePreflight(e)
	}
	if e = h.verifyCurrentMode(ctx, a, &i.request.ExpectedRevision); e != nil {
		return protocol.CommandResponse{}, e
	}
	again, e := h.farmIndoorGeneration(a, s, i.request.ExpectedRevision)
	if e != nil || again != gen {
		return protocol.CommandResponse{}, modePreflight(ErrModeNotReady)
	}
	return h.modePost(ctx, a, i, protocol.FarmGenerationHeader, gen)
}
func (h *HTTP) townCommandGeneration(a Auth, c *TownConnection) (uint64, error) {
	if !validAuth(a) || c == nil || c.origin != h {
		return 0, ErrModeNotReady
	}
	digest, e := auth.DigestToken(a.AccessToken)
	if e != nil || digest != c.accessDigest {
		return 0, ErrIdentity
	}
	lease, ok := c.FishingModeLease()
	if !ok || lease.TownGeneration == 0 {
		return 0, ErrModeNotReady
	}
	f := c.latest.Load()
	now := time.Now()
	if f == nil || f.Generation != c.Generation() || f.Snapshot.ChannelID != c.joined.ChannelID || f.Self.PublicActorID != c.joined.PublicActorID || f.Self.Motion != protocol.MotionIdle || f.Received.IsZero() || now.Before(f.Received) || now.Sub(f.Received) > time.Second {
		return 0, ErrModeNotReady
	}
	return lease.TownGeneration, nil
}

// FishingTownWitness provides the exact currently authenticated, fresh idle
// town pose for a specialized native fishing intent. A stale/closed socket
// cannot grant a lease and the caller must compare its captured feet/facing.
func (h *HTTP) FishingTownWitness(a Auth, c *TownConnection) (protocol.TownPeer, FishingLease, bool) {
	gen, e := h.townCommandGeneration(a, c)
	if e != nil {
		return protocol.TownPeer{}, FishingLease{}, false
	}
	f := c.latest.Load()
	if f == nil || f.Generation != c.Generation() || f.Snapshot.ChannelID != c.joined.ChannelID || f.Self.PublicActorID != c.joined.PublicActorID || f.Self.Motion != protocol.MotionIdle || f.Received.IsZero() {
		return protocol.TownPeer{}, FishingLease{}, false
	}
	now := time.Now()
	if now.Before(f.Received) || now.Sub(f.Received) > time.Second {
		return protocol.TownPeer{}, FishingLease{}, false
	}
	return f.Self, FishingLease{TownGeneration: gen}, true
}

func (h *HTTP) CommandTownMode(ctx context.Context, a Auth, c *TownConnection, i ModeCommandIntent) (protocol.CommandResponse, error) {
	if !i.valid(a) || i.scope != ModeTown {
		return protocol.CommandResponse{}, modePreflight(ErrIdentity)
	}
	gen, e := h.townCommandGeneration(a, c)
	if e != nil {
		return protocol.CommandResponse{}, modePreflight(e)
	}
	if e = h.verifyCurrentMode(ctx, a, &i.request.ExpectedRevision); e != nil {
		return protocol.CommandResponse{}, e
	}
	again, e := h.townCommandGeneration(a, c)
	if e != nil || again != gen {
		return protocol.CommandResponse{}, modePreflight(ErrModeNotReady)
	}
	return h.modePost(ctx, a, i, protocol.TownGenerationHeader, gen)
}

// ReplayModeCommand is intentionally headerless and requires the reviewed
// bound server capability (the shell checks it before enabling this API).
// No replacement connection or recaptured pose can rearm a prior intent.
func (h *HTTP) ReplayModeCommand(ctx context.Context, a Auth, i ModeCommandIntent) (protocol.CommandResponse, error) {
	if !i.valid(a) {
		return protocol.CommandResponse{}, modePreflight(ErrIdentity)
	}
	// Current bound capability is required even after refresh/reconnect,
	// but historical receipt reads must not require the old revision.
	if e := h.verifyCurrentMode(ctx, a, nil); e != nil {
		return protocol.CommandResponse{}, e
	}
	return h.Command(ctx, a.AccessToken, i.Request())
}
func ExecuteModeCommand(ctx context.Context, api ModeCommandAPI, a Auth, i ModeCommandIntent, farm *FarmSocket, town *TownConnection, replay bool) CommandOutcome {
	if !i.valid(a) {
		return CommandOutcome{Auth: Auth{}, RetrySame: replay, CommandErr: ErrIdentity}
	}
	return executeCommandOutcome(ctx, api, a, i.Request(), true, replay, func(current Auth, refreshed bool) (protocol.CommandResponse, error) {
		if replay || refreshed {
			return api.ReplayModeCommand(ctx, current, i)
		}
		if i.scope == ModeFarm {
			return api.CommandFarmMode(ctx, current, farm, i)
		}
		return api.CommandTownMode(ctx, current, town, i)
	})
}
