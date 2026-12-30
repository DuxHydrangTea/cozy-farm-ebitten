//go:build !js

package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"github.com/coder/websocket"
)

type farmEdgePacket struct {
	protocol.MoveRequest
	at time.Time
}

// A real WebSocket with independently clocked pose production. Delayed ACK
// lets us distinguish a sent Stop from an authoritative StoppedWitness.
func farmEdgeSocket(t *testing.T) (*FarmSocket, <-chan farmEdgePacket) {
	t.Helper()
	seen := make(chan farmEdgePacket, 128)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		c, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		p := farmStoppedQAFrame()
		if !farmStoppedQAWrite(c, ctx, p) {
			return
		}
		var mu sync.Mutex
		var last protocol.MoveRequest
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				kind, raw, e := c.Read(ctx)
				if e != nil {
					return
				}
				q, e := protocol.DecodeMove(raw)
				if e != nil || kind != websocket.MessageText {
					t.Error("bad input", e)
					return
				}
				mu.Lock()
				last = q
				mu.Unlock()
				select {
				case seen <- farmEdgePacket{q, time.Now()}:
				case <-ctx.Done():
					return
				}
			}
		}()
		defer func() { cancel(); _ = c.CloseNow(); <-done }()
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				mu.Lock()
				q := last
				mu.Unlock()
				p.ServerTick++
				if q.Seq != 0 {
					p.AckSeq = q.Seq
					p.Moving = q.Direction != protocol.DirectionStop
					if p.Moving {
						p.Facing = q.Direction
					}
				}
				if !farmStoppedQAWrite(c, ctx, p) {
					return
				}
			}
		}
	}))
	t.Cleanup(server.Close)
	api, e := New(server.URL)
	if e != nil {
		t.Fatal(e)
	}
	socket, e := api.OpenFarmSocket(context.Background(), fixtureAuth())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { farmStoppedQAClose(t, socket) })
	return socket, seen
}

func farmEdgeRead(t *testing.T, seen <-chan farmEdgePacket, want protocol.Direction, seq uint64) farmEdgePacket {
	t.Helper()
	select {
	case q := <-seen:
		if q.Direction != want || q.Seq != seq {
			t.Fatal("unexpected edge", q, want, seq)
		}
		return q
	case <-time.After(time.Second):
		t.Fatal("edge not received", want, seq)
		return farmEdgePacket{}
	}
}

