package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"github.com/coder/websocket"
)

const (
	indoorRoomV1        = "river.main-house"
	indoorWidthV1       = 192
	indoorHeightV1      = 160
	indoorFrameLimit    = 1024
	indoorSendInterval  = 50 * time.Millisecond
	indoorKeepalive     = 500 * time.Millisecond
	indoorPoseFreshness = 1500 * time.Millisecond
)

// IndoorTransport adds only authenticated private-room transport. A shell
// must stop its previous mode's input before transition, and may display a
// mode only after an actual socket and identity-checked snapshot agree.
type IndoorTransport interface {
	EnterIndoor(context.Context, Auth, *FarmSocket, int64) (protocol.IndoorEnterResponse, error)
	LeaveIndoor(context.Context, Auth, *IndoorSocket, int64) error
	OpenIndoorSocket(context.Context, Auth) (*IndoorSocket, error)
	RecoverIndoorMode(context.Context, Auth) (IndoorRecovery, error)
	IndoorFurnitureCommand(context.Context, Auth, *IndoorSocket, IndoorFurnitureIntent) (protocol.CommandResponse, error)
	ReplayIndoorFurniture(context.Context, Auth, IndoorFurnitureIntent) (protocol.CommandResponse, error)
}

var _ IndoorTransport = (*HTTP)(nil)

// IndoorFarmPredictionRecoveryAPI keeps the farm wire rollout opt-in across
// a verified room-to-farm return or recovery, without changing room transport.
type IndoorFarmPredictionRecoveryAPI interface {
	RecoverIndoorModeWithFarmPrediction(context.Context, Auth) (IndoorRecovery, error)
}

var _ IndoorFarmPredictionRecoveryAPI = (*HTTP)(nil)

// ErrIndoorNotReady is a local preflight rejection: this call sent no POST.
// Wait for a stopped, acknowledged, non-busy pose at the exact revision.
// ErrResponse/ErrTransport after a POST remains an ambiguous outcome.
var ErrIndoorNotReady = errors.New("MMO indoor transition or furniture not ready")

// Required fields include all false/zero values emitted by the server.
// Never expose an arbitrary map or use server bytes as local game state.
type indoorPoseWire struct {
	Type       string             `json:"type" required:"true"`
	RoomID     string             `json:"room_id" required:"true"`
	Generation uint64             `json:"generation" required:"true"`
	AckSeq     uint64             `json:"ack_seq" required:"true"`
	ServerTick uint64             `json:"server_tick" required:"true"`
	Revision   int64              `json:"revision" required:"true"`
	X          float64            `json:"x" required:"true"`
	Y          float64            `json:"y" required:"true"`
	Facing     protocol.Direction `json:"facing" required:"true"`
	Moving     bool               `json:"moving" required:"true"`
	Busy       bool               `json:"busy" required:"true"`
}

func decodeIndoorPose(raw []byte) (protocol.IndoorPose, error) {
	var p indoorPoseWire
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), indoorFrameLimit, &p) != nil ||
		p.Type != "indoor_pose" || p.RoomID != indoorRoomV1 || p.Generation == 0 || p.Generation > math.MaxInt64 ||
		p.AckSeq > math.MaxInt64 || p.Revision < 0 || !farmDirection(p.Facing, false) ||
		math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) ||
		p.X < 0 || p.X >= indoorWidthV1 || p.Y < 0 || p.Y >= indoorHeightV1 || p.Busy && p.Moving {
		return protocol.IndoorPose{}, ErrResponse
	}
	return protocol.IndoorPose(p), nil
}

// IndoorLease is local correlation only. It contains no server secret,
// token, durable actor capability or coordinates, and is never serialized.
type IndoorLease struct {
	AccountID, FarmID      string
	Connection, Generation uint64
}

var indoorConnectionEpoch atomic.Uint64

