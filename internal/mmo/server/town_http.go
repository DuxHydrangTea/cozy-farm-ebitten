package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/town"
)

const (
	townMaxConnections    = 256 // Includes in-flight upgrades; the 100-client dev target fits.
	townMaxAuthInFlight   = 128
	townAuthPeriod        = 2 * time.Second
	townAuthDeadline      = time.Second
	townWriteDeadline     = time.Second
	townHeartbeatPeriod   = 10 * time.Second
	townHeartbeatDeadline = 3 * time.Second
)

// boundedTownRate holds independent peer/account request budgets. Expired keys
// are removed at most once a second; a full live map fails closed without
// evicting an active budget or storing bearer values.
type boundedTownRate struct {
	mu               sync.Mutex
	buckets          map[string]townBudget
	maxKeys          int
	perSecond, burst float64
	swept            time.Time
}
type townBudget struct {
	tokens  float64
	updated time.Time
}

func newTownRate(maxKeys int, perSecond, burst float64) *boundedTownRate {
	return &boundedTownRate{buckets: make(map[string]townBudget), maxKeys: maxKeys, perSecond: perSecond, burst: burst}
}
func (r *boundedTownRate) allow(key string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if now.Sub(r.swept) >= time.Second {
		for k, b := range r.buckets {
			if now.Sub(b.updated) >= time.Minute {
				delete(r.buckets, k)
			}
		}
		r.swept = now
	}
	b, exists := r.buckets[key]
	if !exists {
		if len(r.buckets) >= r.maxKeys {
			return false
		}
		b = townBudget{tokens: r.burst, updated: now}
	}
	b, ok := takeTownToken(b, now, r.perSecond, r.burst)
	r.buckets[key] = b
	return ok
}
func takeTownToken(b townBudget, now time.Time, perSecond, burst float64) (townBudget, bool) {
	if elapsed := now.Sub(b.updated).Seconds(); elapsed > 0 {
		b.tokens = min(burst, b.tokens+elapsed*perSecond)
		b.updated = now
	}
	if b.tokens < 1 {
		return b, false
	}
	b.tokens--
	return b, true
}

// TownHTTP wraps the M1 edge without replacing its auth/farm implementations.
// Construct once per server, pass to HTTPServer (which retains the existing
// loopback Host/Origin guard), and defer Close at the owning lifecycle edge.
// It owns no listener, durable storage, or per-frame database work.
type TownHTTP struct {
	base                             *Handler
	service                          *town.Service
	ctx                              context.Context
	cancel                           context.CancelFunc
	peerRate, joinRate, channelsRate *boundedTownRate
	mu                               sync.Mutex
	closed                           bool
	sockets                          map[string]*townSocket
	slots                            chan struct{}
	authSlots                        chan struct{}
	wg                               sync.WaitGroup
	accountGates                     *accountGateRegistry
	farmMovement                     *farmMovementHTTP
	fishing                          *fishingHTTP
	indoor                           *indoorHTTP
	indoorEntryBlocked               func(owner, farm string) bool
	nature                           domain.NatureReadiness
}
type townSocket struct {
	ctx       context.Context
	lease     town.Lease
	cancel    context.CancelFunc
	sessionID string
	p         Principal
	token     string
}

func NewTownHTTP(parent context.Context, base *Handler, service *town.Service) *TownHTTP {
	ctx, cancel := context.WithCancel(parent)
	h := &TownHTTP{
		base: base, service: service, ctx: ctx, cancel: cancel,
		// The dev harness may share one loopback IP across 100 clients.
		peerRate:     newTownRate(2048, 150, 400),
		joinRate:     newTownRate(8192, 2, 5),
		channelsRate: newTownRate(8192, 5, 10),
		sockets:      make(map[string]*townSocket),
		slots:        make(chan struct{}, townMaxConnections),
		authSlots:    make(chan struct{}, townMaxAuthInFlight),
		accountGates: newAccountGateRegistry(maxAccountGates, maxCleanupWaiters),
	}
	if base != nil {
		copy := *base
		copy.onLogout = nil
		copy.logoutWithGate = h.logoutAuthorized
		h.base = &copy
	}
	if service != nil {
		h.wg.Add(1)
		go func() {
			defer h.wg.Done()
			t := time.NewTicker(time.Second / town.TickHz)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					service.Tick()
				}
			}
		}()
	}
	return h
}

