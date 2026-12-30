package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/indoor"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"github.com/coder/websocket"
)

type farmMovementHTTP struct {
	service         *farmservice.Service
	mu              sync.Mutex
	byFarm          map[string]*farmSocket
	byAccount       map[string]*farmSocket
	commands, reads *boundedTownRate
	cadenceV3       bool
	cadenceV31      bool
	deltaSlots      chan struct{}
	checkpoint      chan struct{}
	finalCheckpoint sync.Once
}
type farmSocket struct {
	p Principal
	// The exact authenticated socket bearer is kept only in this live socket.
	// Never log or send it in snapshots; due actions revalidate it under the gate.
	token      string
	ctx        context.Context
	lease      farmservice.MovementLease
	generation uint64
	cancel     context.CancelFunc
	frames     chan farmservice.FarmPose // single latest snapshot, bounded memory
	v3         *farmV3Socket
}

// NewFarmTownHTTP activates the real farm runtime and portal-gated town
// admission on the already authenticated M1 edge. Standalone NewTownHTTP
// remains useful for independent town service tests only.
func NewFarmTownHTTP(parent context.Context, base *Handler, rooms *town.Service) (*TownHTTP, error) {
	if base == nil || !rooms.Ready() {
		return nil, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	farm, ok := base.farm.(farmAdapter)
	if !ok || farm.service == nil {
		return nil, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	in, err := indoor.NewService()
	if err != nil {
		return nil, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	h := NewTownHTTP(parent, base, rooms)
	h.indoor = &indoorHTTP{service: in, sockets: make(map[string]*indoorSocket)}
	fm := &farmMovementHTTP{service: farm.service, byFarm: make(map[string]*farmSocket), byAccount: make(map[string]*farmSocket),
		cadenceV3: os.Getenv("COZY_MMO_FARM_WS_V3_SERVER") == "1" && farm.service.CadenceEnabled(), commands: newTownRate(8192, 8, 12), reads: newTownRate(8192, 4, 8), checkpoint: make(chan struct{}, 1)}
	fm.cadenceV31 = fm.cadenceV3 && os.Getenv("COZY_MMO_FARM_WS_V31_SERVER") == "1"
	if fm.cadenceV31 {
		fm.deltaSlots = make(chan struct{}, 2)
	}
	h.farmMovement = fm
	h.base.farmAdmission = h.admitFarmHTTP
	h.base.farmAuthAdmission = h.admitFarmAuth
	h.base.farmCommandMode = h.commandInMode
	h.base.modeCommandsBound = true
	h.base.farmReadMode = h.readInMode
	h.base.farmReadConditionalMode = h.readConditionalInMode
	const checkpointWorkers = 4
	h.wg.Add(2 + checkpointWorkers)
	go h.runIndoorTicks()
	go h.runFarmTicks()
	for range checkpointWorkers {
		go h.runFarmCheckpoints()
	}
	return h, nil
}

func (h *TownHTTP) runFarmTicks() {
	defer h.wg.Done()
	t := time.NewTicker(time.Second / farmservice.MovementTickHz)
	defer t.Stop()
	fm := h.farmMovement
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
			events := fm.service.TickMovement()
			fm.mu.Lock()
			for _, event := range events {
				s := fm.byFarm[event.FarmID]
				if s == nil || s.generation != event.Pose.Generation {
					continue
				}
				// Only this scheduler sends; writer may consume concurrently.
				select {
				case <-s.frames:
				default:
				}
				select {
				case s.frames <- event.Pose:
				default:
				}
			}
			fm.mu.Unlock()
			// Wake one of the bounded independent workers each tick. It checks due/expired actors,
			// never touches the DB unless dirty checkpoint is due. Lost wakeups
			// coalesce, rather than forming an IO queue or delaying movement.
			select {
			case fm.checkpoint <- struct{}{}:
			default:
			}
		}
	}
}

func (h *TownHTTP) runFarmCheckpoints() {
	defer h.wg.Done()
	fm := h.farmMovement
	var lastLog time.Time
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-fm.checkpoint:
			ctx, stop := context.WithTimeout(h.ctx, 3*time.Second)
			_, err := fm.service.CheckpointMovement(ctx)
			stop()
			if err != nil && h.ctx.Err() == nil && time.Since(lastLog) >= time.Minute {
				// No IDs, SQL errors, tokens, or raw snapshots in logs.
				log.Print("MMO farm checkpoint unavailable; retry scheduled")
				lastLog = time.Now()
			}
		}
	}
}