func nextIndoorConnection() (uint64, bool) {
	for {
		old := indoorConnectionEpoch.Load()
		if old == math.MaxUint64 {
			return 0, false
		}
		if indoorConnectionEpoch.CompareAndSwap(old, old+1) {
			return old + 1, true
		}
	}
}

type IndoorSocket struct {
	origin         *HTTP
	accessDigest   [32]byte
	conn           *websocket.Conn
	ctx            context.Context
	cancel         context.CancelFunc
	done           chan struct{}
	closeOnce      sync.Once
	workers        sync.WaitGroup
	mu             sync.Mutex
	pose           protocol.IndoorPose
	lastReceived   time.Time // monotonic timestamp of last fully validated frame
	lease          IndoorLease
	desired        protocol.Direction
	requireRelease bool
	sent, sending  uint64
	sentDirection  protocol.Direction
	err            error
}

// HTTP errors carry only whitelisted code/status, never remote message text.
// websocket.Dial retains at most 1024 response bytes; truncated/oversized
// failure bodies cannot authorize the recovery farm probe.
func indoorDialError(res *http.Response) error {
	if res == nil {
		return ErrTransport
	}
	var raw []byte
	if res.Body != nil {
		defer res.Body.Close()
		if res.ContentLength >= 0 && res.ContentLength < indoorFrameLimit {
			b, e := io.ReadAll(io.LimitReader(res.Body, indoorFrameLimit+1))
			if e == nil && int64(len(b)) == res.ContentLength {
				raw = b
			}
		}
	}
	return &Error{Status: res.StatusCode, Code: responseErrorCode(raw)}
}

func (h *HTTP) verifyIndoorIdentity(ctx context.Context, a Auth) (Profile, error) {
	if !validAuth(a) {
		return Profile{}, ErrResponse
	}
	me, e := h.Me(ctx, a.AccessToken)
	if e != nil {
		return Profile{}, e
	}
	if me.Account != a.Account || me.FarmID != a.FarmID {
		return Profile{}, ErrIdentity
	}
	return me, nil
}

func (h *HTTP) OpenIndoorSocket(ctx context.Context, a Auth) (*IndoorSocket, error) {
	if _, e := h.verifyIndoorIdentity(ctx, a); e != nil {
		return nil, e
	}
	return h.openIndoorSocketVerified(ctx, a)
}

// The caller has already verified /me for this exact token. The private
// pose intentionally includes no account/farm IDs, so it cannot substitute
// for that identity check when constructing a local lease.
func (h *HTTP) openIndoorSocketVerified(ctx context.Context, a Auth) (*IndoorSocket, error) {
	if !validAuth(a) {
		return nil, ErrResponse
	}
	digest, e := auth.DigestToken(a.AccessToken)
	if e != nil {
		return nil, ErrResponse
	}
	u := *h.base
	u.Path = protocol.RouteIndoorWS
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	header := http.Header{"Authorization": []string{"Bearer " + a.AccessToken}}
	dial, stop := context.WithTimeout(ctx, requestTimeout)
	defer stop()
	conn, res, e := websocket.Dial(dial, u.String(), &websocket.DialOptions{HTTPClient: h.http, HTTPHeader: header, CompressionMode: websocket.CompressionDisabled})
	if e != nil {
		return nil, indoorDialError(res)
	}
	conn.SetReadLimit(indoorFrameLimit)
	first, stopFirst := context.WithTimeout(dial, indoorPoseFreshness)
	typ, raw, e := conn.Read(first)
	received := time.Now()
	stopFirst()
	if e != nil {
		_ = conn.CloseNow()
		return nil, ErrTransport
	}
	p, e := decodeIndoorPose(raw)
	if typ != websocket.MessageText || e != nil || p.AckSeq != 0 || p.Busy || p.Moving {
		_ = conn.CloseNow()
		return nil, ErrResponse
	}
	epoch, ok := nextIndoorConnection()
	if !ok {
		_ = conn.CloseNow()
		return nil, ErrTransport
	}
	life, cancel := context.WithCancel(context.Background())
	s := &IndoorSocket{origin: h, accessDigest: digest, conn: conn, ctx: life, cancel: cancel, done: make(chan struct{}), pose: p, lastReceived: received,
		lease: IndoorLease{AccountID: a.Account.ID, FarmID: a.FarmID, Connection: epoch, Generation: p.Generation}, desired: protocol.DirectionStop, sentDirection: protocol.DirectionStop}
	s.workers.Add(2)
	go func() { defer s.workers.Done(); s.readLoop() }()
	go func() { defer s.workers.Done(); s.writeLoop() }()
	go func() { s.workers.Wait(); close(s.done) }()
	return s, nil
}

