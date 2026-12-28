//go:build !js

package client

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"github.com/coder/websocket"
)

const farmStoppedQAGeneration uint64 = math.MaxUint64 - 42

func farmStoppedQAFrame() FarmPose {
	return FarmPose{Type: "farm_pose", Generation: farmStoppedQAGeneration, Revision: 7, ServerTick: 1, X: 100, Y: 100, Facing: protocol.DirectionDown}
}
func farmStoppedQAWrite(c *websocket.Conn, ctx context.Context, p FarmPose) bool {
	raw, e := json.Marshal(p)
	return e == nil && c.Write(ctx, websocket.MessageText, raw) == nil
}
func farmStoppedQAClose(t *testing.T, s *FarmSocket) {
	t.Helper()
	s.Close()
	select {
	case <-s.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("farm workers did not terminate")
	}
}
func farmWaitStoppedState(t *testing.T, s *FarmSocket, check func(FarmPose) bool) FarmPose {
	t.Helper()
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(3 * time.Millisecond)
	defer ticker.Stop()
	for {
		p, ok := s.LatestPose()
		if !ok {
			t.Fatal("farm socket unexpectedly terminal", s.Err())
		}
		if check(p) {
			return p
		}
		select {
		case <-deadline.C:
			t.Fatal("authoritative pose timeout", p)
		case <-ticker.C:
		}
	}
}
func TestFarmStoppedWitnessActualWireRequiresSuccessfulStopAck(t *testing.T) {
	a := fixtureAuth()
	seen := make(chan protocol.MoveRequest, 16)
	frames := make(chan FarmPose, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != protocol.RouteFarmWS || req.URL.RawQuery != "" || req.Header.Get("Authorization") != "Bearer "+a.AccessToken || req.Header.Get("Origin") != "" {
			t.Error("invalid farm socket handshake")
			w.WriteHeader(401)
			return
		}
		c, e := websocket.Accept(w, req, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
		if e != nil {
			return
		}
		defer c.CloseNow()
		c.SetReadLimit(protocol.MaxMoveMessageBytes)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		p := farmStoppedQAFrame()
		if !farmStoppedQAWrite(c, ctx, p) {
			return
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				typ, raw, e := c.Read(ctx)
				if e != nil {
					return
				}
				q, e := protocol.DecodeMove(raw)
				if typ != websocket.MessageText || e != nil {
					t.Error("bad move wire", e)
					return
				}
				select {
				case seen <- q:
				case <-ctx.Done():
					return
				}
			}
		}()
		defer func() { cancel(); _ = c.CloseNow(); <-done }()
		ticker := time.NewTicker(80 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case v := <-frames:
				v.ServerTick = p.ServerTick + 1
				p = v
				if !farmStoppedQAWrite(c, ctx, p) {
					return
				}
			case <-ticker.C:
				// Server can observe a still-idle frame while input is already queued.
				// Never fabricate an ACK for a local Stop request.
				p.ServerTick++
				if !farmStoppedQAWrite(c, ctx, p) {
					return
				}
			}
		}
	}))
	defer srv.Close()
	h, e := New(srv.URL)
	if e != nil {
		t.Fatal(e)
	}
	s, e := h.OpenFarmSocket(context.Background(), a)
	if e != nil {
		t.Fatal(e)
	}
	defer farmStoppedQAClose(t, s)
	p, l, ok := s.StoppedWitness()
	if !ok || p.Generation != farmStoppedQAGeneration || l.Generation != p.Generation || l.AccountID != a.Account.ID || l.FarmID != a.FarmID || p.Revision != 7 || l.Connection == 0 {
		t.Fatal("initial stopped witness", p, l, ok)
	}
	if !s.SetDirection(protocol.DirectionRight) {
		t.Fatal("right")
	}
	if p, l, ok = s.StoppedWitness(); ok || p != (FarmPose{}) || l != (CadenceLease{}) {
		t.Fatal("pending direction accepted as stop")
	}
	var move, stop protocol.MoveRequest
	select {
	case move = <-seen:
	case <-time.After(2 * time.Second):
		t.Fatal("move not written")
	}
	if move.Seq != 1 || move.Direction != protocol.DirectionRight {
		t.Fatal(move)
	}
	if !s.SetDirection(protocol.DirectionStop) {
		t.Fatal("request stop")
	}
	// Even though server's current visible frame still says idle, the real
	// move frame was sent and neither it nor Stop has been acknowledged.
	if _, _, ok = s.StoppedWitness(); ok {
		t.Fatal("synthetic stop accepted before ACK")
	}
	select {
	case stop = <-seen:
	case <-time.After(2 * time.Second):
		t.Fatal("stop not written")
	}
	if stop.Seq != 2 || stop.Direction != protocol.DirectionStop {
		t.Fatal(stop)
	}
	if _, _, ok = s.StoppedWitness(); ok {
		t.Fatal("unacknowledged stop accepted")
	}
	v := farmStoppedQAFrame()
	v.AckSeq = move.Seq
	v.X += 5.25
	v.Facing = protocol.DirectionRight
	v.Moving = true
	frames <- v
	_ = farmWaitStoppedState(t, s, func(p FarmPose) bool { return p.AckSeq == move.Seq && p.Moving })
	if _, _, ok = s.StoppedWitness(); ok {
		t.Fatal("moving ACK accepted as stopped")
	}
	v.AckSeq = stop.Seq
	v.Moving = false
	frames <- v
	_ = farmWaitStoppedState(t, s, func(p FarmPose) bool { return p.AckSeq == stop.Seq && !p.Moving })
	deadline := time.Now().Add(200 * time.Millisecond)
	for {
		p, l, ok = s.StoppedWitness()
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("real confirmed stop rejected")
		}
		time.Sleep(time.Millisecond)
	}
	if p.AckSeq != 2 || p.X != 105.25 || p.Revision != 7 || p.Generation != farmStoppedQAGeneration || l.Generation != farmStoppedQAGeneration {
		t.Fatal("witness invented/rounded pose", p, l)
	}
}

