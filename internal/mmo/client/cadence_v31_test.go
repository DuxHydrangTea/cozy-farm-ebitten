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

func TestFarmV31NegotiationFallback(t *testing.T) {
	for _, selected := range []string{protocol.MovementPredictionSubprotocol, protocol.FarmCadenceV3Subprotocol, protocol.FarmCadenceV31Subprotocol} {
		t.Run(selected, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				offered := r.Header.Get("Sec-WebSocket-Protocol")
				if !strings.Contains(offered, protocol.FarmCadenceV31Subprotocol) || !strings.Contains(offered, protocol.MovementPredictionSubprotocol) {
					t.Error("missing v31/fallback offer")
				}
				c, e := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled, Subprotocols: []string{selected}})
				if e != nil {
					return
				}
				defer c.CloseNow()
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				p := FarmPose{Type: "farm_pose", Generation: 2, Revision: 1, ServerTick: 8, X: 100, Y: 100, Facing: protocol.DirectionDown}
				raw, _ := json.Marshal(farmPredictionWire{Type: protocol.FarmPredictionMessageType, Pose: p, Self: protocol.MovementSelf{Generation: 2, EffectiveDirection: protocol.DirectionStop, Gate: protocol.MovementReady}})
				if c.Write(ctx, websocket.MessageText, raw) == nil {
					_, _, _ = c.Read(ctx)
				}
			}))
			defer srv.Close()
			api, e := New(srv.URL)
			if e != nil {
				t.Fatal(e)
			}
			api.cadenceV3 = true
			api.cadenceV31 = true
			s, e := api.OpenFarmPredictionSocket(context.Background(), fixtureAuth())
			if e != nil {
				t.Fatal(e)
			}
			defer s.Close()
			if s.CadenceDeltaEnabled() != (selected == protocol.FarmCadenceV31Subprotocol) || (s.v3 != nil) != (selected != protocol.MovementPredictionSubprotocol) {
				t.Fatal("negotiation mismatch")
			}
		})
	}
}
