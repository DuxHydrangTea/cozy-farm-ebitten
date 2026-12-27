package server

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/indoor"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"github.com/coder/websocket"
)

type indoorHTTP struct {
	service *indoor.Service
	mu      sync.Mutex
	sockets map[string]*indoorSocket
}
type indoorSocket struct {
	p          Principal
	token      string
	ctx        context.Context
	cancel     context.CancelFunc
	lease      indoor.Lease
	generation uint64
	frames     chan indoor.Pose
}

func indoorIdentity(p Principal) indoor.Identity {
	return indoor.Identity{AccountID: p.AccountID, FarmID: p.FarmID, SessionID: p.SessionID}
}
func (h *TownHTTP) indoorMembership(p Principal) (bool, bool) {
	if h.indoor == nil {
		return false, false
	}
	return h.indoor.service.Membership(indoorIdentity(p))
}
func (h *TownHTTP) indoorSocketFor(p Principal) *indoorSocket {
	if h.indoor == nil {
		return nil
	}
	h.indoor.mu.Lock()
	defer h.indoor.mu.Unlock()
	s := h.indoor.sockets[p.FarmID]
	if s == nil || s.p != p || s.ctx.Err() != nil {
		return nil
	}
	return s
}
func (h *TownHTTP) runIndoorTicks() {
	defer h.wg.Done()
	t := time.NewTicker(time.Second / indoor.TickHz)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
			ev := h.indoor.service.Tick()
			h.indoor.mu.Lock()
			for _, e := range ev {
				sock := h.indoor.sockets[e.FarmID]
				if sock == nil || sock.generation != e.Pose.Generation {
					continue
				}
				select {
				case <-sock.frames:
				default:
				}
				select {
				case sock.frames <- e.Pose:
				default:
				}
			}
			h.indoor.mu.Unlock()
		}
	}
}
func indoorPath(path string) bool {
	return path == protocol.RouteIndoorEnter || path == protocol.RouteIndoorLeave || path == protocol.RouteIndoorWS
}
func generationHeader(r *http.Request, name string) (uint64, error) {
	v := r.Header.Values(name)
	if len(v) == 0 {
		return 0, nil
	}
	if len(v) != 1 {
		return 0, protocol.ErrorFor(protocol.CodeInvalidRequest)
	}
	n, err := strconv.ParseUint(v[0], 10, 64)
	if err != nil || n == 0 || name == protocol.IndoorGenerationHeader && n > math.MaxInt64 || strconv.FormatUint(n, 10) != v[0] {
		return 0, protocol.ErrorFor(protocol.CodeInvalidRequest)
	}
	return n, nil
}
func (h *TownHTTP) serveIndoorTransition(w http.ResponseWriter, r *http.Request, p Principal) {
	req, err := protocol.DecodeIndoorTransition(r.Body)
	if err != nil {
		writeBackendError(w, err)
		return
	}
	header := protocol.IndoorGenerationHeader
	if r.URL.Path == protocol.RouteIndoorEnter {
		header = protocol.FarmGenerationHeader
	}
	gen, err := generationHeader(r, header)
	if err != nil || gen == 0 {
		writeError(w, protocol.CodeInvalidRequest)
		return
	}
	token, _ := bearer(r)
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	stop := context.AfterFunc(h.ctx, cancel)
	defer stop()
	done, err := h.admitFarmHTTP(ctx, p, token, true)
	if err != nil {
		writeBackendError(w, err)
		return
	}
	// Finish admission before writing to an arbitrary-speed HTTP peer.
	if r.URL.Path == protocol.RouteIndoorEnter {
		res, err := func() (protocol.IndoorEnterResponse, error) {
			defer done()
			return h.enterIndoor(ctx, p, gen, req.ExpectedRevision)
		}()
		writeResult(w, http.StatusOK, res, err)
		return
	}
	err = func() error {
		defer done()
		return h.leaveIndoor(ctx, p, gen, req.ExpectedRevision)
	}()
	if err != nil {
		writeBackendError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Caller owns account gate and revalidated bearer. Fishing runtime may
// install its pending guard at composition, without changing this route.
func (h *TownHTTP) enterIndoor(ctx context.Context, p Principal, gen uint64, rev int64) (protocol.IndoorEnterResponse, error) {
	var zero protocol.IndoorEnterResponse
	if present, _ := h.indoorMembership(p); present {
		return zero, protocol.ErrorFor(protocol.CodeForbidden)
	}
	if present, _ := h.service.Membership(p.AccountID, p.SessionID); present {
		return zero, protocol.ErrorFor(protocol.CodeForbidden)
	}
	if h.indoorEntryBlocked != nil && h.indoorEntryBlocked(p.AccountID, p.FarmID) {
		return zero, protocol.ErrorFor(protocol.CodeActionBusy)
	}
	sock := h.farmSocketFor(p)
	if sock == nil || sock.ctx.Err() != nil || sock.p != p || sock.generation != gen {
		return zero, protocol.ErrorFor(protocol.CodeForbidden)
	}
	anchor, committed, err := h.farmMovement.service.EnterIndoorAtDoor(ctx, sock.lease, rev)
	if err != nil {
		return zero, mapFarmError(err)
	}
	sock.cancel()
	// Entry is durable but no actor published if the request disappeared
	// or the room is at capacity. Farm reconnect recovers verified doorstep.
	if ctx.Err() != nil || h.ctx.Err() != nil {
		return zero, protocol.ErrorFor(protocol.CodeUnavailable)
	}
	_, pose, err := h.indoor.service.Open(indoorIdentity(p), anchor, committed)
	if err != nil {
		return zero, err
	}
	return protocol.IndoorEnterResponse{Revision: committed, RoomID: pose.RoomID}, nil
}
func checkpointFarm(r farmservice.ReadResult) domain.Farm {
	return domain.Farm{SchemaVersion: r.Snapshot.SchemaVersion, LastSimulatedAt: r.Snapshot.LastSimulatedAt, Data: r.Snapshot.Data}
}
func (h *TownHTTP) leaveIndoor(ctx context.Context, p Principal, gen uint64, rev int64) error {
	s := h.indoorSocketFor(p)
	if s == nil || s.generation != gen {
		return protocol.ErrorFor(protocol.CodeForbidden)
	}
	ticket, pose, err := h.indoor.service.BeginExit(s.lease, rev)
	if err != nil {
		return err
	}
	invalidate := func() {
		if h.indoor.service.Invalidate(ticket) == nil {
			s.cancel()
		}
	}
	read, err := h.farmMovement.service.ReadCommitted(ctx, p.AccountID, p.FarmID)
	if err != nil {
		// A corrupt/missing/mismatched owned checkpoint is known unusable.
		// A transient repository/read cancellation has no evidence of changed
		// geometry, so thaw the exact old actor without claiming a successful exit.
		if errors.Is(err, domain.ErrSnapshot) || errors.Is(err, storage.ErrNotFound) || errors.Is(err, storage.ErrForbidden) {
			invalidate()
		} else {
			_ = h.indoor.service.Abort(ticket)
		}
		return mapFarmError(err)
	}
	anchor, err := domain.LoadIndoorAnchor(checkpointFarm(read))
	if err != nil {
		invalidate()
		return protocol.ErrorFor(protocol.CodeStaleRevision)
	}
	// Detect validated same-revision layout/exterior divergence before any
	// native validation or context cancellation can mask that known mismatch.
	if err = h.indoor.service.CheckExitCheckpoint(ticket, read.Snapshot.Revision, anchor); err != nil {
		s.cancel()
		return err
	}
	_, err = domain.VerifyIndoorExit(ctx, checkpointFarm(read), pose)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			_ = h.indoor.service.Abort(ticket)
		} else {
			invalidate()
		}
		return mapFarmError(err)
	}
	if _, err = h.indoor.service.FinishExit(ticket, rev, anchor); err != nil {
		if h.indoor.service.Abort(ticket) != nil {
			s.cancel()
		}
		return err
	}
	s.cancel()
	return nil
}
func (h *TownHTTP) cancelIndoorSession(r RevokedSession) {
	if h.indoor == nil {
		return
	}
	h.indoor.service.RevokeSession(r.AccountID, r.SessionID)
	h.indoor.mu.Lock()
	defer h.indoor.mu.Unlock()
	for _, s := range h.indoor.sockets {
		if s.p.AccountID == r.AccountID && s.p.SessionID == r.SessionID {
			s.cancel()
		}
	}
}
func (h *TownHTTP) serveIndoorSocket(w http.ResponseWriter, r *http.Request, p Principal, token string) {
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
		writeBackendError(w, err)
		return
	}
	if present, same := h.indoorMembership(p); !present || !same {
		writeError(w, protocol.CodeForbidden)
		return
	}
	if present, _ := h.service.Membership(p.AccountID, p.SessionID); present {
		writeError(w, protocol.CodeForbidden)
		return
	}
	// Do not replace a current connection on malformed/non-WebSocket GET.
	w.Header().Del("Content-Type")
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	lease, initial, err := h.indoor.service.Reconnect(indoorIdentity(p))
	if err != nil {
		return
	}
	// Reconnect must verify current committed geometry before exposing a
	// snapshot, including a disconnected grace actor after an unseen revision.
	// Freeze the replacement lease during the owned read; never hold a room lock.
	tk, _, err := h.indoor.service.BeginRefresh(lease)
	if err != nil {
		h.indoor.service.Disconnect(lease)
		return
	}
	op, stop := context.WithTimeout(r.Context(), requestTimeout)
	stopOnShutdown := context.AfterFunc(h.ctx, stop)
	read, err := h.farmMovement.service.ReadCommitted(op, p.AccountID, p.FarmID)
	stopOnShutdown()
	stop()
	if err != nil {
		_ = h.indoor.service.Abort(tk)
		h.indoor.service.Disconnect(lease)
		return
	}
	anchor, err := domain.LoadIndoorAnchor(checkpointFarm(read))
	if err != nil {
		_ = h.indoor.service.Invalidate(tk)
		return
	}
	if err = h.indoor.service.FinishRefresh(tk, read.Snapshot.Revision, anchor); err != nil {
		return
	}
	initial, err = h.indoor.service.Snapshot(lease)
	if err != nil {
		return
	}
	ctx, cancel := context.WithCancel(h.ctx)
	defer cancel()
	next := &indoorSocket{p: p, token: token, ctx: ctx, cancel: cancel, lease: lease, generation: initial.Generation, frames: make(chan indoor.Pose, 1)}
	h.indoor.mu.Lock()
	if old := h.indoor.sockets[p.FarmID]; old != nil {
		old.cancel()
	}
	h.indoor.sockets[p.FarmID] = next
	h.indoor.mu.Unlock()
	release()
	release = nil
	defer func() {
		h.indoor.service.Disconnect(lease)
		h.indoor.mu.Lock()
		if h.indoor.sockets[p.FarmID] == next {
			delete(h.indoor.sockets, p.FarmID)
		}
		h.indoor.mu.Unlock()
	}()
	conn.SetReadLimit(protocol.MaxMoveMessageBytes)
	done := make(chan struct{})
	go func() { defer close(done); defer cancel(); h.readIndoorInputs(ctx, conn, lease) }()
	defer func() { cancel(); _ = conn.CloseNow(); <-done }()
	h.writeIndoorFrames(ctx, conn, next, initial, token)
}
func (h *TownHTTP) readIndoorInputs(ctx context.Context, conn *websocket.Conn, lease indoor.Lease) {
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
		req, err := protocol.DecodeMove(raw)
		if err != nil {
			return
		}
		if err = h.indoor.service.MoveInput(lease, req.Seq, req.Direction); err != nil {
			// Valid inputs during a frozen transaction are dropped without ack.
			// No backlog or held direction survives; the client sends fresh seq.
			if protocol.ErrorCodeOf(err) == protocol.CodeUnavailable {
				continue
			}
			return
		}
	}
}
func (h *TownHTTP) writeIndoorFrames(ctx context.Context, conn *websocket.Conn, s *indoorSocket, initial indoor.Pose, token string) {
	auth := time.NewTicker(townAuthPeriod)
	defer auth.Stop()
	heartbeat := time.NewTicker(townHeartbeatPeriod)
	defer heartbeat.Stop()
	lastTick := initial.ServerTick
	publish := func(p indoor.Pose) bool {
		raw, err := json.Marshal(protocol.IndoorPose{Type: "indoor_pose", RoomID: p.RoomID, Generation: p.Generation, AckSeq: p.AckSeq, ServerTick: p.ServerTick, Revision: p.Revision, X: p.X, Y: p.Y, Facing: p.Facing, Moving: p.Moving, Busy: p.Busy})
		if err != nil {
			return false
		}
		wctx, stop := context.WithTimeout(ctx, townWriteDeadline)
		defer stop()
		return conn.Write(wctx, websocket.MessageText, raw) == nil
	}
	if !publish(initial) {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case p := <-s.frames:
			if p.Generation != s.generation || p.ServerTick <= lastTick {
				continue
			}
			if !publish(p) {
				return
			}
			lastTick = p.ServerTick
		case <-auth.C:
			if h.revalidateMutation(ctx, s.p, token) != nil {
				return
			}
			if _, err := h.indoor.service.Snapshot(s.lease); err != nil {
				return
			}
		case <-heartbeat.C:
			ping, stop := context.WithTimeout(ctx, townHeartbeatDeadline)
			err := conn.Ping(ping)
			stop()
			if err != nil || h.indoor.service.Touch(s.lease) != nil {
				return
			}
		}
	}
}
func farmResponse(read farmservice.ReadResult) protocol.FarmResponse {
	return protocol.FarmResponse{FarmID: read.Snapshot.FarmID, SchemaVersion: read.Snapshot.SchemaVersion, Revision: read.Snapshot.Revision, ServerTime: read.ServerTime.UTC(), LastSimulatedAt: read.Snapshot.LastSimulatedAt.UTC(), Snapshot: json.RawMessage(read.Snapshot.Data)}
}

