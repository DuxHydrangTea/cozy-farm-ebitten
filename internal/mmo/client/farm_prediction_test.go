package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"github.com/coder/websocket"
)

func TestFarmPredictionStrictEnvelope(t *testing.T) {
	p := FarmPose{Type: "farm_pose", Generation: 7, Revision: 1, ServerTick: 9, X: 100, Y: 100, Facing: protocol.DirectionDown}
	self := protocol.MovementSelf{Generation: 7, EffectiveDirection: protocol.DirectionStop, Gate: protocol.MovementReady}
	v := farmPredictionWire{Type: protocol.FarmPredictionMessageType, Pose: p, Self: self}
	b, _ := json.Marshal(v)
	if got, s, e := decodeFarmMovementFrame(b, true); e != nil || got != p || s != self {
		t.Fatal("valid frame", e)
	}
	if _, _, e := decodeFarmMovementFrame(b, false); e == nil {
		t.Fatal("negotiated frame accepted as legacy")
	}
	old, _ := json.Marshal(p)
	if _, _, e := decodeFarmMovementFrame(old, true); e == nil {
		t.Fatal("downgrade accepted")
	}
	if _, s, e := decodeFarmMovementFrame(old, false); e != nil || s != (protocol.MovementSelf{}) {
		t.Fatal("legacy fallback", e)
	}
	for _, mutated := range []string{
		strings.Replace(string(b), `"generation":7,"accepted_seq"`, `"generation":8,"accepted_seq"`, 1),
		strings.Replace(string(b), `"accepted_seq":0`, `"accepted_seq":1`, 1),
		strings.Replace(string(b), `"actor_step":0,`, "", 1),
		strings.Replace(string(b), `"gate":"ready"`, `"gate":"ready","gate":"ready"`, 1),
		strings.Replace(string(b), `"gate":"ready"`, `"gate":"ready","account_id":"foreign"`, 1),
	} {
		if _, _, e := decodeFarmMovementFrame([]byte(mutated), true); e == nil {
			t.Fatalf("malformed accepted: %s", mutated)
		}
	}
}

func TestFarmPredictionLegacyServerFallback(t *testing.T) {
	a := fixtureAuth()
	for _, tc := range []struct {
		name           string
		optIn, capable bool
	}{
		{"default-old", false, false},
		{"default-capable", false, true},
		{"opt-in-old", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				want := ""
				if tc.optIn {
					want = protocol.MovementPredictionSubprotocol
				}
				if got := r.Header.Get("Sec-WebSocket-Protocol"); got != want {
					t.Errorf("offer = %q, want %q", got, want)
				}
				opts := &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled}
				if tc.capable {
					opts.Subprotocols = []string{protocol.MovementPredictionSubprotocol}
				}
				c, e := websocket.Accept(w, r, opts)
				if e != nil {
					return
				}
				defer c.CloseNow()
				if c.Subprotocol() != "" {
					t.Error("legacy connection selected a prediction protocol")
					return
				}
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				p := FarmPose{Type: "farm_pose", Generation: 2, Revision: 1, ServerTick: 8, X: 100, Y: 100, Facing: protocol.DirectionDown}
				raw, _ := json.Marshal(p)
				if c.Write(ctx, websocket.MessageText, raw) != nil {
					return
				}
				_, _, _ = c.Read(ctx)
			}))
			defer srv.Close()
			h, e := New(srv.URL)
			if e != nil {
				t.Fatal(e)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			open := h.OpenFarmSocket
			if tc.optIn {
				open = h.OpenFarmPredictionSocket
			}
			s, e := open(ctx, a)
			if e != nil {
				t.Fatal(e)
			}
			defer s.Close()
			if _, ok := s.LatestPose(); !ok {
				t.Fatal("legacy pose unavailable")
			}
			if _, ok := s.LatestFarmPrediction(); ok {
				t.Fatal("fallback falsely enabled prediction")
			}
		})
	}
}
func TestFarmPredictionRejectsMalformedNegotiatedFirstFrame(t *testing.T) {
	a := fixtureAuth()
	for _, kind := range []string{"downgrade", "future-ack", "wrong-generation", "not-anchor"} {
		t.Run(kind, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Sec-WebSocket-Protocol") != protocol.MovementPredictionSubprotocol {
					t.Error("missing explicit prediction offer")
				}
				c, e := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled, Subprotocols: []string{protocol.MovementPredictionSubprotocol}})
				if e != nil {
					return
				}
				defer c.CloseNow()
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				p := FarmPose{Type: "farm_pose", Generation: 2, Revision: 1, ServerTick: 8, X: 100, Y: 100, Facing: protocol.DirectionDown}
				self := protocol.MovementSelf{Generation: 2, EffectiveDirection: protocol.DirectionStop, Gate: protocol.MovementReady}
				v := farmPredictionWire{Type: protocol.FarmPredictionMessageType, Pose: p, Self: self}
				var raw []byte
				switch kind {
				case "downgrade":
					raw, _ = json.Marshal(p)
				case "future-ack":
					v.Pose.AckSeq = 1
					v.Self.AcceptedSeq = 1
					raw, _ = json.Marshal(v)
				case "wrong-generation":
					v.Self.Generation = 3
					raw, _ = json.Marshal(v)
				case "not-anchor":
					v.Self.ActorStep = 1
					v.Self.ProcessedTick = 8
					v.Self.EffectiveSinceTick = 8
					raw, _ = json.Marshal(v)
				}
				_ = c.Write(ctx, websocket.MessageText, raw)
			}))
			defer srv.Close()
			h, e := New(srv.URL)
			if e != nil {
				t.Fatal(e)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			s, e := h.OpenFarmPredictionSocket(ctx, a)
			if s != nil || e != ErrResponse {
				if s != nil {
					s.Close()
				}
				t.Fatal("invalid negotiation accepted", e)
			}
		})
	}
}