// Bound pre-principal DB auth work on farm HTTP routes as well as the
// authenticated per-account mutation lane. The auth slot is released before
// acquiring the farm gate; the second check cannot deadlock on its own slot.
func (h *TownHTTP) admitFarmAuth(r *http.Request) (func(), error) {
	if h.ctx.Err() != nil {
		return nil, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	if !h.peerRate.allow(peerIP(r), time.Now()) {
		return nil, protocol.ErrorFor(protocol.CodeRateLimited)
	}
	select {
	case h.authSlots <- struct{}{}:
		return func() { <-h.authSlots }, nil
	default:
		return nil, protocol.ErrorFor(protocol.CodeUnavailable)
	}
}
func (h *TownHTTP) flushExpiredFarmCheckpoints() {
	fm := h.farmMovement
	if fm == nil {
		return
	}
	fm.finalCheckpoint.Do(func() {
		ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		if _, err := fm.service.CheckpointMovement(ctx); err != nil {
			log.Print("MMO farm final checkpoint unavailable")
		}
	})
}

func (h *TownHTTP) admitFarmHTTP(ctx context.Context, p Principal, token string, command bool) (func(), error) {
	fm := h.farmMovement
	rate := fm.reads
	if command {
		rate = fm.commands
	}
	if !rate.allow(p.AccountID, time.Now()) {
		return nil, protocol.ErrorFor(protocol.CodeRateLimited)
	}
	var release func()
	var acquired bool
	if command {
		// A brief wait absorbs a short background read/pose transaction.
		// Never queue speculative polls, which can commit catch-up.
		release, acquired = h.accountGates.acquireTimeout(ctx, p.AccountID, 120*time.Millisecond)
	} else {
		release, acquired = h.accountGates.tryAcquire(p.AccountID)
	}
	if !acquired {
		return nil, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	handoff := false
	defer func() {
		if !handoff {
			release()
		}
	}()
	if err := h.revalidateMutation(ctx, p, token); err != nil {
		return nil, err
	}
	handoff = true
	return release, nil
}

// Account gate is held through command completion. Do not test membership
// before repo.Apply: exact account-owned receipts replay after a handoff even
// when the original location/session/lease no longer exists.
func (h *TownHTTP) commandInMode(ctx context.Context, p Principal, req protocol.CommandRequest, echo commandModeEcho) ([]byte, error) {
	var ticket indoor.Ticket
	captured, prepared := false, false
	receipt, err := h.farmMovement.service.CommandForModeWithNature(ctx, p.AccountID, p.FarmID, p.SessionID, req.RequestID, req.ExpectedRevision, domain.Command{Type: string(req.Type), Payload: req.Payload}, func(loc domain.CommandLocation) (farmservice.CommandMode, error) {
		if echo.farm == 0 && echo.town == 0 && echo.indoor == 0 {
			return farmservice.CommandMode{}, storage.ErrForbidden
		}
		if req.Type == protocol.CommandCollectionObserve {
			if e := h.admitNatureTown(ctx, p, echo); e != nil {
				return farmservice.CommandMode{}, e
			}
		}
		if present, _ := h.indoorMembership(p); present {
			return h.commandIndoorCallback(p, loc, echo, req.ExpectedRevision, &ticket, &captured, &prepared)
		}
		mode, e := h.captureCommandMode(p, loc, echo)
		if e == nil {
			h.cancelFishingHeld(p.AccountID, p.FarmID)
		}
		return mode, e
	}, h.nature)
	if err != nil {
		if captured {
			if prepared {
				_ = h.indoor.service.Invalidate(ticket)
			} else {
				_ = h.indoor.service.Abort(ticket)
			}
		}
		return nil, mapFarmError(err)
	}
	if captured {
		h.reconcileIndoor(ctx, p, ticket, receipt.Revision, false)
	} else if receipt.Replayed {
		// Never disturb another authenticated session on replay.
		if sock := h.indoorSocketFor(p); sock != nil {
			if pose, snapErr := h.indoor.service.Snapshot(sock.lease); snapErr == nil && receipt.Revision > pose.Revision {
				if tk, _, beginErr := h.indoor.service.BeginRefresh(sock.lease); beginErr == nil {
					h.reconcileIndoor(ctx, p, tk, receipt.Revision, true)
				}
			}
		}
	}
	return receipt.Response, nil
}
func (h *TownHTTP) captureCommandMode(p Principal, loc domain.CommandLocation, echo commandModeEcho) (farmservice.CommandMode, error) {
	if h.ctx.Err() != nil {
		return farmservice.CommandMode{}, storage.ErrUnavailable
	}
	if loc == domain.LocationInterior {
		return farmservice.CommandMode{}, domain.ErrInvalidAction
	}
	if present, same := h.service.Membership(p.AccountID, p.SessionID); present {
		if !same || echo.town == 0 || loc != domain.LocationTown && loc != domain.LocationJournal {
			return farmservice.CommandMode{}, storage.ErrForbidden
		}
		h.mu.Lock()
		sock := h.sockets[p.AccountID]
		h.mu.Unlock()
		if sock == nil || sock.ctx.Err() != nil || sock.p != p || sock.sessionID != p.SessionID || sock.lease.Generation() != echo.town || echo.bearer == "" || sock.token != echo.bearer {
			return farmservice.CommandMode{}, storage.ErrForbidden
		}
		pos, facing, err := h.service.CommandPose(sock.lease)
		if err != nil {
			return farmservice.CommandMode{}, storage.ErrForbidden
		}
		// Room lock is released. Account gate prevents mode handoff; disconnect
		// after this capture does not cancel the already admitted transaction.
		return farmservice.CommandMode{Town: &domain.TownCommandPose{Position: pos, Facing: facing}}, nil
	}
	if echo.farm == 0 || loc != domain.LocationFarm && loc != domain.LocationJournal {
		return farmservice.CommandMode{}, storage.ErrForbidden
	}
	sock := h.farmSocketFor(p)
	if sock == nil || sock.ctx.Err() != nil || sock.p != p || sock.generation != echo.farm || echo.bearer == "" || sock.token != echo.bearer {
		return farmservice.CommandMode{}, storage.ErrForbidden
	}
	lease := sock.lease
	return farmservice.CommandMode{Farm: &lease}, nil
}

func (h *TownHTTP) farmSocketFor(p Principal) *farmSocket {
	fm := h.farmMovement
	fm.mu.Lock()
	defer fm.mu.Unlock()
	return fm.byAccount[p.AccountID]
}

// Called with account admission gate held, after re-authentication. Existing
// same-session town membership may reconnect/switch. A new admission must
// validate the authoritative active farm feet at the actual River portal.
func (h *TownHTTP) joinFromFarm(ctx context.Context, p Principal, id town.Identity, channel string) (protocol.JoinResponse, error) {
	if present, _ := h.indoorMembership(p); present {
		return protocol.JoinResponse{}, protocol.ErrorFor(protocol.CodeForbidden)
	}
	if present, same := h.service.Membership(p.AccountID, p.SessionID); present {
		if !same {
			return protocol.JoinResponse{}, protocol.ErrorFor(protocol.CodeForbidden)
		}
		h.cancelFishingHeld(p.AccountID, p.FarmID)
		return h.service.Join(id, channel)
	}
	sock := h.farmSocketFor(p)
	if sock == nil || sock.ctx.Err() != nil || sock.p.SessionID != p.SessionID || sock.p.FarmID != p.FarmID {
		return protocol.JoinResponse{}, protocol.ErrorFor(protocol.CodeForbidden)
	}
	if err := h.service.CanJoin(id, channel); err != nil {
		return protocol.JoinResponse{}, err
	}
	op, stop := context.WithTimeout(ctx, requestTimeout)
	defer stop()
	h.cancelFishingHeld(p.AccountID, p.FarmID)
	if err := h.farmMovement.service.ExitFarmAtPortal(op, sock.lease); err != nil {
		return protocol.JoinResponse{}, mapFarmError(err)
	}
	sock.cancel()
	// If a requested room fills in the meantime, no town actor is created.
	// Client may reopen the checkpointed farm socket and retry.
	return h.service.Join(id, channel)
}

// Return requires a current connected town lease, a verified durable farm
// checkpoint, and the actor's exact River town portal reach. No farm actor
// is created here; a subsequent farm WS opens the committed gate position.
func (h *TownHTTP) leaveTownForFarm(ctx context.Context, p Principal) error {
	h.mu.Lock()
	sock := h.sockets[p.AccountID]
	h.mu.Unlock()
	if sock == nil || sock.ctx.Err() != nil || sock.sessionID != p.SessionID {
		return protocol.ErrorFor(protocol.CodeForbidden)
	}
	if present, same := h.service.Membership(p.AccountID, p.SessionID); !present || !same {
		return protocol.ErrorFor(protocol.CodeForbidden)
	}
	if err := h.service.CanLeaveAtPortal(sock.lease); err != nil {
		return err
	}
	// Check persistent farm is reachable before dropping town; unavailable
	// DB or invalid checkpoint leaves the current town actor untouched.
	op, stop := context.WithTimeout(ctx, requestTimeout)
	defer stop()
	h.cancelFishingHeld(p.AccountID, p.FarmID)
	read, err := h.farmMovement.service.Read(op, p.AccountID, p.FarmID)
	if err != nil {
		return mapFarmError(err)
	}
	st, err := domain.Decode(domain.Farm{SchemaVersion: read.Snapshot.SchemaVersion, LastSimulatedAt: read.Snapshot.LastSimulatedAt, Data: read.Snapshot.Data})
	if err != nil || st.InTown() || st.InInterior() || !st.NearTravel() {
		return protocol.ErrorFor(protocol.CodeInvalidAction)
	}
	if sock.ctx.Err() != nil {
		return protocol.ErrorFor(protocol.CodeForbidden)
	}
	if err = h.service.LeaveAtPortal(sock.lease); err != nil {
		return err
	}
	sock.cancel()
	return nil
}

// Called only on authenticated, durable logout, under the account gate.
// Cancel matching socket immediately; close/dirty retry is generation-safe.
func (h *TownHTTP) cancelFarmSession(revoked RevokedSession) {
	fm := h.farmMovement
	fm.mu.Lock()
	sock := fm.byAccount[revoked.AccountID]
	fm.mu.Unlock()
	if sock == nil || sock.p.SessionID != revoked.SessionID {
		return
	}
	sock.cancel()
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	if err := fm.service.CancelMovementSession(ctx, sock.p.AccountID, sock.p.FarmID, sock.p.SessionID); err != nil {
		log.Print("MMO farm logout checkpoint unavailable; retry scheduled")
	}
}

func (h *TownHTTP) serveFarmSocket(w http.ResponseWriter, r *http.Request, p Principal, token string) {
	release, acquired := h.accountGates.tryAcquire(p.AccountID)
	if !acquired {
		writeError(w, protocol.CodeUnavailable)
		return
	}
	defer func() {
		if release != nil {
			release()
		}
	}()
	if err := h.revalidateMutation(r.Context(), p, token); err != nil {
		release()
		writeBackendError(w, err)
		return
	}
	if present, _ := h.indoorMembership(p); present {
		release()
		writeError(w, protocol.CodeForbidden)
		return
	}
	if present, _ := h.service.Membership(p.AccountID, p.SessionID); present {
		release()
		writeError(w, protocol.CodeForbidden)
		return
	}
	w.Header().Del("Content-Type")
	opts := &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled, Subprotocols: []string{protocol.MovementPredictionSubprotocol}}
	if h.farmMovement.cadenceV3 {
		opts.Subprotocols = append([]string{protocol.FarmCadenceV3Subprotocol}, opts.Subprotocols...)
		if h.farmMovement.cadenceV31 {
			opts.Subprotocols = append([]string{protocol.FarmCadenceV31Subprotocol}, opts.Subprotocols...)
		}
	}
	conn, err := websocket.Accept(w, r, opts)
	if err != nil {
		release()
		return
	}
	defer conn.CloseNow()
	ctx, cancel := context.WithCancel(h.ctx)
	defer cancel()
	fm := h.farmMovement
	op, stop := context.WithTimeout(ctx, requestTimeout)
	h.cancelFishingHeld(p.AccountID, p.FarmID)
	lease, initial, err := fm.service.OpenMovement(op, p.AccountID, p.FarmID, p.SessionID)
	stop()
	if err != nil {
		release()
		return
	}
	next := &farmSocket{p: p, token: token, ctx: ctx, lease: lease, generation: initial.Generation, cancel: cancel, frames: make(chan farmservice.FarmPose, 1)}
	if conn.Subprotocol() == protocol.FarmCadenceV3Subprotocol || conn.Subprotocol() == protocol.FarmCadenceV31Subprotocol {
		next.v3 = newFarmV3Socket()
		next.v3.delta = conn.Subprotocol() == protocol.FarmCadenceV31Subprotocol
	}
	fm.mu.Lock()
	if old := fm.byAccount[p.AccountID]; old != nil {
		old.cancel()
		if fm.byFarm[old.p.FarmID] == old {
			delete(fm.byFarm, old.p.FarmID)
		}
	}
	fm.byAccount[p.AccountID] = next
	fm.byFarm[p.FarmID] = next
	fm.mu.Unlock()
	release()
	release = nil
	defer h.releaseFarmSocket(next)
	conn.SetReadLimit(protocol.MaxMoveMessageBytes)
	var workerDone chan struct{}
	if next.v3 != nil {
		conn.SetReadLimit(protocol.MaxFarmV3ActionBytes)
		workerDone = make(chan struct{})
		go func() { defer close(workerDone); h.runFarmV3Actions(next) }()
		defer func() { cancel(); <-workerDone }()
	}
	done := make(chan struct{})
	go func() { defer close(done); defer cancel(); h.readFarmInputs(ctx, conn, lease, next) }()
	defer func() { cancel(); _ = conn.CloseNow(); <-done }()
	h.writeFarmFrames(ctx, conn, next, initial, token)
}

func (h *TownHTTP) releaseFarmSocket(s *farmSocket) {
	if h.fishing != nil {
		if release, ok := h.accountGates.acquireCleanup(h.ctx, s.p.AccountID); ok {
			defer release()
			if h.ctx.Err() == nil {
				h.cancelFishingSocketHeld(s.p.AccountID, s.p.SessionID, s, nil)
			}
		}
	}
	fm := h.farmMovement
	// Never hold the routing map lock during disk IO. When fishing is wired,
	// the account gate orders this checkpoint with its active attempt. Exact
	// movement generation prevents delayed cleanup closing a replacement.
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	err := fm.service.CloseMovement(ctx, s.lease)
	stop()
	if err != nil && !errors.Is(err, storage.ErrUnauthenticated) {
		log.Print("MMO farm disconnect checkpoint unavailable; retry scheduled")
	}
	fm.mu.Lock()
	defer fm.mu.Unlock()
	if fm.byFarm[s.p.FarmID] == s {
		delete(fm.byFarm, s.p.FarmID)
	}
	if fm.byAccount[s.p.AccountID] == s {
		delete(fm.byAccount, s.p.AccountID)
	}
}
func (h *TownHTTP) readFarmInputs(ctx context.Context, conn *websocket.Conn, lease farmservice.MovementLease, sock *farmSocket) {
	b := townBudget{tokens: 30, updated: time.Now()}
	for {
		typ, raw, err := conn.Read(ctx)
		if err != nil || typ != websocket.MessageText {
			return
		}
		var ok bool
		b, ok = takeTownToken(b, time.Now(), 60, 30)
		if !ok {
			return
		}
		if sock.v3 != nil && len(raw) <= protocol.MaxFarmV3ActionBytes {
			var envelope struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(raw, &envelope) != nil {
				return
			}
			if envelope.Type == protocol.FarmV3ActionType {
				decode := protocol.DecodeFarmV3Action
				if sock.v3.delta {
					decode = protocol.DecodeFarmV31Action
				}
				action, actionErr := decode(raw)
				if actionErr != nil {
					return
				}
				if action.Generation != sock.generation || action.OpSeq != sock.v3.lastOp+1 {
					return
				}
				sock.v3.lastOp = action.OpSeq
				select {
				case sock.v3.actions <- action:
				default:
					return
				}
				continue
			}
		}
		req, err := protocol.DecodeMove(raw)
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
				err = h.farmMovement.service.MoveInputBeforeMotion(lease, req.Seq, req.Direction, func() { h.cancelFishingSocketHeld(sock.p.AccountID, sock.p.SessionID, sock, nil) })
			}()
		} else {
			err = h.farmMovement.service.MoveInput(lease, req.Seq, req.Direction)
		}
		if err != nil {
			return
		}
	}
}

