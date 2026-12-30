package client

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
)

type FarmPose struct {
	Type       string             `json:"type" required:"true"`
	Generation uint64             `json:"generation" required:"true"`
	AckSeq     uint64             `json:"ack_seq" required:"true"`
	Revision   int64              `json:"revision" required:"true"`
	ServerTick uint64             `json:"server_tick" required:"true"`
	X          float64            `json:"x" required:"true"`
	Y          float64            `json:"y" required:"true"`
	Facing     protocol.Direction `json:"facing" required:"true"`
	Moving     bool               `json:"moving" required:"true"`
}

func farmDirection(d protocol.Direction, allowStop bool) bool {
	switch d {
	case protocol.DirectionUp, protocol.DirectionDown, protocol.DirectionLeft, protocol.DirectionRight:
		return true
	case protocol.DirectionStop:
		return allowStop
	}
	return false
}
func validFarmPose(p FarmPose) bool {
	return p.Type == "farm_pose" && p.Generation != 0 && p.AckSeq <= math.MaxInt64 && p.Revision >= 0 &&
		!math.IsNaN(p.X) && !math.IsNaN(p.Y) && !math.IsInf(p.X, 0) && !math.IsInf(p.Y, 0) &&
		p.X >= 0 && p.X < float64(r.Cols*r.Tile) && p.Y >= 0 && p.Y < float64(r.Rows*r.Tile) && farmDirection(p.Facing, false)
}
func decodeFarmPose(raw []byte) (FarmPose, error) {
	var p FarmPose
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), 1024, &p) != nil || !validFarmPose(p) {
		return FarmPose{}, ErrResponse
	}
	return p, nil
}

type farmPredictionWire struct {
	Type string                `json:"type" required:"true"`
	Pose FarmPose              `json:"pose" required:"true"`
	Self protocol.MovementSelf `json:"self" required:"true"`
}

func decodeFarmMovementFrame(raw []byte, predict bool) (FarmPose, protocol.MovementSelf, error) {
	if !predict {
		p, e := decodeFarmPose(raw)
		return p, protocol.MovementSelf{}, e
	}
	var v farmPredictionWire
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), 1024, &v) != nil ||
		v.Type != protocol.FarmPredictionMessageType || !validFarmPose(v.Pose) ||
		v.Self.Generation != v.Pose.Generation || v.Self.AcceptedSeq != v.Pose.AckSeq || v.Self.ProcessedSeq != v.Pose.AckSeq ||
		!v.Self.Valid(v.Pose.ServerTick, v.Pose.Moving) ||
		(v.Self.ActorStep > 0 && v.Self.ProcessedTick != v.Pose.ServerTick) {
		return FarmPose{}, protocol.MovementSelf{}, ErrResponse
	}
	return v.Pose, v.Self, nil
}

// The observation carries only immutable transport state and a bounded
// history of confirmed writes; no mutation or command goes through it.
type FarmPredictionObservation struct {
	Pose        FarmPose
	Self        protocol.MovementSelf
	Lease       CadenceLease
	Received    time.Time
	SentThrough uint64 // exact written/reserved ceiling used when this pose was validated
	Inputs      MovementInputHistory
}

type FarmMovementAPI interface {
	OpenFarmSocket(context.Context, Auth) (*FarmSocket, error)
}

// FarmPredictionAPI is an explicit, optional rollout adapter. The ordinary
// farm opener deliberately retains the pre-MOVE wire (no subprotocol offer).
type FarmPredictionAPI interface {
	OpenFarmPredictionSocket(context.Context, Auth) (*FarmSocket, error)
}

var _ FarmPredictionAPI = (*HTTP)(nil)

var farmConnectionEpoch atomic.Uint64

const farmPoseFreshness = 1500 * time.Millisecond
const farmInputInterval = 50 * time.Millisecond
const farmInputKeepalive = 500 * time.Millisecond