// Account gate is held by Handler. Grace/alternate session is an owned
// read-only view; no unmanaged catchup can change collision/revision.
func (h *TownHTTP) readInMode(ctx context.Context, p Principal) (protocol.FarmResponse, error) {
	fs := h.farmMovement.service
	if present, same := h.indoorMembership(p); present {
		sock := h.indoorSocketFor(p)
		if !same || sock == nil {
			read, err := fs.ReadCommitted(ctx, p.AccountID, p.FarmID)
			return farmResponse(read), mapFarmError(err)
		}
		ticket, _, err := h.indoor.service.BeginRefresh(sock.lease)
		if err != nil {
			return protocol.FarmResponse{}, err
		}
		read, err := fs.Read(ctx, p.AccountID, p.FarmID)
		verified := read
		if err != nil { // A bounded catchup can have committed partial progress.
			var verifyErr error
			verified, verifyErr = fs.ReadCommitted(ctx, p.AccountID, p.FarmID)
			if verifyErr != nil {
				_ = h.indoor.service.Invalidate(ticket)
				return protocol.FarmResponse{}, mapFarmError(err)
			}
		}
		anchor, aerr := domain.LoadIndoorAnchor(checkpointFarm(verified))
		if aerr != nil {
			_ = h.indoor.service.Invalidate(ticket)
			return protocol.FarmResponse{}, mapFarmError(aerr)
		}
		if finishErr := h.indoor.service.FinishRefresh(ticket, verified.Snapshot.Revision, anchor); finishErr != nil {
			return protocol.FarmResponse{}, finishErr
		}
		return farmResponse(read), mapFarmError(err)
	}
	read, err := fs.ReadBeforeSync(ctx, p.AccountID, p.FarmID, func() { h.cancelFishingHeld(p.AccountID, p.FarmID) })
	return farmResponse(read), mapFarmError(err)
}