// Branch witness independent of network scheduling: a valid ACK and
// desired Stop still cannot be used while the actual Write call is marked
// in flight. Actual loopback above separately exercises queued/unacked stop.
func TestFarmStoppedWitnessInFlightGuard(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &FarmSocket{ctx: ctx, lastReceived: time.Now(), pose: farmStoppedQAFrame(), lease: CadenceLease{AccountID: "a", FarmID: "f", Connection: 1, Generation: farmStoppedQAGeneration}, sent: 4, sending: 5, desired: protocol.DirectionStop, sentDirection: protocol.DirectionStop}
	s.pose.AckSeq = 4
	if _, _, ok := s.StoppedWitness(); ok {
		t.Fatal("in-flight write accepted")
	}
	s.sending = 0
	if _, _, ok := s.StoppedWitness(); !ok {
		t.Fatal("completed stopped witness rejected")
	}
	s.sentDirection = protocol.DirectionUp
	if _, _, ok := s.StoppedWitness(); ok {
		t.Fatal("old successfully sent non-stop accepted")
	}
}

func TestFarmSocketSilentInitialAndStalledPose(t *testing.T) {
	a := fixtureAuth()
	for _, first := range []bool{false, true} {
		name := "silent-initial"
		if first {
			name = "stalled-after-pose"
		}
		t.Run(name, func(t *testing.T) {
			var frames atomic.Int64
			serverDone := make(chan struct{})
			seen := make(chan protocol.MoveRequest, 8)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				defer close(serverDone)
				c, e := websocket.Accept(w, req, nil)
				if e != nil {
					return
				}
				defer c.CloseNow()
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if first && !farmStoppedQAWrite(c, ctx, farmStoppedQAFrame()) {
					return
				}
				// Real server receives keepalives but intentionally never supplies a
				// new pose. Outgoing data must not renew authoritative freshness.
				for {
					typ, b, e := c.Read(ctx)
					if e != nil {
						return
					}
					q, e := protocol.DecodeMove(b)
					if typ != websocket.MessageText || e != nil {
						t.Error("bad movement frame")
						return
					}
					frames.Add(1)
					select {
					case seen <- q:
					default:
					}
				}
			}))
			defer srv.Close()
			h, e := New(srv.URL)
			if e != nil {
				t.Fatal(e)
			}
			started := time.Now()
			s, e := h.OpenFarmSocket(context.Background(), a)
			if !first {
				if s != nil || !errors.Is(e, ErrTransport) || time.Since(started) > 3*time.Second {
					t.Fatal("silent initial not bounded", e)
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			defer farmStoppedQAClose(t, s)
			if _, _, ok := s.StoppedWitness(); !ok {
				t.Fatal("initial pose not fresh")
			}
			if !s.SetDirection(protocol.DirectionUp) {
				t.Fatal("fresh input")
			}
			select {
			case q := <-seen:
				if q.Direction != protocol.DirectionUp {
					t.Fatal(q)
				}
			case <-time.After(time.Second):
				t.Fatal("not written")
			}
			select {
			case <-s.Done():
			case <-time.After(3 * time.Second):
				t.Fatal("stalled socket never stopped")
			}
			if time.Since(started) > 3*time.Second || !errors.Is(s.Err(), ErrTransport) {
				t.Fatal("silent read did not close", s.Err())
			}
			if _, ok := s.LatestPose(); ok {
				t.Fatal("stale pose visible")
			}
			if _, ok := s.CadenceLease(); ok {
				t.Fatal("stale lease visible")
			}
			if _, _, ok := s.StoppedWitness(); ok || s.SetDirection(protocol.DirectionDown) {
				t.Fatal("stale socket admitted input")
			}
			select {
			case <-serverDone:
			case <-time.After(time.Second):
				t.Fatal("server still receiving keepalive")
			}
			count := frames.Load()
			time.Sleep(2 * farmInputInterval)
			if frames.Load() != count || count > 4 {
				t.Fatal("stale heartbeat continued", count, frames.Load())
			}
		})
	}
}