func (s *IndoorSocket) close(err error) {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.err = err
		s.desired = protocol.DirectionStop
		// Publish terminal state before allowing another method to see the socket.
		s.cancel()
		s.mu.Unlock()
		_ = s.conn.CloseNow()
	})
}
func (s *IndoorSocket) Close()                { s.close(nil) }
func (s *IndoorSocket) Done() <-chan struct{} { return s.done }
func (s *IndoorSocket) Err() error            { s.mu.Lock(); defer s.mu.Unlock(); return s.err }

// freshLocked trusts only age of the last fully validated frame, never
// a local keepalive write or a server tick translated into wall clock.
func (s *IndoorSocket) freshLocked(now time.Time) bool {
	age := now.Sub(s.lastReceived)
	return s.ctx.Err() == nil && !s.lastReceived.IsZero() && age >= 0 && age < indoorPoseFreshness
}
func (s *IndoorSocket) LatestPose() (protocol.IndoorPose, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.freshLocked(time.Now()) {
		return protocol.IndoorPose{}, false
	}
	return s.pose, true
}
func (s *IndoorSocket) Lease() (IndoorLease, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.freshLocked(time.Now()) {
		return IndoorLease{}, false
	}
	return s.lease, true
}

// SetDirection only updates latest local input; stop is allowed while fresh.
// Busy discards held input. A synthetic stop from focus loss, modal or
// transition must never clear the physical-release latch.
func (s *IndoorSocket) SetDirection(d protocol.Direction) bool {
	if d != protocol.DirectionStop && !protocol.IsMoveDirection(d) {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.freshLocked(time.Now()) {
		return false
	}
	if d == protocol.DirectionStop {
		s.desired = d
		return true
	}
	if s.pose.Busy || s.requireRelease {
		return false
	}
	s.desired = d
	return true
}

// ConfirmPhysicalNeutral is only for the shell's actual physical
// keyboard/controller neutral observation after thaw, while focused and
// input is enabled. Synthetic Stop, focus loss and programmatic modal
// suppression cannot clear a busy latch. Never call on a held control.
func (s *IndoorSocket) ConfirmPhysicalNeutral() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.freshLocked(time.Now()) || s.pose.Busy || s.desired != protocol.DirectionStop {
		return false
	}
	s.requireRelease = false
	return true
}

func (s *IndoorSocket) readLoop() {
	for {
		s.mu.Lock()
		deadline := s.lastReceived.Add(indoorPoseFreshness)
		s.mu.Unlock()
		read, stop := context.WithDeadline(s.ctx, deadline)
		typ, raw, e := s.conn.Read(read)
		received := time.Now()
		stop()
		if e != nil {
			s.close(ErrTransport)
			return
		}
		if typ != websocket.MessageText {
			s.close(ErrResponse)
			return
		}
		p, e := decodeIndoorPose(raw)
		if e != nil {
			s.close(e)
			return
		}
		s.mu.Lock()
		prev := s.pose
		fresh := s.freshLocked(received)
		valid := fresh && p.Generation == s.lease.Generation &&
			p.AckSeq >= prev.AckSeq && p.AckSeq <= max(s.sent, s.sending) &&
			p.ServerTick > prev.ServerTick && p.Revision >= prev.Revision
		if valid {
			s.pose = p
			s.lastReceived = received
			if p.Busy {
				s.desired = protocol.DirectionStop
				s.requireRelease = true
			}
		}
		s.mu.Unlock()
		if !valid {
			if !fresh {
				s.close(ErrTransport)
			} else {
				s.close(ErrResponse)
			}
			return
		}
	}
}

