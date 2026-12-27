package client

import (
	"context"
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

func TestOptInTownFishingGenerationAndMalformedFirstFrame(t *testing.T) {
	join := protocol.JoinResponse{ChannelID: "town-001", PublicActorID: qaTownID}
	goodSnapshot := `{"type":"snapshot","channel_id":"town-001","sequence":1,"server_tick":0,"peers":[{"public_actor_id":"` + qaTownID + `","display_name":"farmer-a","x":10,"y":20,"facing":"down","motion":"idle","appearance_key":"default"}]}`
	lease := `{"type":"town_fishing_lease","generation":18446744073709551615}`
	cases := []struct {
		name, first       string
		kind              websocket.MessageType
		negotiates, valid bool
	}{
		{"full_uint64", lease, websocket.MessageText, true, true},
		{"downgrade", goodSnapshot, websocket.MessageText, false, false},
		{"ordinary_snapshot_first", goodSnapshot, websocket.MessageText, true, false},
		{"binary", lease, websocket.MessageBinary, true, false},
		{"duplicate_generation", `{"type":"town_fishing_lease","generation":1,"generation":2}`, websocket.MessageText, true, false},
		{"wrong_case", `{"type":"town_fishing_lease","Generation":1}`, websocket.MessageText, true, false},
		{"zero", `{"type":"town_fishing_lease","generation":0}`, websocket.MessageText, true, false},
		{"fraction", `{"type":"town_fishing_lease","generation":1.5}`, websocket.MessageText, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				calls.Add(1)
				if req.URL.Path != protocol.RouteTownWS || req.URL.RawQuery != "" || req.Header.Get("Authorization") != "Bearer "+qaToken(1) {
					w.WriteHeader(403)
					return
				}
				opts := &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled}
				if tc.negotiates {
					opts.Subprotocols = []string{protocol.FishingTownSubprotocol}
				}
				c, e := websocket.Accept(w, req, opts)
				if e != nil {
					return
				}
				defer c.CloseNow()
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				if e = c.Write(ctx, tc.kind, []byte(tc.first)); e != nil {
					return
				}
				if tc.valid {
					if e = c.Write(ctx, websocket.MessageText, []byte(goodSnapshot)); e != nil {
						return
					}
					_, _, _ = c.Read(ctx)
				}
			}))
			defer srv.Close()
			api, e := New(srv.URL)
			if e != nil {
				t.Fatal(e)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			c, e := api.DialTownFishing(ctx, qaToken(1), join)
			if !tc.valid {
				if c != nil || !errors.Is(e, ErrResponse) {
					t.Fatalf("invalid connection accepted: %v %v", c, e)
				}
				if calls.Load() != 1 {
					t.Fatal("fallback dial")
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			defer c.Close()
			if _, ok := c.FishingModeLease(); ok {
				t.Fatal("lease exposed before self snapshot")
			}
			f, e := c.Read(ctx)
			if e != nil || f.Generation != c.Generation() || f.Self.PublicActorID != join.PublicActorID {
				t.Fatal(f, e)
			}
			l, ok := c.FishingModeLease()
			if !ok || l.TownGeneration != math.MaxUint64 || l.FarmGeneration != 0 || c.Generation() == l.TownGeneration {
				t.Fatal(l, ok)
			}
			_ = c.Close()
			if got, ok := c.FishingModeLease(); ok || got != (FishingLease{}) {
				t.Fatal("closed lease retained", got, ok)
			}
		})
	}
}