// Read back the owned checkpoint only once per successful furniture command,
// not per frame. If verification fails, remove the stale actor. The immutable
// committed receipt remains valid and is returned exactly.
func (h *TownHTTP) reconcileIndoor(ctx context.Context, p Principal, ticket indoor.Ticket, revision int64, refresh bool) {
	read, err := h.farmMovement.service.ReadCommitted(ctx, p.AccountID, p.FarmID)
	if err != nil {
		_ = h.indoor.service.Invalidate(ticket)
		return
	}
	anchor, err := domain.LoadIndoorAnchor(checkpointFarm(read))
	if err != nil || (!refresh && read.Snapshot.Revision != revision) || (refresh && read.Snapshot.Revision < revision) {
		_ = h.indoor.service.Invalidate(ticket)
		return
	}
	if refresh {
		err = h.indoor.service.FinishRefresh(ticket, read.Snapshot.Revision, anchor)
	} else {
		err = h.indoor.service.FinishFurniture(ticket, revision, anchor)
	}
	if err != nil {
		_ = h.indoor.service.Invalidate(ticket)
	}
}
func (h *TownHTTP) commandIndoorCallback(p Principal, loc domain.CommandLocation, echo commandModeEcho, rev int64, ticket *indoor.Ticket, captured, prepared *bool) (farmservice.CommandMode, error) {
	if h.ctx.Err() != nil {
		return farmservice.CommandMode{}, storage.ErrUnavailable
	}
	if loc != domain.LocationInterior || echo.indoor == 0 {
		return farmservice.CommandMode{}, storage.ErrForbidden
	}
	if present, _ := h.service.Membership(p.AccountID, p.SessionID); present {
		return farmservice.CommandMode{}, storage.ErrForbidden
	}
	sock := h.indoorSocketFor(p)
	if sock == nil || sock.generation != echo.indoor || echo.bearer == "" || sock.token != echo.bearer {
		return farmservice.CommandMode{}, storage.ErrForbidden
	}
	tk, pose, err := h.indoor.service.BeginFurniture(sock.lease, rev)
	if err != nil {
		return farmservice.CommandMode{}, err
	}
	*ticket = tk
	*captured = true
	return farmservice.CommandMode{Indoor: &pose, IndoorPrepared: func() { *prepared = true }}, nil
}