// Coalesce key changes into one 20Hz writer; repeat the held direction at
// 500ms only. No movement backlog/unbounded signal or client time on wire.
func (s *IndoorSocket) writeLoop() {
	t := time.NewTicker(indoorSendInterval)
	defer t.Stop()
	last := protocol.DirectionStop
	lastAt := time.Now()
	for {
		select {
		case <-s.ctx.Done():
			return
		case now := <-t.C:
			s.mu.Lock()
			desired := s.desired
			if !s.freshLocked(time.Now()) {
				s.mu.Unlock()
				s.close(ErrTransport)
				return
			}
			if desired == last && now.Sub(lastAt) < indoorKeepalive {
				s.mu.Unlock()
				continue
			}
			if s.sent >= math.MaxInt64 {
				s.mu.Unlock()
				s.close(ErrResponse)
				return
			}
			s.sending = s.sent + 1
			req := protocol.MoveRequest{Type: protocol.MoveMessageType, Seq: s.sending, Direction: desired}
			deadline := s.lastReceived.Add(indoorPoseFreshness)
			s.mu.Unlock()
			raw, e := json.Marshal(req)
			if e != nil {
				s.close(ErrResponse)
				return
			}
			ctx, stop := context.WithDeadline(s.ctx, deadline)
			e = s.conn.Write(ctx, websocket.MessageText, raw)
			stop()
			if e != nil {
				s.close(ErrTransport)
				return
			}
			s.mu.Lock()
			s.sent, s.sending, s.sentDirection = req.Seq, 0, desired
			s.mu.Unlock()
			last, lastAt = desired, now
		}
	}
}

func (h *HTTP) farmIndoorGeneration(a Auth, s *FarmSocket, rev int64) (uint64, error) {
	if !validAuth(a) || s == nil || s.origin != h || rev < 0 || rev == math.MaxInt64 {
		return 0, ErrResponse
	}
	digest, e := auth.DigestToken(a.AccessToken)
	if e != nil || digest != s.accessDigest {
		return 0, ErrIdentity
	}
	pose, lease, ok := s.StoppedWitness()
	if !ok {
		return 0, ErrIndoorNotReady
	}
	if lease.AccountID != a.Account.ID || lease.FarmID != a.FarmID {
		return 0, ErrIdentity
	}
	if pose.Revision != rev {
		return 0, ErrIndoorNotReady
	}
	return lease.Generation, nil

}

