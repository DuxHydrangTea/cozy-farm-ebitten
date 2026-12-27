package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	if protocol.DecodeResponseJSON(bytes.NewReader(raw), 1024, &p) != nil || p.Type != "farm_pose" || p.Generation == 0 || p.Revision < 0 ||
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

// FarmSocket sends only cardinal input and keeps a latest verified pose,
// not an unbounded queue. It does not update the durable snapshot or own
// simulation. The connection is explicitly closed on mode/session change.
type FarmSocket struct {
	conn         *websocket.Conn
	origin       *HTTP
	accessDigest [32]byte
	ctx          context.Context
	cancel       context.CancelFunc
	done         chan struct{}
	changed      chan struct{}
	closeOnce    sync.Once
	mu           sync.Mutex
	pose         FarmPose
	desired      protocol.Direction
	sent         uint64
	lease        CadenceLease
	err          error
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
	kind, raw, err := conn.Read(dial)
	if err != nil || kind != websocket.MessageText {
		conn.CloseNow()
		return nil, ErrTransport
	}
	p, err := decodeFarmPose(raw)
	if err != nil || p.AckSeq != 0 {
		conn.CloseNow()
		return nil, ErrResponse
	}
	life, cancel := context.WithCancel(context.Background())
	s := &FarmSocket{conn: conn, origin: h, accessDigest: digest, ctx: life, cancel: cancel, done: make(chan struct{}), changed: make(chan struct{}, 1), pose: p, desired: protocol.DirectionStop,
		lease: CadenceLease{AccountID: a.Account.ID, FarmID: a.FarmID, Connection: farmConnectionEpoch.Add(1), Generation: p.Generation}}
	go s.readLoop()
	go s.writeLoop()
	return s, nil
}
func (s *FarmSocket) close(err error) {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.err = err
		s.mu.Unlock()
		s.cancel()
		_ = s.conn.CloseNow()
		close(s.done)
	})
}
func (s *FarmSocket) Close()                { s.close(nil) }
func (s *FarmSocket) Done() <-chan struct{} { return s.done }
func (s *FarmSocket) Err() error            { s.mu.Lock(); defer s.mu.Unlock(); return s.err }
func (s *FarmSocket) LatestPose() (FarmPose, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return FarmPose{}, false
	}
	return s.pose, true
}
func (s *FarmSocket) CadenceLease() (CadenceLease, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lease, s.ctx.Err() == nil
}
func (s *FarmSocket) SetDirection(d protocol.Direction) bool {
	if !farmDirection(d, true) || s.ctx.Err() != nil {
		return false
	}
	s.mu.Lock()
	changed := s.desired != d
	s.desired = d
	s.mu.Unlock()
	if changed {
		select {
		case s.changed <- struct{}{}:
		default:
		}
	}
	return true
}
func (s *FarmSocket) readLoop() {
	for {
		kind, raw, e := s.conn.Read(s.ctx)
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
		valid := p.Generation == s.lease.Generation && p.AckSeq >= prev.AckSeq && p.AckSeq <= s.sent && p.ServerTick >= prev.ServerTick && p.Revision >= prev.Revision
		if valid {
			s.pose = p
		}
		s.mu.Unlock()
		if !valid {
			s.close(ErrResponse)
			return
		}
	}
}
func (s *FarmSocket) writeLoop() {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	send := func() error {
		s.mu.Lock()
		if s.sent == math.MaxUint64 {
			s.mu.Unlock()
			return ErrResponse
		}
		s.sent++
		q := protocol.MoveRequest{Type: protocol.MoveMessageType, Seq: s.sent, Direction: s.desired}
		s.mu.Unlock()
		b, err := json.Marshal(q)
		if err != nil {
			return ErrResponse
		}
		ctx, stop := context.WithTimeout(s.ctx, 2*time.Second)
		defer stop()
		if s.conn.Write(ctx, websocket.MessageText, b) != nil {
			return ErrTransport
		}
		return nil
	}
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.changed:
		case <-ticker.C:
		}
		if err := send(); err != nil {
			if !errors.Is(s.ctx.Err(), context.Canceled) {
				s.close(err)
			}
			return
		}
	}
}