// Only an explicitly negotiated socket receives the private self envelope.
// FarmPose's V1 JSON remains exactly the original fields for legacy peers.
func encodeFarmMovementFrame(p farmservice.FarmPose, predict bool) ([]byte, error) {
	if !predict {
		return json.Marshal(p)
	}
	if p.Prediction.Generation != p.Generation || p.Prediction.AcceptedSeq != p.AckSeq ||
		p.Prediction.ProcessedSeq != p.AckSeq || !p.Prediction.Valid(p.ServerTick, p.Moving) ||
		(p.Prediction.ActorStep > 0 && p.Prediction.ProcessedTick != p.ServerTick) {
		return nil, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	return json.Marshal(struct {
		Type string                `json:"type"`
		Pose farmservice.FarmPose  `json:"pose"`
		Self protocol.MovementSelf `json:"self"`
	}{protocol.FarmPredictionMessageType, p, p.Prediction})
}
func (h *TownHTTP) writeFarmFrames(ctx context.Context, conn *websocket.Conn, s *farmSocket, initial farmservice.FarmPose, token string) {
	fm := h.farmMovement
	auth := time.NewTicker(townAuthPeriod)
	defer auth.Stop()
	heartbeat := time.NewTicker(townHeartbeatPeriod)
	defer heartbeat.Stop()
	lastTick := initial.ServerTick
	publish := func(p farmservice.FarmPose) bool {
		raw, err := encodeFarmMovementFrame(p, conn.Subprotocol() == protocol.MovementPredictionSubprotocol || s.v3 != nil)
		if err != nil {
			return false
		}
		wctx, stop := context.WithTimeout(ctx, townWriteDeadline)
		defer stop()
		return conn.Write(wctx, websocket.MessageText, raw) == nil
	}
	var events <-chan []byte
	if s.v3 != nil {
		events = s.v3.events
	}
	if !publish(initial) {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case raw := <-events:
			wctx, stop := context.WithTimeout(ctx, townWriteDeadline)
			err := conn.Write(wctx, websocket.MessageText, raw)
			stop()
			s.v3.written(len(raw))
			if err != nil {
				return
			}
		case p := <-s.frames:
			if p.Generation != s.generation || p.ServerTick <= lastTick {
				continue
			}
			if !publish(p) {
				return
			}
			lastTick = p.ServerTick
		case <-auth.C:
			if err := h.revalidateMutation(ctx, s.p, token); err != nil {
				return
			}
			if _, err := fm.service.MovementPose(s.lease); err != nil {
				return
			}
		case <-heartbeat.C:
			ping, stop := context.WithTimeout(ctx, townHeartbeatDeadline)
			err := conn.Ping(ping)
			stop()
			if err != nil || fm.service.TouchMovement(s.lease) != nil {
				return
			}
		}
	}
}