// A single physical tap may wait for the current 20Hz budget, never for a
// subsequent budget or a new lease/revision. No unbounded input replay.
const farmTapLifetime = 100 * time.Millisecond

type farmTap struct {
	direction              protocol.Direction
	bindingEpoch, intentID uint64
	scopeEpoch             uint64 // local physical scope, including unbound neutral
	revision               int64
	baseSeq                uint64
	expires                time.Time
}

func nextFarmConnection() (uint64, bool) {
	for {
		old := farmConnectionEpoch.Load()
		if old == math.MaxUint64 {
			return 0, false
		}
		if farmConnectionEpoch.CompareAndSwap(old, old+1) {
			return old + 1, true
		}
	}
}

// FarmSocket sends only cardinal input and keeps a latest verified pose,
// not an unbounded queue. It does not update the durable snapshot or own
// simulation. The connection is explicitly closed on mode/session change.
type FarmSocket struct {
	conn                                 *websocket.Conn
	origin                               *HTTP
	accessDigest                         [32]byte
	ctx                                  context.Context
	cancel                               context.CancelFunc
	done                                 chan struct{}
	wake                                 chan struct{}
	tap                                  farmTap
	workers                              sync.WaitGroup
	closeOnce                            sync.Once
	mu                                   sync.Mutex
	pose                                 FarmPose
	prediction                           bool
	self                                 protocol.MovementSelf
	inputHistory                         MovementInputRing
	predictionHistoryFault               bool
	predictionSentThrough                uint64
	desiredBindingEpoch, desiredIntentID uint64
	lastReceived                         time.Time // monotonic last accepted authoritative frame
	desired                              protocol.Direction
	sentDirection                        protocol.Direction // last successfully written direction
	sent                                 uint64             // last successfully written seq, never a speculative ACK
	sendingDirection                     protocol.Direction // exact direction of reserved write
	stopAckFloor                         uint64             // first Stop after a non-Stop write; repeated Stop may be pending
	sending                              uint64             // reserved seq while Write is in flight (0 means idle)
	lease                                CadenceLease
	err                                  error
	v3                                   *farmV3Client
}

func (h *HTTP) OpenFarmSocket(ctx context.Context, a Auth) (*FarmSocket, error) {
	return h.openFarmSocket(ctx, a, false)
}

// OpenFarmPredictionSocket offers V2 on this connection only. An old server
// may select no subprotocol and send the legacy envelope; a malformed V2
// stream never causes a retry or downgrade.
func (h *HTTP) OpenFarmPredictionSocket(ctx context.Context, a Auth) (*FarmSocket, error) {
	return h.openFarmSocket(ctx, a, true)
}