// Close stops the scheduler and all hijacked connections, then waits for their
// handlers/readers. net/http shutdown alone does not close hijacked sockets.
func (h *TownHTTP) Close() {
	h.mu.Lock()
	h.closed = true
	h.cancel()
	h.mu.Unlock()
	h.wg.Wait()
	h.flushExpiredFarmCheckpoints()
}
func (h *TownHTTP) beginSocket() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.ctx.Err() != nil {
		return false
	}
	select {
	case h.slots <- struct{}{}:
		h.wg.Add(1)
		return true
	default:
		return false
	}
}
func (h *TownHTTP) endSocket() { <-h.slots; h.wg.Done() }

func (h *TownHTTP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case protocol.RouteTownChannels, protocol.RouteTownJoin, protocol.RouteTownWS, protocol.RouteFarmWS, protocol.RouteTownLeave, protocol.RouteFarmActionArm, protocol.RouteFarmActionRelease, protocol.RouteFarmActionStatus, protocol.RouteFarmActionCancel, protocol.RouteFishingAction, protocol.RouteFishingStart, protocol.RouteFishingInput, protocol.RouteFishingStatus, protocol.RouteFishingClose, protocol.RouteIndoorEnter, protocol.RouteIndoorLeave, protocol.RouteIndoorWS:
	default:
		if h.base != nil {
			h.base.ServeHTTP(w, r)
		} else {
			writeError(w, protocol.CodeUnavailable)
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" {
		writeError(w, protocol.CodeInvalidRequest)
		return
	}
	// Desktop-only, including same-origin browser requests.
	if len(r.Header.Values("Origin")) != 0 {
		writeError(w, protocol.CodeForbidden)
		return
	}
	if h.base == nil || h.base.auth == nil || h.service == nil || h.ctx.Err() != nil {
		writeError(w, protocol.CodeUnavailable)
		return
	}
	if indoorPath(r.URL.Path) && h.indoor == nil {
		writeError(w, protocol.CodeUnavailable)
		return
	}
	if (r.URL.Path == protocol.RouteFarmWS || r.URL.Path == protocol.RouteTownLeave || isToolActionPath(r.URL.Path)) && h.farmMovement == nil {
		writeError(w, protocol.CodeUnavailable)
		return
	}
	if isFishingPath(r.URL.Path) && h.fishing == nil {
		writeError(w, protocol.CodeUnavailable)
		return
	}
	switch r.URL.Path {
	case protocol.RouteFishingAction, protocol.RouteFishingStart, protocol.RouteFishingInput, protocol.RouteFishingStatus, protocol.RouteFishingClose:
		if !method(w, r, http.MethodPost) {
			return
		}
		if !jsonContent(r) {
			writeError(w, protocol.CodeInvalidRequest)
			return
		}
	case protocol.RouteFarmActionArm, protocol.RouteFarmActionRelease, protocol.RouteFarmActionStatus, protocol.RouteFarmActionCancel:
		if !method(w, r, http.MethodPost) {
			return
		}
		if !jsonContent(r) {
			writeError(w, protocol.CodeInvalidRequest)
			return
		}
		if !h.farmMovement.service.CadenceEnabled() {
			writeError(w, protocol.CodeUnavailable)
			return
		}
	case protocol.RouteTownLeave:
		if !method(w, r, http.MethodPost) {
			return
		}
	case protocol.RouteTownJoin, protocol.RouteIndoorEnter, protocol.RouteIndoorLeave:
		if !method(w, r, http.MethodPost) {
			return
		}
		if !jsonContent(r) {
			writeError(w, protocol.CodeInvalidRequest)
			return
		}
	default:
		if !method(w, r, http.MethodGet) {
			return
		}
		if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			writeError(w, protocol.CodeInvalidRequest)
			return
		}
	}
	now := time.Now()
	if !h.peerRate.allow(peerIP(r), now) {
		writeError(w, protocol.CodeRateLimited)
		return
	}
	// Reserve capacity *before* authenticating WS handshakes. Prevent a large
	// pool of slow auth calls from bypassing the live connection bound.
	socket := r.URL.Path == protocol.RouteTownWS || r.URL.Path == protocol.RouteFarmWS || r.URL.Path == protocol.RouteIndoorWS
	if socket {
		if !h.beginSocket() {
			writeError(w, protocol.CodeUnavailable)
			return
		}
		defer h.endSocket()
	}
	select {
	case h.authSlots <- struct{}{}:
	default:
		writeError(w, protocol.CodeUnavailable)
		return
	}
	p, ok := func() (Principal, bool) {
		defer func() { <-h.authSlots }()
		authCtx, cancel := context.WithTimeout(r.Context(), requestTimeout)
		defer cancel()
		stopOnShutdown := context.AfterFunc(h.ctx, cancel)
		defer stopOnShutdown()
		return h.base.principal(w, r.WithContext(authCtx))
	}()
	if !ok {
		return
	}
	if h.ctx.Err() != nil {
		writeError(w, protocol.CodeUnavailable)
		return
	}
	if isFishingPath(r.URL.Path) {
		h.serveFishing(w, r, p)
		return
	}
	if isToolActionPath(r.URL.Path) {
		h.serveToolAction(w, r, p)
		return
	}
	rate := h.joinRate
	if r.URL.Path == protocol.RouteTownChannels {
		rate = h.channelsRate
	}
	if !rate.allow(p.AccountID, now) {
		writeError(w, protocol.CodeRateLimited)
		return
	}
	id := town.Identity{AccountID: p.AccountID, SessionID: p.SessionID, DisplayName: p.Username}
	switch r.URL.Path {
	case protocol.RouteTownChannels:
		writeResult(w, http.StatusOK, h.service.Channels(), nil)
	case protocol.RouteTownJoin:
		req, err := protocol.DecodeJoin(r.Body)
		if err != nil {
			writeBackendError(w, err)
			return
		}
		token, _ := bearer(r)
		release, acquired := h.accountGates.tryAcquire(id.AccountID)
		if !acquired {
			writeError(w, protocol.CodeUnavailable)
			return
		}
		defer release()
		if err := h.revalidateMutation(r.Context(), p, token); err != nil {
			release()
			writeBackendError(w, err)
			return
		}
		var res protocol.JoinResponse
		if h.farmMovement != nil {
			res, err = h.joinFromFarm(r.Context(), p, id, req.ChannelID)
		} else {
			res, err = h.service.Join(id, req.ChannelID)
		}
		release()
		writeResult(w, http.StatusOK, res, err)
	case protocol.RouteTownLeave:
		if _, err := protocol.DecodeLogout(r.Body); err != nil {
			writeBackendError(w, err)
			return
		}
		token, _ := bearer(r)
		release, acquired := h.accountGates.tryAcquire(p.AccountID)
		if !acquired {
			writeError(w, protocol.CodeUnavailable)
			return
		}
		defer release()
		err := h.revalidateMutation(r.Context(), p, token)
		if err == nil {
			err = h.leaveTownForFarm(r.Context(), p)
		}
		release()
		if err != nil {
			writeBackendError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case protocol.RouteIndoorEnter, protocol.RouteIndoorLeave:
		h.serveIndoorTransition(w, r, p)
	case protocol.RouteIndoorWS:
		token, _ := bearer(r)
		h.serveIndoorSocket(w, r, p, token)
	case protocol.RouteFarmWS:
		token, _ := bearer(r)
		h.serveFarmSocket(w, r, p, token)
	case protocol.RouteTownWS:
		token, _ := bearer(r) // Already strictly validated by the principal edge.
		h.serveTownSocket(w, r, p, id, token)
	}
}

