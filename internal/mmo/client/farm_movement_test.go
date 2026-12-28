package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"github.com/coder/websocket"
)

func TestFarmPoseStrict(t *testing.T) {
	p := FarmPose{Type: "farm_pose", Generation: 1, AckSeq: 0, Revision: 0, ServerTick: 0, X: 15, Y: 15, Facing: protocol.DirectionDown}
	b, _ := json.Marshal(p)
	if _, e := decodeFarmPose(b); e != nil {
		t.Fatal(e)
	}
	for _, raw := range []string{
		`{"type":"farm_pose","generation":1,"ack_seq":0,"revision":0,"server_tick":0,"x":15,"y":15,"facing":"stop","moving":false}`,
		`{"type":"farm_pose","generation":1,"ack_seq":0,"revision":0,"server_tick":0,"x":-1,"y":15,"facing":"down","moving":false}`,
		`{"type":"farm_pose","generation":1,"ack_seq":0,"revision":0,"server_tick":0,"x":15,"y":15,"facing":"down","moving":false,"quantity":100}`,
		`{"type":"farm_pose","generation":1,"ack_seq":0,"revision":0,"server_tick":0,"x":15,"x":15,"y":15,"facing":"down","moving":false}`,
		`{"type":"farm_pose","generation":1,"ack_seq":0,"revision":0,"server_tick":0,"x":15,"y":15,"facing":"down"}`,
	} {
		if _, e := decodeFarmPose([]byte(raw)); e == nil {
			t.Fatal("invalid pose", raw)
		}
	}
}
func TestFarmSocketRealWSInputOnlyAndGenerationGuard(t *testing.T) {
	a := fixtureAuth()
	seen := make(chan protocol.MoveRequest, 8)
	bad := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != protocol.RouteFarmWS || req.URL.RawQuery != "" || req.Header.Get("Authorization") != "Bearer "+a.AccessToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		conn, e := websocket.Accept(w, req, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
		if e != nil {
			return
		}
		defer conn.CloseNow()
		conn.SetReadLimit(256)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		p := FarmPose{Type: "farm_pose", Generation: 7, Revision: 1, ServerTick: 1, X: 100, Y: 100, Facing: protocol.DirectionDown}
		write := func() bool { b, _ := json.Marshal(p); return conn.Write(ctx, websocket.MessageText, b) == nil }
		if !write() {
			return
		}
		for {
			kind, raw, e := conn.Read(ctx)
			if e != nil || kind != websocket.MessageText {
				return
			}
			q, e := protocol.DecodeMove(raw)
			if e != nil {
				return
			}
			seen <- q
			p.AckSeq = q.Seq
			p.ServerTick++
			p.Moving = q.Direction != protocol.DirectionStop
			if q.Direction == protocol.DirectionUp {
				p.Y -= 5.25
				p.Facing = q.Direction
			}
			if !write() {
				return
			}
			if q.Direction == protocol.DirectionStop {
				select {
				case <-bad:
				case <-ctx.Done():
					return
				}
				p.Generation++
				_ = write()
				return
			}
		}
	}))
	defer server.Close()
	h, e := New(server.URL)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	socket, e := h.OpenFarmSocket(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	defer socket.Close()
	l, ok := socket.CadenceLease()
	if !ok || l.AccountID != a.Account.ID || l.FarmID != a.FarmID || l.Generation != 7 || l.Connection == 0 {
		t.Fatal("lease not bound")
	}
	if socket.SetDirection(protocol.Direction("teleport")) {
		t.Fatal("invalid direction")
	}
	if !socket.SetDirection(protocol.DirectionUp) {
		t.Fatal("up not sent")
	}
	select {
	case q := <-seen:
		if q.Direction != protocol.DirectionUp || q.Seq != 1 {
			t.Fatal(q)
		}
	case <-ctx.Done():
		t.Fatal("up timeout")
	}
	waitPose := func(seq uint64, moving bool) {
		t.Helper()
		deadline := time.After(time.Second)
		for {
			if p, ok := socket.LatestPose(); ok && p.AckSeq >= seq && p.Moving == moving {
				return
			}
			select {
			case <-deadline:
				t.Fatal("pose timeout")
			case <-time.After(time.Millisecond):
			}
		}
	}
	waitPose(1, true)
	if p, _ := socket.LatestPose(); p.Y != 94.75 {
		t.Fatal("server pose wrong", p.Y)
	}
	socket.SetDirection(protocol.DirectionStop)
	select {
	case q := <-seen:
		if q.Direction != protocol.DirectionStop || q.Seq != 2 {
			t.Fatal(q)
		}
	case <-ctx.Done():
		t.Fatal("stop timeout")
	}
	waitPose(2, false)
	close(bad)
	select {
	case <-socket.Done():
	case <-ctx.Done():
		t.Fatal("bad generation not closed")
	}
	if socket.Err() != ErrResponse {
		t.Fatal("bad generation accepted", socket.Err())
	}
	if _, ok = socket.CadenceLease(); ok {
		t.Fatal("closed lease exposed")
	}
}
