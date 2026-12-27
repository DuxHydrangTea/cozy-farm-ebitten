// Package server implements the versioned MMO HTTP edge. Durable state and
// authentication live behind interfaces; a request never chooses its owner.
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

type Principal struct {
	AccountID, SessionID, Username, FarmID string
}

// RevokedSession is returned only after an authenticated, durable logout.
type RevokedSession struct{ AccountID, SessionID string }

type AuthBackend interface {
	Register(context.Context, string, protocol.RegisterRequest) (protocol.AuthResponse, error)
	Login(context.Context, string, protocol.LoginRequest) (protocol.AuthResponse, error)
	Refresh(context.Context, string, protocol.RefreshRequest) (protocol.AuthResponse, error)
	Authenticate(context.Context, string) (Principal, error)
	Logout(context.Context, string) (RevokedSession, error)
}

type FarmBackend interface {
	Read(context.Context, Principal) (protocol.FarmResponse, error)
	// Command returns the full immutable receipt response; a replay must
	// preserve the original server_time and revision byte-for-byte.
	Command(context.Context, Principal, protocol.CommandRequest) ([]byte, error)
}

type Handler struct {
	auth                    AuthBackend
	farm                    FarmBackend
	onLogout                func(RevokedSession)
	logoutWithGate          func(context.Context, string) error
	farmAdmission           func(context.Context, Principal, string, bool) (func(), error)
	farmAuthAdmission       func(*http.Request) (func(), error)
	farmCommandMode         func(context.Context, Principal, protocol.CommandRequest, uint64) ([]byte, error)
	farmReadMode            func(context.Context, Principal) (protocol.FarmResponse, error)
	farmReadConditionalMode func(context.Context, Principal, string) (conditionalFarmResult, error)
	nature                  domain.NatureReadiness
}

func NewHandler(auth AuthBackend, farm FarmBackend) *Handler {
	return &Handler{auth: auth, farm: farm}
}