// StoppedWitness is an atomic live pose/lease witness. A move still in
// flight, or a stop not yet acknowledged, cannot authorize a furniture/exit
// request simply because the last visible pose happened to be idle.
func (s *IndoorSocket) StoppedWitness() (protocol.IndoorPose, IndoorLease, bool) {
	if s == nil {
		return protocol.IndoorPose{}, IndoorLease{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.freshLocked(time.Now()) || s.pose.Generation != s.lease.Generation || s.pose.Busy || s.pose.Moving || s.desired != protocol.DirectionStop || s.sentDirection != protocol.DirectionStop || s.sending != 0 || s.pose.AckSeq != s.sent {
		return protocol.IndoorPose{}, IndoorLease{}, false
	}
	return s.pose, s.lease, true
}

func (h *HTTP) indoorGeneration(a Auth, s *IndoorSocket, rev int64) (uint64, error) {
	if !validAuth(a) || s == nil || s.origin != h || rev < 0 || rev == math.MaxInt64 {
		return 0, ErrResponse
	}
	digest, e := auth.DigestToken(a.AccessToken)
	if e != nil || digest != s.accessDigest {
		return 0, ErrIdentity
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil || s.lease.AccountID != a.Account.ID || s.lease.FarmID != a.FarmID {
		return 0, ErrIdentity
	}
	if !s.freshLocked(time.Now()) {
		return 0, ErrIndoorNotReady
	}
	if s.pose.Generation != s.lease.Generation || s.lease.Generation == 0 || s.lease.Generation > math.MaxInt64 ||
		s.pose.Revision != rev || s.pose.Moving || s.pose.Busy || s.desired != protocol.DirectionStop || s.sentDirection != protocol.DirectionStop || s.sending != 0 || s.pose.AckSeq != s.sent {
		return 0, ErrIndoorNotReady
	}
	return s.lease.Generation, nil
}

func (h *HTTP) indoorPost(ctx context.Context, a Auth, path, header string, gen uint64, body any, want int) ([]byte, error) {
	if !validAuth(a) || gen == 0 || header == protocol.IndoorGenerationHeader && gen > math.MaxInt64 {
		return nil, ErrResponse
	}
	raw, e := json.Marshal(body)
	if e != nil || len(raw) > protocol.MaxCommandBodyBytes {
		return nil, ErrResponse
	}
	u := *h.base
	u.Path = path
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(raw))
	if e != nil {
		return nil, ErrTransport
	}
	req.Header.Set("Authorization", "Bearer "+a.AccessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(header, strconv.FormatUint(gen, 10))
	res, e := h.http.Do(req)
	if e != nil {
		return nil, ErrTransport
	}
	defer res.Body.Close()
	if res.StatusCode != want {
		if res.StatusCode >= 200 && res.StatusCode < 300 {
			return nil, ErrResponse
		}
		b, e := io.ReadAll(io.LimitReader(res.Body, 8193))
		if e != nil || len(b) > 8192 {
			b = nil
		}
		return nil, &Error{Status: res.StatusCode, Code: responseErrorCode(b)}
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, maxResponseMetadata+1))
	if e != nil || len(b) > maxResponseMetadata {
		return nil, ErrResponse
	}
	return b, nil
}

func (h *HTTP) EnterIndoor(ctx context.Context, a Auth, s *FarmSocket, rev int64) (protocol.IndoorEnterResponse, error) {
	gen, e := h.farmIndoorGeneration(a, s, rev)
	if e != nil {
		return protocol.IndoorEnterResponse{}, e
	}
	// FarmSocket's local owner metadata is supplied by its caller. Verify
	// actual authenticated /me before entry, then recheck the exact current
	// stopped generation after the read. No POST for a mismatched identity.
	if _, e = h.verifyIndoorIdentity(ctx, a); e != nil {
		return protocol.IndoorEnterResponse{}, e
	}
	gen, e = h.farmIndoorGeneration(a, s, rev)
	if e != nil {
		return protocol.IndoorEnterResponse{}, e
	}

	raw, e := h.indoorPost(ctx, a, protocol.RouteIndoorEnter, protocol.FarmGenerationHeader, gen, protocol.IndoorTransitionRequest{ExpectedRevision: rev}, http.StatusOK)
	if e != nil {
		return protocol.IndoorEnterResponse{}, e
	}
	var v struct {
		Revision int64  `json:"revision" required:"true"`
		RoomID   string `json:"room_id" required:"true"`
	}
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), indoorFrameLimit, &v) != nil || v.Revision != rev+1 || v.RoomID != indoorRoomV1 {
		return protocol.IndoorEnterResponse{}, ErrResponse
	}
	// This is not an indoor mode handle: acquire the actual authorized socket.
	return protocol.IndoorEnterResponse(v), nil
}
func (h *HTTP) LeaveIndoor(ctx context.Context, a Auth, s *IndoorSocket, rev int64) error {
	gen, e := h.indoorGeneration(a, s, rev)
	if e != nil {
		return e
	}
	raw, e := h.indoorPost(ctx, a, protocol.RouteIndoorLeave, protocol.IndoorGenerationHeader, gen, protocol.IndoorTransitionRequest{ExpectedRevision: rev}, http.StatusNoContent)
	if e != nil {
		return e
	}
	if len(raw) != 0 {
		return ErrResponse
	}
	// Caller still must verify actual farm socket before switching UI.
	return nil
}

