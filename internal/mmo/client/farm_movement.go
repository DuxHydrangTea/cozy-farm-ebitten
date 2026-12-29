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
func decodeFarmPose(raw []byte) (FarmPose, error) {
	var p FarmPose
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), 1024, &p) != nil || p.Type != "farm_pose" || p.Generation == 0 || p.AckSeq > math.MaxInt64 || p.Revision < 0 ||
		math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) ||
		p.X < 0 || p.X >= float64(r.Cols*r.Tile) || p.Y < 0 || p.Y >= float64(r.Rows*r.Tile) || !farmDirection(p.Facing, false) {
		return FarmPose{}, ErrResponse
	}
	return p, nil
}

type FarmMovementAPI interface {
	OpenFarmSocket(context.Context, Auth) (*FarmSocket, error)
}

var farmConnectionEpoch atomic.Uint64

const farmPoseFreshness = 1500 * time.Millisecond
const farmInputInterval = 50 * time.Millisecond
const farmInputKeepalive = 500 * time.Millisecond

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
	conn             *websocket.Conn
	origin           *HTTP
	accessDigest     [32]byte
	ctx              context.Context
	cancel           context.CancelFunc
	done             chan struct{}
	workers          sync.WaitGroup
	closeOnce        sync.Once
	mu               sync.Mutex
	pose             FarmPose
	lastReceived     time.Time // monotonic last accepted authoritative frame
	desired          protocol.Direction
	sentDirection    protocol.Direction // last successfully written direction
	sent             uint64             // last successfully written seq, never a speculative ACK
	sendingDirection protocol.Direction // exact direction of reserved write
	stopAckFloor     uint64             // first Stop after a non-Stop write; repeated Stop may be pending
	sending          uint64             // reserved seq while Write is in flight (0 means idle)
	lease            CadenceLease
	err              error
}

func (h *HTTP) OpenFarmSocket(ctx context.Context, a Auth) (*FarmSocket, error) {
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
	conn, res, err := websocket.Dial(dial, u.String(), &websocket.DialOptions{HTTPClient: h.http, HTTPHeader: head, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		if res != nil && res.Body != nil {
			res.Body.Close()
		}
		if res != nil {
			return nil, &Error{Status: res.StatusCode, Code: "HTTP_ERROR"}
		}
		return nil, ErrTransport
	}
	conn.SetReadLimit(1024)
	first, stopFirst := context.WithTimeout(dial, farmPoseFreshness)
	kind, raw, err := conn.Read(first)
	received := time.Now()
	stopFirst()
	if err != nil {
		conn.CloseNow()
		return nil, ErrTransport
	}
	p, err := decodeFarmPose(raw)
	if kind != websocket.MessageText || err != nil || p.AckSeq != 0 || p.Moving {
		conn.CloseNow()
		return nil, ErrResponse
	}
	epoch, ok := nextFarmConnection()
	if !ok {
		_ = conn.CloseNow()
		return nil, ErrTransport
	}
	life, cancel := context.WithCancel(context.Background())
	s := &FarmSocket{conn: conn, origin: h, accessDigest: digest, ctx: life, cancel: cancel, done: make(chan struct{}), pose: p, lastReceived: received, desired: protocol.DirectionStop, sentDirection: protocol.DirectionStop,
		lease: CadenceLease{AccountID: a.Account.ID, FarmID: a.FarmID, Connection: epoch, Generation: p.Generation}}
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
	if !s.freshLocked(time.Now()) || s.pose.Moving || s.desired != protocol.DirectionStop ||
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
	if !s.freshLocked(time.Now()) || s.pose.Moving || s.desired != protocol.DirectionStop ||
		s.sentDirection != protocol.DirectionStop || s.sending != 0 && s.sendingDirection != protocol.DirectionStop ||
		s.pose.AckSeq < s.stopAckFloor ||
		s.pose.Generation == 0 || s.pose.Generation != s.lease.Generation || s.lease.Connection == 0 {
		return FarmPose{}, CadenceLease{}, false
	}
	return s.pose, s.lease, true
}

func (s *FarmSocket) SetDirection(d protocol.Direction) bool {
	if !farmDirection(d, true) {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.freshLocked(time.Now()) {
		return false
	}
	s.desired = d
	return true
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
		p, e := decodeFarmPose(raw)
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
		if valid {
			s.pose = p
			s.lastReceived = received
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

// Coalesce physical key changes into one bounded 20Hz writer. Repeat the
// last direction at 500ms only, while authoritative frames remain fresh.
// No stale heartbeat, unbounded queue or speculative movement state.
func (s *FarmSocket) writeLoop() {
	tick := time.NewTicker(farmInputInterval)
	defer tick.Stop()
	lastAt := time.Now()
	for {
		select {
		case <-s.ctx.Done():
			return
		case now := <-tick.C:
			s.mu.Lock()
			if !s.freshLocked(time.Now()) {
				s.mu.Unlock()
				s.close(ErrTransport)
				return
			}
			if s.desired == s.sentDirection && now.Sub(lastAt) < farmInputKeepalive {
				s.mu.Unlock()
				continue
			}
			if s.sent >= math.MaxInt64 {
				s.mu.Unlock()
				s.close(ErrResponse)
				return
			}
			seq := s.sent + 1
			direction := s.desired
			s.sending = seq
			s.sendingDirection = direction
			deadline := s.lastReceived.Add(farmPoseFreshness)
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
			s.mu.Lock()
			s.sent = seq
			if direction == protocol.DirectionStop && s.sentDirection != protocol.DirectionStop {
				s.stopAckFloor = seq
			}
			s.sentDirection = direction
			s.sending = 0
			s.sendingDirection = protocol.DirectionStop
			s.mu.Unlock()
			lastAt = now
		}
	}
}