const requestTimeout = 12 * time.Second

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "application/json")
	// Tokens must never appear in URLs. The v1 routes need no query arguments.
	if r.URL.RawQuery != "" || r.URL.RawPath != "" {
		writeError(w, protocol.CodeInvalidRequest)
		return
	}
	if h.auth == nil || h.farm == nil {
		writeError(w, protocol.CodeUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	r = r.WithContext(ctx)

	switch r.URL.Path {
	case protocol.RouteRegister, protocol.RouteLogin, protocol.RouteRefresh, protocol.RouteLogout, protocol.RouteFarmCommands:
		if !method(w, r, http.MethodPost) {
			return
		}
		if r.URL.Path != protocol.RouteLogout && !jsonContent(r) {
			writeError(w, protocol.CodeInvalidRequest)
			return
		}
	case protocol.RouteMe, protocol.RouteFarm:
		if !method(w, r, http.MethodGet) {
			return
		}
		if r.ContentLength != 0 {
			writeError(w, protocol.CodeInvalidRequest)
			return
		}
	default:
		writeError(w, protocol.CodeNotFound)
		return
	}

	switch r.URL.Path {
	case protocol.RouteRegister:
		req, err := protocol.DecodeRegister(r.Body)
		if err != nil {
			writeBackendError(w, err)
			return
		}
		res, err := h.auth.Register(ctx, peerIP(r), req)
		writeResult(w, http.StatusCreated, res, err)
	case protocol.RouteLogin:
		req, err := protocol.DecodeLogin(r.Body)
		if err != nil {
			writeBackendError(w, err)
			return
		}
		res, err := h.auth.Login(ctx, peerIP(r), req)
		writeResult(w, http.StatusOK, res, err)
	case protocol.RouteRefresh:
		req, err := protocol.DecodeRefresh(r.Body)
		if err != nil {
			writeBackendError(w, err)
			return
		}
		res, err := h.auth.Refresh(ctx, peerIP(r), req)
		writeResult(w, http.StatusOK, res, err)
	case protocol.RouteLogout:
		if _, err := protocol.DecodeLogout(r.Body); err != nil {
			writeBackendError(w, err)
			return
		}
		token, ok := bearer(r)
		if !ok {
			writeError(w, protocol.CodeUnauthenticated)
			return
		}
		var err error
		if h.logoutWithGate != nil {
			err = h.logoutWithGate(ctx, token)
		} else {
			var revoked RevokedSession
			revoked, err = h.auth.Logout(ctx, token)
			if err == nil && h.onLogout != nil {
				h.onLogout(revoked)
			}
		}
		if err != nil {
			writeBackendError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case protocol.RouteMe:
		p, ok := h.principal(w, r)
		if !ok {
			return
		}
		writeResult(w, http.StatusOK, protocol.MeResponse{Account: protocol.Account{ID: p.AccountID, Username: p.Username}, FarmID: p.FarmID, AppearanceID: protocol.DefaultAppearanceKey}, nil)
	case protocol.RouteFarm:
		p, ok := h.principal(w, r)
		if !ok {
			return
		}
		done, err := h.admitFarm(ctx, r, p, false)
		if err != nil {
			writeBackendError(w, err)
			return
		}
		defer func() {
			if done != nil {
				done()
			}
		}()
		token, valid := farmViewRequest(r)
		if !valid {
			done()
			done = nil
			writeError(w, protocol.CodeInvalidRequest)
			return
		}
		if token != "" && h.serveConditionalFarm(ctx, w, p, token, done) {
			done = nil
			return
		}
		var res protocol.FarmResponse
		if h.farmReadMode != nil {
			res, err = h.farmReadMode(ctx, p)
		} else {
			res, err = h.farm.Read(ctx, p)
		}
		done()
		done = nil
		if err == nil {
			if res.FarmID != p.FarmID || res.Revision < 0 {
				writeError(w, protocol.CodeInternal)
				return
			}
			projected, ok := projectFarmSnapshot(res.Snapshot)
			if !ok {
				writeError(w, protocol.CodeInternal)
				return
			}
			res.Snapshot = projected
			res.NatureReady = h.nature.Ready()
		}
		writeResult(w, http.StatusOK, res, err)
	case protocol.RouteFarmCommands:
		p, ok := h.principal(w, r)
		if !ok {
			return
		}
		req, err := protocol.DecodeCommand(r.Body)
		if err != nil {
			writeBackendError(w, err)
			return
		}
		done, err := h.admitFarm(ctx, r, p, true)
		if err != nil {
			writeBackendError(w, err)
			return
		}
		defer func() {
			if done != nil {
				done()
			}
		}()
		var res []byte
		if h.farmCommandMode != nil {
			header := protocol.IndoorGenerationHeader
			if req.Type == protocol.CommandCollectionObserve {
				header = protocol.TownGenerationHeader
				token, _ := bearer(r)
				ctx = context.WithValue(ctx, natureBearerKey{}, token)
			}
			gen, headerErr := generationHeader(r, header)
			if headerErr != nil {
				done()
				done = nil
				writeBackendError(w, headerErr)
				return
			}
			res, err = h.farmCommandMode(ctx, p, req, gen)
		} else {
			res, err = h.farm.Command(ctx, p, req)
		}
		done()
		done = nil
		if err != nil {
			writeBackendError(w, err)
			return
		}
		if !validObject(res, protocol.MaxSnapshotBytes) {
			writeError(w, protocol.CodeInternal)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(res)
	}
}

func (h *Handler) admitFarm(ctx context.Context, r *http.Request, p Principal, command bool) (func(), error) {
	if h.farmAdmission == nil {
		return func() {}, nil
	}
	token, _ := bearer(r)
	return h.farmAdmission(ctx, p, token, command)
}

func validObject(b []byte, max int) bool {
	if len(b) == 0 || len(b) > max || !json.Valid(b) {
		return false
	}
	return bytes.HasPrefix(bytes.TrimSpace(b), []byte("{"))
}

func jsonContent(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mt == "application/json" && r.Header.Get("Content-Encoding") == ""
}

func method(w http.ResponseWriter, r *http.Request, want string) bool {
	if r.Method == want {
		return true
	}
	w.Header().Set("Allow", want)
	writeJSON(w, http.StatusMethodNotAllowed, protocol.ErrorEnvelope(protocol.CodeInvalidRequest))
	return false
}

func peerIP(r *http.Request) string {
	// Do not trust X-Forwarded-For supplied by the game client.
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return "unknown"
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return "unknown"
	}
	return ip.String()
}

func bearer(r *http.Request) (string, bool) {
	vs := r.Header.Values("Authorization")
	if len(vs) != 1 || len(vs[0]) > 80 {
		return "", false
	}
	parts := strings.Split(vs[0], " ")
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || len(parts[1]) != 43 {
		return "", false
	}
	for _, c := range parts[1] {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return "", false
		}
	}
	return parts[1], true
}

func (h *Handler) principal(w http.ResponseWriter, r *http.Request) (Principal, bool) {
	tok, ok := bearer(r)
	if !ok {
		writeError(w, protocol.CodeUnauthenticated)
		return Principal{}, false
	}
	if h.farmAuthAdmission != nil && (r.URL.Path == protocol.RouteFarm || r.URL.Path == protocol.RouteFarmCommands) {
		done, err := h.farmAuthAdmission(r)
		if err != nil {
			writeBackendError(w, err)
			return Principal{}, false
		}
		defer done()
	}
	p, err := h.auth.Authenticate(r.Context(), tok)
	if err != nil {
		writeBackendError(w, err)
		return Principal{}, false
	}
	if p.AccountID == "" || p.SessionID == "" || p.Username == "" || p.FarmID == "" {
		writeError(w, protocol.CodeInternal)
		return Principal{}, false
	}
	return p, true
}

func writeResult(w http.ResponseWriter, status int, v any, err error) {
	if err != nil {
		writeBackendError(w, err)
		return
	}
	writeJSON(w, status, v)
}

func writeBackendError(w http.ResponseWriter, err error) {
	// Always generate the stable generic message, never reflect backend strings.
	writeError(w, protocol.ErrorCodeOf(err))
}

func writeError(w http.ResponseWriter, code protocol.ErrorCode) {
	status := http.StatusInternalServerError
	switch code {
	case protocol.CodeUnauthenticated, protocol.CodeInvalidCredentials:
		status = http.StatusUnauthorized
		w.Header().Set("WWW-Authenticate", "Bearer")
	case protocol.CodeForbidden:
		status = http.StatusForbidden
	case protocol.CodeStaleRevision, protocol.CodeRequestConflict, protocol.CodeUsernameTaken, protocol.CodeBagFull, protocol.CodeChannelFull, protocol.CodeActionBusy, protocol.CodeActionCooldown, protocol.CodeActionLeaseExhausted, protocol.CodeCadenceRequired:
		status = http.StatusConflict
	case protocol.CodeInvalidRequest, protocol.CodeInvalidJSON, protocol.CodeInvalidAction:
		status = http.StatusBadRequest
	case protocol.CodeRequestTooLarge:
		status = http.StatusRequestEntityTooLarge
	case protocol.CodeNotFound:
		status = http.StatusNotFound
	case protocol.CodeRateLimited:
		status = http.StatusTooManyRequests
		w.Header().Set("Retry-After", "10")
	case protocol.CodeUnavailable:
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, protocol.ErrorEnvelope(code))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		data, _ = json.Marshal(protocol.ErrorEnvelope(protocol.CodeInternal))
		status = http.StatusInternalServerError
	}
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// localDevOnly blocks browser DNS rebinding and any browser-origin request.
// Only the dev bootstrap applies it; a future TLS production edge would
// configure its own allowed hosts/origins rather than opening this listener.
func localDevOnly(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if name, _, err := net.SplitHostPort(host); err == nil {
			host = name
		}
		host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
		ip := net.ParseIP(host)
		if !(strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())) || len(r.Header.Values("Origin")) != 0 {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			writeError(w, protocol.CodeForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// Keep server-configured transport limits as a single definition.
func HTTPServer(address string, h http.Handler) *http.Server {
	return &http.Server{
		Addr: address, Handler: localDevOnly(h),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          nil,
	}
}

var _ http.Handler = (*Handler)(nil)