// IndoorFurnitureIntent is immutable caller-retained request/owner identity.
// Replays cannot substitute payload, UUID or base revision; refresh/re-login
// may change access token only for the same verified account and farm.
type IndoorFurnitureIntent struct {
	account, farm string
	request       protocol.CommandRequest
	binding       commandBinding
}

func isIndoorFurniture(k protocol.CommandType) bool {
	switch k {
	case protocol.CommandFurnitureBuy, protocol.CommandFurniturePlace, protocol.CommandFurnitureMove, protocol.CommandFurnitureReclaim:
		return true
	default:
		return false
	}
}
func newIndoorFurnitureReceiptIntent(a Auth, q protocol.CommandRequest) (IndoorFurnitureIntent, error) {
	if !validAuth(a) || !isIndoorFurniture(q.Type) {
		return IndoorFurnitureIntent{}, ErrResponse
	}
	q.Payload = bytes.Clone(q.Payload)
	raw, e := json.Marshal(q)
	if e != nil {
		return IndoorFurnitureIntent{}, ErrResponse
	}
	if _, e = protocol.DecodeCommand(bytes.NewReader(raw)); e != nil {
		return IndoorFurnitureIntent{}, ErrResponse
	}
	return IndoorFurnitureIntent{account: a.Account.ID, farm: a.FarmID, request: q}, nil
}

// Only a fresh stopped room socket can create a fresh furniture intent.
// Store no connection pointer or bearer across reconnects/logouts.
func NewIndoorFurnitureIntent(a Auth, q protocol.CommandRequest, s *IndoorSocket) (IndoorFurnitureIntent, error) {
	i, e := newIndoorFurnitureReceiptIntent(a, q)
	if e != nil {
		return IndoorFurnitureIntent{}, e
	}
	if s == nil || s.origin == nil {
		return IndoorFurnitureIntent{}, ErrIndoorNotReady
	}
	gen, e := s.origin.indoorGeneration(a, s, q.ExpectedRevision)
	if e != nil {
		return IndoorFurnitureIntent{}, e
	}
	lease, ok := s.Lease()
	if !ok || lease.Connection == 0 || lease.Generation != gen {
		return IndoorFurnitureIntent{}, ErrIndoorNotReady
	}
	i.binding = commandBinding{lease.Connection, gen}
	return i, nil
}
func (i IndoorFurnitureIntent) Request() protocol.CommandRequest {
	q := i.request
	q.Payload = bytes.Clone(q.Payload)
	return q
}
func (i IndoorFurnitureIntent) valid(a Auth) bool {
	return validAuth(a) && i.account == a.Account.ID && i.farm == a.FarmID && isIndoorFurniture(i.request.Type) && i.request.RequestID != ""
}

