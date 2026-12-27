package server

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
)

// NewIntegratedHandler wires the real domain and authentication services to a
// shared repository. Only the server can create farm state or choose its clock.
func NewIntegratedHandler(repo auth.Repository, clock realtime.ClockSource, opts auth.ServiceOptions) (*Handler, error) {
	return newIntegratedHandler(repo, clock, opts, nil)
}

func newIntegratedHandler(repo auth.Repository, clock realtime.ClockSource, opts auth.ServiceOptions, cadence *farmservice.CadenceOptions) (*Handler, error) {
	if repo == nil || clock == nil {
		return nil, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	opts.Now = clock.Now
	as, err := auth.NewService(repo, func(ctx context.Context, now time.Time) (storage.Snapshot, error) {
		farm, err := domain.NewFarm(ctx, now.UTC())
		if err != nil {
			return storage.Snapshot{}, err
		}
		return storage.Snapshot{SchemaVersion: farm.SchemaVersion, LastSimulatedAt: farm.LastSimulatedAt, Data: farm.Data}, nil
	}, opts)
	if err != nil {
		return nil, mapAuthError(err)
	}
	var fs *farmservice.Service
	if cadence == nil {
		fs, err = farmservice.New(repo, clock)
	} else {
		fs, err = farmservice.NewWithCadence(repo, clock, *cadence)
	}
	if err != nil {
		return nil, mapFarmError(err)
	}
	return NewHandler(authAdapter{as}, farmAdapter{fs}), nil
}

type authAdapter struct{ service *auth.Service }

func (a authAdapter) Register(ctx context.Context, peer string, req protocol.RegisterRequest) (protocol.AuthResponse, error) {
	v, err := a.service.Register(ctx, peer, req.Username, req.Password)
	return authResponse(v), mapAuthError(err)
}
func (a authAdapter) Login(ctx context.Context, peer string, req protocol.LoginRequest) (protocol.AuthResponse, error) {
	v, err := a.service.Login(ctx, peer, req.Username, req.Password)
	return authResponse(v), mapAuthError(err)
}
func (a authAdapter) Refresh(ctx context.Context, peer string, req protocol.RefreshRequest) (protocol.AuthResponse, error) {
	v, err := a.service.Refresh(ctx, peer, req.RefreshToken)
	return authResponse(v), mapAuthError(err)
}
func (a authAdapter) Authenticate(ctx context.Context, token string) (Principal, error) {
	id, err := a.service.Authenticate(ctx, token)
	if err != nil {
		return Principal{}, mapAuthError(err)
	}
	info, err := a.service.Profile(ctx, id.AccountID)
	if err != nil {
		return Principal{}, mapAuthError(err)
	}
	if info.AccountID != id.AccountID {
		return Principal{}, protocol.ErrorFor(protocol.CodeInternal)
	}
	return Principal{AccountID: id.AccountID, SessionID: id.SessionID, Username: info.Username, FarmID: info.FarmID}, nil
}
func (a authAdapter) Logout(ctx context.Context, token string) (RevokedSession, error) {
	id, err := a.service.LogoutIdentity(ctx, token)
	return RevokedSession{AccountID: id.AccountID, SessionID: id.SessionID}, mapAuthError(err)
}

func authResponse(r auth.AuthResult) protocol.AuthResponse {
	return protocol.AuthResponse{
		AccessToken: r.AccessToken, AccessExpiresAt: r.AccessExpiresAt.UTC(),
		RefreshToken: r.RefreshToken, RefreshExpiresAt: r.RefreshExpiresAt.UTC(),
		Account: protocol.Account{ID: r.AccountID, Username: r.Username}, FarmID: r.FarmID,
	}
}

func mapAuthError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, auth.ErrInvalidRegistration):
		return protocol.ErrorFor(protocol.CodeInvalidRequest)
	case errors.Is(err, auth.ErrInvalidCredentials):
		return protocol.ErrorFor(protocol.CodeInvalidCredentials)
	case errors.Is(err, auth.ErrUsernameTaken):
		return protocol.ErrorFor(protocol.CodeUsernameTaken)
	case errors.Is(err, auth.ErrUnauthenticated):
		return protocol.ErrorFor(protocol.CodeUnauthenticated)
	case errors.Is(err, auth.ErrRateLimited):
		return protocol.ErrorFor(protocol.CodeRateLimited)
	case errors.Is(err, auth.ErrUnavailable), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return protocol.ErrorFor(protocol.CodeUnavailable)
	default:
		return protocol.ErrorFor(protocol.CodeInternal)
	}
}