func (h *TownHTTP) authenticateMutation(ctx context.Context, token string) (Principal, error) {
	if h.ctx.Err() != nil {
		return Principal{}, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	select {
	case h.authSlots <- struct{}{}:
	default:
		return Principal{}, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	defer func() { <-h.authSlots }()
	aCtx, cancel := context.WithTimeout(ctx, townAuthDeadline)
	defer cancel()
	stop := context.AfterFunc(h.ctx, cancel)
	defer stop()
	p, err := h.base.auth.Authenticate(aCtx, token)
	if err != nil {
		return Principal{}, err
	}
	if p.AccountID == "" || p.SessionID == "" || p.Username == "" || p.FarmID == "" {
		return Principal{}, protocol.ErrorFor(protocol.CodeInternal)
	}
	return p, nil
}
func (h *TownHTTP) revalidateMutation(ctx context.Context, want Principal, token string) error {
	p, err := h.authenticateMutation(ctx, token)
	if err != nil {
		return err
	}
	if p != want {
		return protocol.ErrorFor(protocol.CodeUnauthenticated)
	}
	return nil
}

// Resolve the bearer before selecting a gate, then re-authenticate under it.
// The durable revoke itself is inside the SAME admission gate as every new
// farm/town command and mode transition. A busy gate returns retryable 503
// without revoking the token; no already-admitted mutation can commit after
// successful logout. Refresh racing this path is still checked atomically
// by the auth backend's exact-token LogoutIdentity implementation.
func (h *TownHTTP) logoutAuthorized(ctx context.Context, token string) error {
	p, err := h.authenticateMutation(ctx, token)
	if err != nil {
		return err
	}
	release, acquired := h.accountGates.tryAcquire(p.AccountID)
	if !acquired {
		return protocol.ErrorFor(protocol.CodeUnavailable)
	}
	defer release()
	if err = h.revalidateMutation(ctx, p, token); err != nil {
		return err
	}
	select {
	case h.authSlots <- struct{}{}:
	default:
		return protocol.ErrorFor(protocol.CodeUnavailable)
	}
	revoked, err := func() (RevokedSession, error) {
		defer func() { <-h.authSlots }()
		return h.base.auth.Logout(ctx, token)
	}()
	if err != nil {
		return err
	}
	if revoked.AccountID != p.AccountID || revoked.SessionID != p.SessionID {
		return protocol.ErrorFor(protocol.CodeInternal)
	}
	h.logoutLocked(revoked)
	return nil
}

// Trusted internal/test notification for an already revoked identity, not
// the HTTP logout path. It takes the gate before removing exact leases.
func (h *TownHTTP) logout(revoked RevokedSession) {
	if revoked.AccountID == "" || revoked.SessionID == "" {
		return
	}
	release, ok := h.accountGates.acquireCleanup(h.ctx, revoked.AccountID)
	if !ok {
		return
	}
	defer release()
	h.logoutLocked(revoked)
}

// Caller holds the account gate. Never hold the global room/socket lock
// during durable auth revoke or farm checkpoint IO.
func (h *TownHTTP) logoutLocked(revoked RevokedSession) {
	h.cancelFishingSessionHeld(revoked.AccountID, revoked.SessionID)
	h.mu.Lock()
	if h.service != nil {
		h.service.RevokeSession(revoked.AccountID, revoked.SessionID)
	}
	if sock := h.sockets[revoked.AccountID]; sock != nil && sock.sessionID == revoked.SessionID {
		sock.cancel()
	}
	h.mu.Unlock()
	if h.farmMovement != nil {
		h.cancelFarmSession(revoked)
	}
	h.cancelIndoorSession(revoked)
}

// Register the new socket in the same critical section as lease replacement.
// A delayed old cleanup cannot cancel the new lease or remove its registry key.
func (h *TownHTTP) replaceSocket(id town.Identity, next *townSocket) (town.Lease, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.ctx.Err() != nil {
		return town.Lease{}, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	l, _, err := h.service.Reconnect(id)
	if err != nil {
		return town.Lease{}, err
	}
	if old := h.sockets[id.AccountID]; old != nil {
		h.cancelFishingSocketHeld(id.AccountID, old.sessionID, nil, old)
		old.cancel()
	}
	next.lease = l
	h.sockets[id.AccountID] = next
	return l, nil
}
func (h *TownHTTP) releaseSocket(id town.Identity, s *townSocket, l town.Lease) {
	if h.fishing != nil {
		if release, ok := h.accountGates.acquireCleanup(h.ctx, id.AccountID); ok {
			defer release()
			if h.ctx.Err() == nil {
				h.cancelFishingSocketHeld(id.AccountID, id.SessionID, nil, s)
			}
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sockets[id.AccountID] == s {
		delete(h.sockets, id.AccountID)
	}
	h.service.Disconnect(l)
}

func (h *TownHTTP) serveTownSocket(w http.ResponseWriter, r *http.Request, p Principal, id town.Identity, token string) {
	if present, _ := h.indoorMembership(p); present {
		writeError(w, protocol.CodeForbidden)
		return
	}
	// Only an authenticated, bounded request reaches the maintained upgrader.
	w.Header().Del("Content-Type")
	opts := &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled, Subprotocols: []string{protocol.MovementPredictionSubprotocol}}
	if h.fishing != nil || h.base.modeCommandsBound {
		opts.Subprotocols = append(opts.Subprotocols, protocol.FishingTownSubprotocol)
	}
	conn, err := websocket.Accept(w, r, opts)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ctx, cancel := context.WithCancel(h.ctx)
	defer cancel()
	next := &townSocket{ctx: ctx, cancel: cancel, sessionID: id.SessionID, p: p, token: token}
	release, acquired := h.accountGates.tryAcquire(id.AccountID)
	if !acquired {
		return
	}
	defer func() {
		if release != nil {
			release()
		}
	}()
	err = h.revalidateMutation(ctx, p, token)
	if present, _ := h.indoorMembership(p); present && err == nil {
		err = protocol.ErrorFor(protocol.CodeForbidden)
	}
	var lease town.Lease
	if err == nil {
		lease, err = h.replaceSocket(id, next)
	}
	release()
	release = nil
	if err != nil {
		return
	}
	defer h.releaseSocket(id, next, lease)
	if conn.Subprotocol() == protocol.FishingTownSubprotocol || conn.Subprotocol() == protocol.MovementPredictionSubprotocol {
		raw, _ := json.Marshal(struct {
			Type       string `json:"type"`
			Generation uint64 `json:"generation"`
		}{"town_fishing_lease", lease.Generation()})
		wctx, stop := context.WithTimeout(ctx, townWriteDeadline)
		e := conn.Write(wctx, websocket.MessageText, raw)
		stop()
		if e != nil {
			return
		}
	}
	conn.SetReadLimit(protocol.MaxMoveMessageBytes)
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		defer cancel()
		h.readTownInputs(ctx, conn, lease, next)
	}()
	// Close the socket before waiting for its reader on every exit path.
	defer func() { cancel(); _ = conn.CloseNow(); <-readerDone }()

	h.writeTownSnapshots(ctx, conn, lease, p, token)
}

func (h *TownHTTP) readTownInputs(ctx context.Context, conn *websocket.Conn, lease town.Lease, sock *townSocket) {
	b := townBudget{tokens: 30, updated: time.Now()}
	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			return
		}
		var ok bool
		b, ok = takeTownToken(b, time.Now(), 60, 30)
		if !ok {
			return
		}
		req, err := protocol.DecodeMove(data)
		if err != nil {
			return
		}
		if h.fishing != nil {
			release, ok := h.accountGates.acquireInput(sock.ctx, sock.p.AccountID)
			if !ok {
				return
			}
			if sock.ctx.Err() != nil || ctx.Err() != nil || h.ctx.Err() != nil {
				release()
				return
			}
			func() {
				defer release()
				err = h.service.ApplyInputBeforeMotion(lease, req, func() { h.cancelFishingSocketHeld(sock.p.AccountID, sock.sessionID, nil, sock) })
			}()
		} else {
			err = h.service.ApplyInput(lease, req)
		}
		if err != nil {
			// Stale duplicates never refresh movement or connection timers.
			if protocol.ErrorCodeOf(err) == protocol.CodeRequestConflict {
				continue
			}
			return
		}
	}
}
func (h *TownHTTP) writeTownSnapshots(ctx context.Context, conn *websocket.Conn, lease town.Lease, principal Principal, token string) {
	frames := time.NewTicker(time.Second / town.SnapshotHz)
	revalidate := time.NewTicker(townAuthPeriod)
	heartbeat := time.NewTicker(townHeartbeatPeriod)
	defer frames.Stop()
	defer revalidate.Stop()
	defer heartbeat.Stop()
	var last uint64
	publish := func() bool {
		var snap protocol.TownSnapshot
		var self protocol.MovementSelf
		var err error
		predicted := conn.Subprotocol() == protocol.MovementPredictionSubprotocol
		if predicted {
			snap, self, err = h.service.SnapshotPrediction(lease)
		} else {
			snap, err = h.service.Snapshot(lease)
		}
		if err != nil {
			return false
		}
		if snap.Sequence == last {
			return true
		}
		var raw []byte
		if predicted {
			raw, err = json.Marshal(struct {
				Type     string                `json:"type"`
				Snapshot protocol.TownSnapshot `json:"snapshot"`
				Self     protocol.MovementSelf `json:"self"`
			}{protocol.TownPredictionMessageType, snap, self})
		} else {
			raw, err = json.Marshal(snap)
		}
		if err != nil {
			return false
		}
		wctx, cancel := context.WithTimeout(ctx, townWriteDeadline)
		defer cancel()
		if conn.Write(wctx, websocket.MessageText, raw) != nil {
			return false
		}
		last = snap.Sequence
		return true
	}
	if !publish() {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-frames.C:
			if !publish() {
				return
			}
		case <-revalidate.C:
			// Periodic bounded auth, never on a movement or snapshot frame.
			// Don't revoke a session on an old socket's failed revalidation:
			// a refresh may have established a new valid lease meanwhile.
			select {
			case h.authSlots <- struct{}{}:
			default:
				return // No unbounded auth queue or unverified socket.
			}
			p, err := func() (Principal, error) {
				defer func() { <-h.authSlots }()
				aCtx, cancel := context.WithTimeout(ctx, townAuthDeadline)
				defer cancel()
				return h.base.auth.Authenticate(aCtx, token)
			}()
			if err != nil || p != principal {
				return
			}
		case <-heartbeat.C:
			pCtx, cancel := context.WithTimeout(ctx, townHeartbeatDeadline)
			err := conn.Ping(pCtx)
			cancel()
			if err != nil || h.service.Touch(lease) != nil {
				return
			}
		}
	}
}

var _ http.Handler = (*TownHTTP)(nil)