func (h *HTTP) openFarmSocket(ctx context.Context, a Auth, offerPrediction bool) (*FarmSocket, error) {
	if !validAuth(a) {
		return nil, ErrResponse
	}
	digest, e := auth.DigestToken(a.AccessToken)
	if e != nil {
		return nil, ErrResponse
	}
	u := *h.base
	u.Path = protocol.RouteFarmWS
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	head := http.Header{}
	head.Set("Authorization", "Bearer "+a.AccessToken)
	dial, stop := context.WithTimeout(ctx, requestTimeout)
	defer stop()
	opts := &websocket.DialOptions{HTTPClient: h.http, HTTPHeader: head, CompressionMode: websocket.CompressionDisabled}
	if offerPrediction {
		opts.Subprotocols = []string{protocol.MovementPredictionSubprotocol}
		if h.cadenceV3 {
			opts.Subprotocols = append([]string{protocol.FarmCadenceV3Subprotocol}, opts.Subprotocols...)
			if h.cadenceV31 {
				opts.Subprotocols = append([]string{protocol.FarmCadenceV31Subprotocol}, opts.Subprotocols...)
			}
		}
	}
	conn, res, err := websocket.Dial(dial, u.String(), opts)
	if err != nil {
		if res != nil && res.Body != nil {
			res.Body.Close()
		}
		if res != nil {
			return nil, &Error{Status: res.StatusCode, Code: "HTTP_ERROR"}
		}
		return nil, ErrTransport
	}
	if conn.Subprotocol() == protocol.FarmCadenceV3Subprotocol || conn.Subprotocol() == protocol.FarmCadenceV31Subprotocol {
		conn.SetReadLimit(protocol.MaxFarmV3EventBytes)
	} else {
		conn.SetReadLimit(1024)
	}
	first, stopFirst := context.WithTimeout(dial, farmPoseFreshness)
	kind, raw, err := conn.Read(first)
	received := time.Now()
	stopFirst()
	if err != nil {
		conn.CloseNow()
		return nil, ErrTransport
	}
	sub := conn.Subprotocol()
	v31 := sub == protocol.FarmCadenceV31Subprotocol
	v3 := sub == protocol.FarmCadenceV3Subprotocol || v31
	predict := sub == protocol.MovementPredictionSubprotocol || v3
	p, self, err := decodeFarmMovementFrame(raw, predict)
	if (sub != "" && (!offerPrediction || !predict || v3 && !h.cadenceV3 || v31 && !h.cadenceV31)) || kind != websocket.MessageText || err != nil || p.AckSeq != 0 || p.Moving || (predict && self.ActorStep != 0) {
		conn.CloseNow()
		return nil, ErrResponse
	}
	epoch, ok := nextFarmConnection()
	if !ok {
		_ = conn.CloseNow()
		return nil, ErrTransport
	}
	life, cancel := context.WithCancel(context.Background())
	s := &FarmSocket{conn: conn, origin: h, accessDigest: digest, ctx: life, cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}, 1), pose: p, prediction: predict, self: self, lastReceived: received, desired: protocol.DirectionStop, sentDirection: protocol.DirectionStop,
		lease: CadenceLease{AccountID: a.Account.ID, FarmID: a.FarmID, Connection: epoch, Generation: p.Generation}}
	if v3 {
		s.v3 = newFarmV3Client()
		s.v3.delta = v31
	}
	s.workers.Add(2)
	go func() { defer s.workers.Done(); s.readLoop() }()
	go func() { defer s.workers.Done(); s.writeLoop() }()
	go func() { s.workers.Wait(); close(s.done) }()
	return s, nil
}
func (s *FarmSocket) close(err error) {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.err = err
		s.desired = protocol.DirectionStop
		s.tap = farmTap{}
		s.desiredBindingEpoch, s.desiredIntentID = 0, 0
		s.cancel()
		s.mu.Unlock()
		_ = s.conn.CloseNow()
	})
}
func (s *FarmSocket) Close()                { s.close(nil) }
func (s *FarmSocket) Done() <-chan struct{} { return s.done }
func (s *FarmSocket) Err() error            { s.mu.Lock(); defer s.mu.Unlock(); return s.err }

// Only a new fully validated frame renews freshness; successful outgoing
// keepalives or duplicate server ticks never extend the client authority.
func (s *FarmSocket) freshLocked(now time.Time) bool {
	age := now.Sub(s.lastReceived)
	return s.ctx.Err() == nil && !s.lastReceived.IsZero() && age >= 0 && age < farmPoseFreshness
}
func (s *FarmSocket) LatestPose() (FarmPose, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.freshLocked(time.Now()) {
		return FarmPose{}, false
	}
	return s.pose, true
}

// LatestFarmPrediction gives an atomic, immutable snapshot of the verified
// private metadata and local writer history. An old server never enables
// prediction. The legacy StoppedWitness remains the only action admission.
func (s *FarmSocket) LatestFarmPrediction() (FarmPredictionObservation, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.prediction || s.predictionHistoryFault || !s.freshLocked(time.Now()) {
		return FarmPredictionObservation{}, false
	}
	out := FarmPredictionObservation{Pose: s.pose, Self: s.self, Lease: s.lease, Received: s.lastReceived, SentThrough: s.predictionSentThrough, Inputs: s.inputHistory.Snapshot()}
	return out, true
}
func (s *FarmSocket) CadenceLease() (CadenceLease, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.freshLocked(time.Now()) {
		return CadenceLease{}, false
	}
	return s.lease, true
}