func TestFarmSocketDuplicateTickDoesNotRenewFreshness(t *testing.T) {
	a := fixtureAuth()
	inject := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		c, e := websocket.Accept(w, req, nil)
		if e != nil {
			return
		}
		defer c.CloseNow()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		p := farmStoppedQAFrame()
		if !farmStoppedQAWrite(c, ctx, p) {
			return
		}
		select {
		case <-inject:
		case <-ctx.Done():
			return
		}
		_ = farmStoppedQAWrite(c, ctx, p)
		_, _, _ = c.Read(ctx)
	}))
	defer srv.Close()
	h, e := New(srv.URL)
	if e != nil {
		t.Fatal(e)
	}
	s, e := h.OpenFarmSocket(context.Background(), a)
	if e != nil {
		t.Fatal(e)
	}
	defer farmStoppedQAClose(t, s)
	close(inject)
	select {
	case <-s.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("duplicate tick refreshed authority")
	}
	if !errors.Is(s.Err(), ErrResponse) {
		t.Fatal("duplicate tick not rejected", s.Err())
	}
}

// Scheduling alone may survive a repeated Stop ACK gap, but only after
// the first Stop of the current run was actually acknowledged.
func TestIdleReadScheduleWitnessNeverAuthorizesStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	newSocket := func() *FarmSocket {
		p := farmStoppedQAFrame()
		p.AckSeq = 4
		return &FarmSocket{ctx: ctx, lastReceived: time.Now(), pose: p, lease: CadenceLease{AccountID: "a", FarmID: "f", Connection: 1, Generation: farmStoppedQAGeneration}, sent: 5, stopAckFloor: 4, desired: protocol.DirectionStop, sentDirection: protocol.DirectionStop, sendingDirection: protocol.DirectionStop}
	}
	for _, tc := range []struct {
		name   string
		change func(*FarmSocket)
		want   bool
	}{
		{"repeated Stop unacked", func(s *FarmSocket) {}, true},
		{"repeated Stop writing", func(s *FarmSocket) { s.sending = 6 }, true},
		{"first Stop unacked", func(s *FarmSocket) { s.stopAckFloor = 5 }, false},
		{"moving desired", func(s *FarmSocket) { s.desired = protocol.DirectionRight }, false},
		{"nonstop write in flight", func(s *FarmSocket) { s.sending = 6; s.sendingDirection = protocol.DirectionRight }, false},
		{"last write moving", func(s *FarmSocket) { s.sentDirection = protocol.DirectionRight }, false},
		{"authoritative moving", func(s *FarmSocket) { s.pose.Moving = true }, false},
		{"stale pose", func(s *FarmSocket) { s.lastReceived = time.Now().Add(-farmPoseFreshness) }, false},
		{"foreign generation", func(s *FarmSocket) { s.pose.Generation-- }, false},
		{"missing connection", func(s *FarmSocket) { s.lease.Connection = 0 }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSocket()
			tc.change(s)
			if _, _, ok := s.IdleReadScheduleWitness(); ok != tc.want {
				t.Fatal("advisory witness", ok, tc.want)
			}
			if _, _, ok := s.StoppedWitness(); ok {
				t.Fatal("strict witness weakened")
			}
		})
	}
	s := newSocket()
	s.pose.AckSeq = s.sent
	if _, _, ok := s.StoppedWitness(); !ok {
		t.Fatal("confirmed Stop blocked")
	}
	cancel()
	if _, _, ok := s.IdleReadScheduleWitness(); ok {
		t.Fatal("disconnected advisory witness")
	}
}