func (h *HTTP) IndoorFurnitureCommand(ctx context.Context, a Auth, s *IndoorSocket, i IndoorFurnitureIntent) (protocol.CommandResponse, error) {
	if !i.valid(a) {
		return protocol.CommandResponse{}, modePreflight(ErrIdentity)
	}
	q := i.Request()
	gen, e := h.indoorGeneration(a, s, q.ExpectedRevision)
	if e != nil {
		return protocol.CommandResponse{}, modePreflight(e)
	}
	original, lease, stopped := s.StoppedWitness()
	if !stopped || lease.Generation != gen || !i.binding.live() || i.binding != (commandBinding{lease.Connection, gen}) {
		return protocol.CommandResponse{}, modePreflight(ErrIndoorNotReady)
	}
	if e = h.verifyCurrentMode(ctx, a, &q.ExpectedRevision); e != nil {
		return protocol.CommandResponse{}, e
	}
	// Current owned GET refreshes private room collision through a short
	// server freeze. Await its actual thaw frame, never substitute new
	// position, revision, connection or generation; no movement/POST retry.
	wait, cancel := context.WithTimeout(ctx, 550*time.Millisecond)
	defer cancel()
	ticker := time.NewTicker(15 * time.Millisecond)
	defer ticker.Stop()
	for {
		p, live := s.LatestPose()
		l, owned := s.Lease()
		if !live || !owned || l != lease || p.Generation != original.Generation || p.Revision != original.Revision || p.X != original.X || p.Y != original.Y || p.Facing != original.Facing {
			return protocol.CommandResponse{}, modePreflight(ErrIndoorNotReady)
		}
		again, e := h.indoorGeneration(a, s, q.ExpectedRevision)
		if e == nil && again == gen {
			break
		}
		s.mu.Lock()
		desired := s.desired
		s.mu.Unlock()
		if desired != protocol.DirectionStop {
			return protocol.CommandResponse{}, modePreflight(ErrIndoorNotReady)
		}
		select {
		case <-wait.Done():
			return protocol.CommandResponse{}, modePreflight(ErrIndoorNotReady)
		case <-ticker.C:
		}
	}
	raw, e := h.indoorPost(ctx, a, protocol.RouteFarmCommands, protocol.IndoorGenerationHeader, gen, q, http.StatusOK)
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

// Replay uses the ordinary receipt path WITHOUT a generation header. The
// server may return an exact committed owner receipt before mode admission;
// a fresh furniture command cannot be admitted without the current header.
// No automatic retries, re-arm, refresh, or optimistic changes.
func (h *HTTP) ReplayIndoorFurniture(ctx context.Context, a Auth, i IndoorFurnitureIntent) (protocol.CommandResponse, error) {
	if !i.valid(a) {
		return protocol.CommandResponse{}, modePreflight(ErrIdentity)
	}
	if e := h.verifyCurrentMode(ctx, a, nil); e != nil {
		return protocol.CommandResponse{}, e
	}
	return h.Command(ctx, a.AccessToken, i.Request())
}

type IndoorCommandAPI interface {
	API
	IndoorTransport
}

// Exact receipt/GET lifecycle shared with bound plain mode. An uncertain
// intent can only query its original receipt after auth or socket handoff.
func ExecuteIndoorFurniture(ctx context.Context, api IndoorCommandAPI, a Auth, i IndoorFurnitureIntent, socket *IndoorSocket, replay bool) CommandOutcome {
	if !i.valid(a) {
		return CommandOutcome{CommandErr: ErrIdentity, RetrySame: replay}
	}
	if !replay {
		var b commandBinding
		if socket != nil {
			if l, ok := socket.Lease(); ok {
				b = commandBinding{l.Connection, l.Generation}
			}
		}
		if !i.binding.live() || b != i.binding {
			return CommandOutcome{Auth: a, CommandErr: modePreflight(ErrIndoorNotReady)}
		}
	}
	return executeCommandOutcome(ctx, api, a, i.Request(), true, replay, func(current Auth, refreshed bool) (protocol.CommandResponse, error) {
		if replay || refreshed {
			return api.ReplayIndoorFurniture(ctx, current, i)
		}
		return api.IndoorFurnitureCommand(ctx, current, socket, i)
	})
}

type IndoorRecoveryMode uint8

const (
	IndoorRecoveryUnknown IndoorRecoveryMode = iota
	IndoorRecoveryRoom
	IndoorRecoveryFarm
)

type IndoorRecovery struct {
	Mode   IndoorRecoveryMode
	Indoor *IndoorSocket
	Farm   *FarmSocket
	Loaded Loaded
}

// RecoverIndoorMode is an explicit mode probe, never an optimistic exit or
// re-entry. A known 403 FORBIDDEN from indoor alone permits trying farm; the
// exact authorized farm socket must then open. Other failures remain unknown.
// The caller retains/owns old sockets and validates loaded domain projection
// before presenting it; this transport does not mutate local gameplay/save.
func (h *HTTP) RecoverIndoorMode(ctx context.Context, a Auth) (IndoorRecovery, error) {
	return h.recoverIndoorMode(ctx, a, false)
}

func (h *HTTP) RecoverIndoorModeWithFarmPrediction(ctx context.Context, a Auth) (IndoorRecovery, error) {
	return h.recoverIndoorMode(ctx, a, true)
}

func (h *HTTP) recoverIndoorMode(ctx context.Context, a Auth, offerPrediction bool) (IndoorRecovery, error) {
	me, e := h.verifyIndoorIdentity(ctx, a)
	if e != nil {
		return IndoorRecovery{}, e
	}
	room, e := h.openIndoorSocketVerified(ctx, a)
	if e == nil {
		loaded, e := h.recoverIndoorSnapshot(ctx, a, me, func() (int64, bool) { p, ok := room.LatestPose(); return p.Revision, ok })
		if e != nil {
			room.Close()
			return IndoorRecovery{}, e
		}
		return IndoorRecovery{Mode: IndoorRecoveryRoom, Indoor: room, Loaded: loaded}, nil
	}
	var he *Error
	if !errors.As(e, &he) || he.Status != http.StatusForbidden || he.Code != string(protocol.CodeForbidden) {
		return IndoorRecovery{}, e
	}
	farm, e := h.openFarmSocket(ctx, a, offerPrediction)
	if e != nil {
		return IndoorRecovery{}, e
	}
	loaded, e := h.recoverIndoorSnapshot(ctx, a, me, func() (int64, bool) { p, ok := farm.LatestPose(); return p.Revision, ok })
	if e != nil {
		farm.Close()
		return IndoorRecovery{}, e
	}
	return IndoorRecovery{Mode: IndoorRecoveryFarm, Farm: farm, Loaded: loaded}, nil
}
func (h *HTTP) recoverIndoorSnapshot(ctx context.Context, a Auth, me Profile, observe func() (int64, bool)) (Loaded, error) {
	// GET may advance realtime revision. Require the actual socket to confirm
	// the same committed revision before exposing a Loaded candidate. If a
	// checkpoint races ahead, repeat bounded reads, never a transition POST.
	for attempt := 0; attempt < 3; attempt++ {
		before, ok := observe()
		if !ok {
			return Loaded{}, ErrTransport
		}
		f, e := h.Farm(ctx, a.AccessToken)
		if e != nil {
			return Loaded{}, e
		}
		if f.FarmID != a.FarmID {
			return Loaded{}, ErrIdentity
		}
		if f.Revision < before {
			return Loaded{}, ErrResponse
		}
		deadline := time.NewTimer(2 * time.Second)
		ticker := time.NewTicker(15 * time.Millisecond)
		for {
			after, ok := observe()
			if !ok {
				deadline.Stop()
				ticker.Stop()
				return Loaded{}, ErrTransport
			}
			if after == f.Revision {
				deadline.Stop()
				ticker.Stop()
				return Loaded{Profile: me, Farm: f}, nil
			}
			if after > f.Revision {
				break
			}
			select {
			case <-ctx.Done():
				deadline.Stop()
				ticker.Stop()
				return Loaded{}, ErrTransport
			case <-deadline.C:
				ticker.Stop()
				return Loaded{}, ErrTransport
			case <-ticker.C:
			}
		}
		deadline.Stop()
		ticker.Stop()
	}
	return Loaded{}, ErrResponse
}