// StoppedWitness atomically captures a current authoritative stopped pose
// and its exact local+server lease. A locally requested Stop is not enough:
// all prior successfully written input must be acknowledged by the server,
// the last successful direction must be Stop, and no write may be in flight.
// Callers still compare account/farm and loaded revision/floor and suppress
// new physical input while starting a mode transition or command.
func (s *FarmSocket) StoppedWitness() (FarmPose, CadenceLease, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.freshLocked(time.Now()) || s.pose.Moving || s.desired != protocol.DirectionStop || !s.tap.expires.IsZero() ||
		s.sentDirection != protocol.DirectionStop || s.sending != 0 || s.pose.AckSeq != s.sent ||
		s.pose.Generation == 0 || s.pose.Generation != s.lease.Generation || s.lease.Connection == 0 {
		return FarmPose{}, CadenceLease{}, false
	}
	return s.pose, s.lease, true
}

// IdleReadScheduleWitness is advisory, for retaining an idle READ timer
// during a repeated Stop keepalive only. It is NOT a stopped witness and must
// never be used to authorize a request, apply a response, or admit a command.
// The initial Stop after movement must already have been ACKed. A pending
// non-Stop write, desired movement, stale pose, or changed lease fails closed.
func (s *FarmSocket) IdleReadScheduleWitness() (FarmPose, CadenceLease, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.freshLocked(time.Now()) || s.pose.Moving || s.desired != protocol.DirectionStop || !s.tap.expires.IsZero() ||
		s.sentDirection != protocol.DirectionStop || s.sending != 0 && s.sendingDirection != protocol.DirectionStop ||
		s.pose.AckSeq < s.stopAckFloor ||
		s.pose.Generation == 0 || s.pose.Generation != s.lease.Generation || s.lease.Connection == 0 {
		return FarmPose{}, CadenceLease{}, false
	}
	return s.pose, s.lease, true
}

func (s *FarmSocket) SetDirection(d protocol.Direction) bool {
	return s.SetDirectionWithIntent(d, 0, 0)
}

// SetDirectionWithIntent is the existing direction admission plus optional
// local-only correlation. The caller MUST supply the original gate-approved
// direction, never a predictor's returned direction. BindingEpoch must change
// across every predictor scope reset; zero IDs are deliberately unbound.
func (s *FarmSocket) SetDirectionWithIntent(d protocol.Direction, bindingEpoch, intentID uint64) bool {
	return s.setDirection(d, bindingEpoch, intentID, false)
}

// SetPhysicalDirectionWithIntent is reserved for explicitly gate-approved
// physical input, including a genuine physical neutral. Pass the current
// bindingEpoch also on neutral (intentID 0) to retire a tap from an old scope.
// All synthetic Stop
// callers retain SetDirection/SetDirectionWithIntent and cancel a pending tap.
func (s *FarmSocket) SetPhysicalDirectionWithIntent(d protocol.Direction, bindingEpoch, intentID uint64) bool {
	return s.setDirection(d, bindingEpoch, intentID, true)
}