type farmAdapter struct{ service *farmservice.Service }

func (f farmAdapter) Read(ctx context.Context, p Principal) (protocol.FarmResponse, error) {
	r, err := f.service.Read(ctx, p.AccountID, p.FarmID)
	if err != nil {
		return protocol.FarmResponse{}, mapFarmError(err)
	}
	return protocol.FarmResponse{FarmID: r.Snapshot.FarmID, SchemaVersion: r.Snapshot.SchemaVersion, Revision: r.Snapshot.Revision, ServerTime: r.ServerTime.UTC(), LastSimulatedAt: r.Snapshot.LastSimulatedAt.UTC(), Snapshot: json.RawMessage(r.Snapshot.Data)}, nil
}
func (f farmAdapter) Command(ctx context.Context, p Principal, req protocol.CommandRequest) ([]byte, error) {
	r, err := f.service.CommandForSession(ctx, p.AccountID, p.FarmID, p.SessionID, req.RequestID, req.ExpectedRevision, domain.Command{Type: string(req.Type), Payload: req.Payload})
	if err != nil {
		return nil, mapFarmError(err)
	}
	return r.Response, nil
}

func mapFarmError(err error) error {
	var api *protocol.ErrorBody
	if errors.As(err, &api) {
		return protocol.ErrorFor(api.Code)
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, storage.ErrUnauthenticated):
		return protocol.ErrorFor(protocol.CodeUnauthenticated)
	case errors.Is(err, storage.ErrForbidden):
		return protocol.ErrorFor(protocol.CodeForbidden)
	case errors.Is(err, storage.ErrStaleRevision):
		return protocol.ErrorFor(protocol.CodeStaleRevision)
	case errors.Is(err, storage.ErrRequestConflict):
		return protocol.ErrorFor(protocol.CodeRequestConflict)
	case errors.Is(err, farmservice.ErrCadenceRequired):
		return protocol.ErrorFor(protocol.CodeCadenceRequired)
	case errors.Is(err, farmservice.ErrActionLeaseExhausted):
		return protocol.ErrorFor(protocol.CodeActionLeaseExhausted)
	case errors.Is(err, farmservice.ErrActionBusy):
		return protocol.ErrorFor(protocol.CodeActionBusy)
	case errors.Is(err, storage.ErrActionCooldown):
		return protocol.ErrorFor(protocol.CodeActionCooldown)
	case errors.Is(err, domain.ErrInvalidAction), errors.Is(err, storage.ErrInvalid), errors.Is(err, farmservice.ErrActionNotPending):
		return protocol.ErrorFor(protocol.CodeInvalidAction)
	case errors.Is(err, domain.ErrBagFull):
		return protocol.ErrorFor(protocol.CodeBagFull)
	case errors.Is(err, storage.ErrNotFound):
		return protocol.ErrorFor(protocol.CodeNotFound)
	case errors.Is(err, domain.ErrCatchupRequired), errors.Is(err, domain.ErrClockBackwards), errors.Is(err, storage.ErrClockBackwards), errors.Is(err, storage.ErrUnavailable), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return protocol.ErrorFor(protocol.CodeUnavailable)
	default:
		return protocol.ErrorFor(protocol.CodeInternal)
	}
}