// WS read may win the scheduler race against return from Write; wait for
// the actual writer completion before testing the next budgeted physical edge.
func farmEdgeWaitWrite(t *testing.T, s *FarmSocket, seq uint64) {
	t.Helper()
	deadline := time.Now().Add(100 * time.Millisecond)
	for {
		s.mu.Lock()
		ok := s.sent == seq && s.sending == 0
		s.mu.Unlock()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("write completion missing", seq)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestFarmSocketWakeupAndIdleStoppedWitness(t *testing.T) {
	s, seen := farmEdgeSocket(t)
	edge := time.Now()
	if !s.SetDirection(protocol.DirectionRight) {
		t.Fatal("input rejected")
	}
	q := farmEdgeRead(t, seen, protocol.DirectionRight, 1)
	t.Logf("initial idle edge → actual WS read: %.3f ms", float64(q.at.Sub(edge))/float64(time.Millisecond))
	if q.at.Sub(edge) > 45*time.Millisecond {
		t.Fatal("idle edge waited for a ticker", q.at.Sub(edge))
	}

	if !s.SetDirection(protocol.DirectionStop) {
		t.Fatal("stop rejected")
	}
	stop := farmEdgeRead(t, seen, protocol.DirectionStop, 2)
	farmEdgeWaitWrite(t, s, 2)
	if stop.at.Sub(q.at) < 45*time.Millisecond {
		t.Fatal("budget burst", stop.at.Sub(q.at))
	}
	// Start a 20ms physical tap just after the Stop write, inside the
	// writer's 50ms budget. The real ACK is intentionally not required
	// before accepting physical input, only before authorizing actions.
	if !s.SetPhysicalDirectionWithIntent(protocol.DirectionUp, 0, 0) {
		t.Fatal("tap press")
	}
	time.Sleep(20 * time.Millisecond)
	if !s.SetPhysicalDirectionWithIntent(protocol.DirectionStop, 0, 0) {
		t.Fatal("tap release")
	}
	if _, _, ok := s.StoppedWitness(); ok {
		t.Fatal("queued tap granted stop authority")
	}
	tap := farmEdgeRead(t, seen, protocol.DirectionUp, 3)
	end := farmEdgeRead(t, seen, protocol.DirectionStop, 4)
	if tap.at.Sub(stop.at) < 45*time.Millisecond || end.at.Sub(tap.at) < 45*time.Millisecond {
		t.Fatal("tap exceeded 20Hz budget", tap.at.Sub(stop.at), end.at.Sub(tap.at))
	}
	t.Logf("press/release tap packets delivered; spacings %.3f/%.3f ms", float64(tap.at.Sub(stop.at))/float64(time.Millisecond), float64(end.at.Sub(tap.at))/float64(time.Millisecond))
	_ = farmWaitStoppedState(t, s, func(p FarmPose) bool { _, _, ok := s.StoppedWitness(); return p.AckSeq == 4 && ok })
	deadline := time.Now().Add(3 * time.Second)
	samples := 0
	for time.Now().Before(deadline) {
		if p, _, ok := s.StoppedWitness(); !ok || p.AckSeq != 4 {
			t.Fatal("idle witness flicker", p, ok)
		}
		select {
		case v := <-seen:
			t.Fatal("redundant idle write", v)
		case <-time.After(5 * time.Millisecond):
		}
		samples++
	}
	t.Logf("100%% eligible StoppedWitness over 3s (%d samples), zero repeat Stop", samples)
	edge = time.Now()
	s.SetDirection(protocol.DirectionLeft)
	q = farmEdgeRead(t, seen, protocol.DirectionLeft, 5)
	t.Logf("post-idle edge → actual WS read: %.3f ms", float64(q.at.Sub(edge))/float64(time.Millisecond))
	if q.at.Sub(edge) > 45*time.Millisecond {
		t.Fatal("post-idle wake delayed", q.at.Sub(edge))
	}
}

func TestFarmSocketHardStopFlushesPhysicalTap(t *testing.T) {
	s, seen := farmEdgeSocket(t)
	s.SetDirection(protocol.DirectionRight)
	farmEdgeRead(t, seen, protocol.DirectionRight, 1)
	s.SetDirection(protocol.DirectionStop)
	farmEdgeRead(t, seen, protocol.DirectionStop, 2)
	farmEdgeWaitWrite(t, s, 2)
	s.SetPhysicalDirectionWithIntent(protocol.DirectionUp, 0, 0)
	s.SetPhysicalDirectionWithIntent(protocol.DirectionStop, 0, 0)
	// A second Stop from focus/modal code explicitly cancels the queued tap.
	s.SetDirection(protocol.DirectionStop)
	_ = farmWaitStoppedState(t, s, func(p FarmPose) bool { _, _, ok := s.StoppedWitness(); return p.AckSeq == 2 && ok })
	select {
	case q := <-seen:
		t.Fatal("hard stop replayed old direction", q)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestFarmSocketTapAuthorityBoundaries(t *testing.T) {
	for _, name := range []string{"revision", "expired", "new-write", "busy", "suspended", "timeout", "local-scope"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			p := farmStoppedQAFrame()
			s := &FarmSocket{ctx: ctx, lastReceived: time.Now(), pose: p, lease: CadenceLease{AccountID: "a", FarmID: "f", Connection: 1, Generation: p.Generation}, desired: protocol.DirectionStop, sentDirection: protocol.DirectionStop, prediction: true, self: protocol.MovementSelf{Gate: protocol.MovementReady}}
			s.SetPhysicalDirectionWithIntent(protocol.DirectionUp, 42, 7)
			s.SetPhysicalDirectionWithIntent(protocol.DirectionStop, 42, 0)
			if s.tap.bindingEpoch != 42 || s.tap.intentID != 7 || s.tap.expires.IsZero() {
				t.Fatal("lost correlation", s.tap)
			}
			if _, _, ok := s.StoppedWitness(); ok {
				t.Fatal("buffered motion granted witness")
			}
			switch name {
			case "revision":
				s.pose.Revision++
			case "expired":
				s.tap.expires = time.Now().Add(-time.Millisecond)
			case "new-write":
				s.sent++
			case "busy":
				s.self.Gate = protocol.MovementBusy
			case "suspended":
				s.self.Gate = protocol.MovementSuspended
			case "timeout":
				s.self.Gate = protocol.MovementTimeout
			case "local-scope":
				s.SetPhysicalDirectionWithIntent(protocol.DirectionStop, 43, 0)
			}
			s.pruneTapLocked(time.Now())
			if !s.tap.expires.IsZero() {
				t.Fatal("tap survived authority boundary", s.tap)
			}
		})
	}
}