func (s *FarmSocket) wakeWriter() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *FarmSocket) setDirection(d protocol.Direction, bindingEpoch, intentID uint64, physical bool) bool {
	if !farmDirection(d, true) {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if !s.freshLocked(now) {
		return false
	}
	scopeEpoch := bindingEpoch
	if !s.prediction {
		scopeEpoch = 0
	}
	if !s.prediction || bindingEpoch == 0 || intentID == 0 {
		bindingEpoch, intentID = 0, 0
	}
	changed := d != s.desired
	oldTap := s.tap
	if !physical {
		// Modal, focus, scope and other synthetic stops win over every
		// not-yet-written input, even a repeated Stop.
		s.tap = farmTap{}
	} else if !s.tap.expires.IsZero() && s.tap.scopeEpoch != scopeEpoch {
		// The scope may reset without changing a wire revision (e.g. a
		// local session/geometry barrier). Never replay the old tap.
		s.tap = farmTap{}
	}
	if physical && changed && d != protocol.DirectionStop {
		s.tap = farmTap{}
		// Queue only a new press after the writer has sent Stop.
		// Its ACK can still be pending: ordered WS preserves that Stop.
		// Once a non-Stop is reserved/written, release sends Stop next.
		if s.desired == protocol.DirectionStop && s.sentDirection == protocol.DirectionStop &&
			s.sending == 0 &&
			(!s.prediction || s.self.Gate == protocol.MovementReady) {
			s.tap = farmTap{direction: d, bindingEpoch: bindingEpoch, intentID: intentID, scopeEpoch: scopeEpoch,
				revision: s.pose.Revision, baseSeq: s.sent, expires: now.Add(farmTapLifetime)}
		}
	}
	s.desired = d
	s.desiredBindingEpoch, s.desiredIntentID = bindingEpoch, intentID
	if changed || oldTap != s.tap {
		s.wakeWriter()
	}
	return true
}

// The caller holds mu. A queued tap is never replayed after the authority
// boundary changes. A held direction continues through the old admission
// path: the buffer only affects a press already physically released.
func (s *FarmSocket) pruneTapLocked(now time.Time) {
	if !s.tap.expires.IsZero() && (!now.Before(s.tap.expires) ||
		s.tap.revision != s.pose.Revision || s.tap.baseSeq != s.sent ||
		s.prediction && s.self.Gate != protocol.MovementReady) {
		s.tap = farmTap{}
	}
}

func (s *FarmSocket) readLoop() {
	for {
		s.mu.Lock()
		deadline := s.lastReceived.Add(farmPoseFreshness)
		s.mu.Unlock()
		read, stop := context.WithDeadline(s.ctx, deadline)
		kind, raw, e := s.conn.Read(read)
		received := time.Now()
		stop()
		if e != nil {
			s.close(ErrTransport)
			return
		}
		if kind != websocket.MessageText {
			s.close(ErrResponse)
			return
		}
		if s.v3 != nil {
			var typ struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(raw, &typ) != nil {
				s.close(ErrResponse)
				return
			}
			if typ.Type != protocol.FarmPredictionMessageType {
				if !s.handleFarmV3Event(raw) {
					s.close(ErrResponse)
					return
				}
				continue
			}
		}
		p, self, e := decodeFarmMovementFrame(raw, s.prediction)
		if e != nil {
			s.close(e)
			return
		}
		s.mu.Lock()
		prev := s.pose
		fresh := s.freshLocked(received)
		// A real server ACK can arrive before the WebSocket Write call returns.
		// It is safe to parse the pose, but StoppedWitness stays false until the
		// writer actually completes successfully. A failed write closes the lease.
		limit := max(s.sent, s.sending)
		valid := fresh && p.Generation == s.lease.Generation && p.AckSeq >= prev.AckSeq && p.AckSeq <= limit &&
			p.ServerTick > prev.ServerTick && p.Revision >= prev.Revision
		if valid && s.prediction {
			valid = self.Follows(s.self) && self.ActorStep > s.self.ActorStep && self.ActorStep-s.self.ActorStep <= p.ServerTick-prev.ServerTick
		}
		if valid {
			s.pose = p
			s.self = self
			s.predictionSentThrough = limit
			s.lastReceived = received
			s.pruneTapLocked(received)
			// Older V2 servers label even explicit idle Stop as timeout.
			// Recover with a real Stop rather than treating that gate as Ready.
			if s.prediction && self.Gate == protocol.MovementTimeout && s.desired == protocol.DirectionStop {
				s.wakeWriter()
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

// Wake immediately on physical edges, rate-limit actual writes independently
// of the wakeup schedule, and leave idle ACKed Stop silent. Read deadlines
// still enforce freshness; no outgoing packet renews authority.
func (s *FarmSocket) writeLoop() {
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	var lastAt time.Time // previous movement write completion; never catch up in bursts
	var actions <-chan []byte
	if s.v3 != nil {
		actions = s.v3.out
	}
	for {
		s.mu.Lock()
		now := time.Now()
		if !s.freshLocked(now) {
			s.mu.Unlock()
			s.close(ErrTransport)
			return
		}
		s.pruneTapLocked(now)
		direction := s.desired
		bindingEpoch, intentID := s.desiredBindingEpoch, s.desiredIntentID
		if direction == protocol.DirectionStop && !s.tap.expires.IsZero() {
			direction = s.tap.direction
			bindingEpoch, intentID = s.tap.bindingEpoch, s.tap.intentID
		}
		deadline := s.lastReceived.Add(farmPoseFreshness)
		// A valid ACKed Stop does not need an input heartbeat. Continue
		// actual moving keepalives and retry only an unconfirmed Stop;
		// old V2 timeout gates get a real recovery Stop, not a fake ACK.
		confirmedIdle := direction == protocol.DirectionStop && s.sentDirection == protocol.DirectionStop &&
			!s.pose.Moving && s.pose.AckSeq == s.sent &&
			(!s.prediction || s.self.Gate != protocol.MovementTimeout)
		due := lastAt.Add(farmInputInterval)
		if direction == s.sentDirection && !confirmedIdle &&
			!(s.prediction && s.self.Gate == protocol.MovementTimeout && direction == protocol.DirectionStop && s.pose.AckSeq == s.sent) {
			due = lastAt.Add(farmInputKeepalive)
		}
		if confirmedIdle || now.Before(due) {
			waitUntil := deadline
			if !confirmedIdle && due.Before(waitUntil) {
				waitUntil = due
			}
			s.mu.Unlock()
			timer.Reset(time.Until(waitUntil))
			select {
			case <-s.ctx.Done():
				return
			case <-s.wake:
			case raw := <-actions:
				// The existing single writer also sends reliable tool edges.
				// Do not change movement seq, lastAt, tap state or timer budget.
				timer.Stop()
				s.mu.Lock()
				fresh := s.freshLocked(time.Now())
				actionDeadline := s.lastReceived.Add(farmPoseFreshness)
				s.mu.Unlock()
				if !fresh {
					s.close(ErrTransport)
					return
				}
				write, stop := context.WithDeadline(s.ctx, actionDeadline)
				err := s.conn.Write(write, websocket.MessageText, raw)
				stop()
				if err != nil {
					s.close(ErrTransport)
					return
				}
			case <-timer.C:
			}
			timer.Stop()
			continue
		}
		if s.sent >= math.MaxInt64 {
			s.mu.Unlock()
			s.close(ErrResponse)
			return
		}
		seq := s.sent + 1
		s.sending = seq
		s.sendingDirection = direction
		s.tap = farmTap{} // reserved in this one serialized write; never replay
		if s.prediction {
			s.inputHistory.BeginBound(seq, direction, now, bindingEpoch, intentID)
		}
		s.mu.Unlock()
		raw, e := json.Marshal(protocol.MoveRequest{Type: protocol.MoveMessageType, Seq: seq, Direction: direction})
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
		lastAt = time.Now()
		s.mu.Lock()
		s.sent = seq
		if s.prediction {
			if !s.inputHistory.Confirm(seq, lastAt) {
				s.inputHistory = MovementInputRing{}
				s.predictionHistoryFault = true
			}
		}
		if direction == protocol.DirectionStop && s.sentDirection != protocol.DirectionStop {
			s.stopAckFloor = seq
		}
		s.sentDirection = direction
		s.sending = 0
		s.sendingDirection = protocol.DirectionStop
		s.mu.Unlock()
	}
}
