package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
)

func modeFixture(a Auth) Loaded {
	f := fixtureFarm()
	f.ModeCommandsBound = true
	f.Revision = 1
	return Loaded{Profile: Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: "default"}, Farm: f}
}
func modeTrade(t *testing.T, a Auth) ModeCommandIntent {
	t.Helper()
	q, e := NewNonToolCommand(1, protocol.CommandTownTrade, protocol.TownTradePayload{Mode: "buy", ItemID: 0, Quantity: 2})
	if e != nil {
		t.Fatal(e)
	}
	i, e := NewModeCommandIntent(a, modeFixture(a), ModeTown, q)
	if e != nil {
		t.Fatal(e)
	}
	return i
}
func tradeModeReceipt() protocol.CommandResponse {
	return protocol.CommandResponse{Revision: 2, ServerTime: time.Now().UTC(), Result: json.RawMessage(`{"affected":1,"item_id":0,"quantity":2,"commerce":{"venue":"seed-house","bag":[{"item_id":0,"delta":2}],"coin_delta":-400,"unit_price":200,"met_resident_id":"lien"}}`)}
}
func TestModeBoundTownCommandFreshAndReplayOnlyOnRealSocket(t *testing.T) {
	a := fixtureAuth()
	b := a
	b.AccessToken = qaToken(7)
	b.RefreshToken = qaToken(8)
	intent := modeTrade(t, a)
	const gen uint64 = 9007199254740999
	var mu sync.Mutex
	calls := 0
	var first []byte
	var authRotated bool
	join := protocol.JoinResponse{ChannelID: "town-001", PublicActorID: qaTownID}
	p := r.At(12, 8).Center()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.URL.Path {
		case protocol.RouteTownWS:
			c, e := websocket.Accept(w, req, &websocket.AcceptOptions{Subprotocols: []string{protocol.FishingTownSubprotocol}, CompressionMode: websocket.CompressionDisabled})
			if e != nil {
				return
			}
			defer c.CloseNow()
			ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()
			qaWrite(t, c, ctx, map[string]any{"type": "town_fishing_lease", "generation": gen})
			qaWrite(t, c, ctx, protocol.TownSnapshot{Type: "snapshot", ChannelID: join.ChannelID, Sequence: 1, ServerTick: 1, Peers: []protocol.TownPeer{{PublicActorID: join.PublicActorID, DisplayName: "pink_qa", X: p.X, Y: p.Y, Facing: protocol.DirectionDown, Motion: protocol.MotionIdle, AppearanceKey: "default"}}})
			_, _, _ = c.Read(ctx)
		case protocol.RouteMe:
			_ = json.NewEncoder(w).Encode(modeFixture(a).Profile)
		case protocol.RouteFarm:
			f := modeFixture(a).Farm
			mu.Lock()
			if calls > 0 {
				f.Revision = 2
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(f)
		case protocol.RouteRefresh:
			mu.Lock()
			authRotated = true
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(b)
		case protocol.RouteFarmCommands:
			raw, _ := io.ReadAll(req.Body)
			mu.Lock()
			defer mu.Unlock()
			calls++
			if calls == 1 {
				first = bytes.Clone(raw)
				if req.Header.Get(protocol.TownGenerationHeader) != strconv.FormatUint(gen, 10) || req.Header.Get(protocol.FarmGenerationHeader) != "" {
					t.Error("fresh exact Town header missing")
				}
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(protocol.ErrorEnvelope(protocol.CodeUnauthenticated))
				return
			}
			if !bytes.Equal(first, raw) || req.Header.Get(protocol.TownGenerationHeader) != "" || req.Header.Get(protocol.FarmGenerationHeader) != "" || req.Header.Get("Authorization") != "Bearer "+b.AccessToken || !authRotated {
				t.Error("replacement retry not exact headerless receipt-only")
			}
			_ = json.NewEncoder(w).Encode(tradeModeReceipt())
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	api, e := New(srv.URL)
	if e != nil {
		t.Fatal(e)
	}
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	conn, e := api.DialTownFishing(ctx, a.AccessToken, join)
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Close()
	if _, e = api.CommandTownMode(ctx, a, conn, intent); !errors.Is(e, ErrModeNotReady) {
		t.Fatal("before self", e)
	}
	if _, e = conn.Read(ctx); e != nil {
		t.Fatal(e)
	}
	out := ExecuteModeCommand(ctx, api, a, intent, nil, conn, false)
	if out.Receipt == nil || out.RetrySame || out.ReadErr != nil || out.Auth != b || out.Loaded.Farm.Revision != 2 {
		t.Fatal(out)
	}
	mu.Lock()
	n := calls
	mu.Unlock()
	if n != 2 {
		t.Fatal(n)
	}
	if _, e = api.CommandTownMode(ctx, b, conn, intent); !errors.Is(e, ErrIdentity) {
		t.Fatal("old socket used refreshed token", e)
	}
}
func TestModeBoundReplayRejectsDowngradeAndWrongScope(t *testing.T) {
	a := fixtureAuth()
	i := modeTrade(t, a)
	q := i.Request()
	if _, e := NewModeCommandIntent(a, modeFixture(a), ModeFarm, q); e == nil {
		t.Fatal("wrong scope")
	}
	unbound := modeFixture(a)
	unbound.Farm.ModeCommandsBound = false
	if _, e := NewModeCommandIntent(a, unbound, ModeTown, q); e == nil {
		t.Fatal("unbound intent")
	}
	posts := 0
	api := mock(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case protocol.RouteMe:
			return reply(200, modeFixture(a).Profile), nil
		case protocol.RouteFarm:
			return reply(200, unbound.Farm), nil
		case protocol.RouteFarmCommands:
			posts++
			return reply(500, nil), nil
		default:
			t.Fatal(req.URL.Path)
			return nil, nil
		}
	})
	if _, e := api.ReplayModeCommand(context.Background(), a, i); !errors.Is(e, ErrModeNotReady) || posts != 0 {
		t.Fatal("old M2 could mutate", e, posts)
	}
	q.Payload[0] = 'x'
	if !json.Valid(i.Request().Payload) {
		t.Fatal("mutable retained bytes")
	}
}
func TestModeBoundCapabilityStrictOptionalBool(t *testing.T) {
	a := fixtureAuth()
	f := modeFixture(a).Farm
	raw, _ := json.Marshal(f)
	var out Farm
	if e := decodeResponse(raw, &out); e != nil || !out.ModeCommandsBound {
		t.Fatal(e)
	}
	f.ModeCommandsBound = false
	raw, _ = json.Marshal(f)
	if e := decodeResponse(raw, &out); e != nil || out.ModeCommandsBound {
		t.Fatal("absent old metadata", e)
	}
	for _, tail := range []string{`,"mode_commands_bound":null}`, `,"mode_commands_bound":"true"}`, `,"mode_commands_bound":true,"mode_commands_bound":false}`, `,"Mode_commands_bound":true}`} {
		bad := append(bytes.Clone(raw[:len(raw)-1]), []byte(tail)...)
		if e := decodeResponse(bad, &out); e == nil {
			t.Fatal("accepted malformed capability", string(bad))
		}
	}
}

// Actual sockets with fresh validated poses remain live while the HTTP edge
// loses its bound capability, changes its durable revision, or rotates auth.
// No fresh POST may use the cached capability or a replacement generation.
func TestModeFreshPreflightCurrentCapabilityBothSockets(t *testing.T) {
	for _, scope := range []ModeCommandScope{ModeFarm, ModeTown} {
		for _, scenario := range []string{"downgrade", "stale_revision", "unauthenticated", "socket_closed"} {
			t.Run(fmt.Sprintf("%d/%s", scope, scenario), func(t *testing.T) {
				a := fixtureAuth()
				b := a
				b.AccessToken = qaToken(7)
				b.RefreshToken = qaToken(8)
				var posts, refreshes atomic.Int32
				var closeSocket func()
				ready := make(chan struct{})
				join := protocol.JoinResponse{ChannelID: "town-001", PublicActorID: qaTownID}
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					switch req.URL.Path {
					case protocol.RouteTownWS, protocol.RouteFarmWS:
						c, e := websocket.Accept(w, req, &websocket.AcceptOptions{Subprotocols: []string{protocol.FishingTownSubprotocol}, CompressionMode: websocket.CompressionDisabled})
						if e != nil {
							return
						}
						defer c.CloseNow()
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						if req.URL.Path == protocol.RouteTownWS {
							qaWrite(t, c, ctx, map[string]any{"type": "town_fishing_lease", "generation": uint64(9007199254740999)})
							p := r.At(12, 8).Center()
							qaWrite(t, c, ctx, protocol.TownSnapshot{Type: "snapshot", ChannelID: join.ChannelID, Sequence: 1, ServerTick: 1, Peers: []protocol.TownPeer{{PublicActorID: join.PublicActorID, DisplayName: "pink_qa", X: p.X, Y: p.Y, Facing: protocol.DirectionDown, Motion: protocol.MotionIdle, AppearanceKey: "default"}}})
						} else {
							p := FarmPose{Type: "farm_pose", Generation: 7, Revision: 1, ServerTick: 1, X: 100, Y: 100, Facing: protocol.DirectionDown}
							raw, _ := json.Marshal(p)
							if c.Write(ctx, websocket.MessageText, raw) != nil {
								return
							}
						}
						_, _, _ = c.Read(ctx)
					case protocol.RouteMe:
						_ = json.NewEncoder(w).Encode(modeFixture(a).Profile)
					case protocol.RouteFarm:
						f := modeFixture(a).Farm
						switch scenario {
						case "downgrade":
							f.ModeCommandsBound = false
						case "stale_revision":
							f.Revision = 2
						case "unauthenticated":
							if req.Header.Get("Authorization") == "Bearer "+a.AccessToken {
								w.WriteHeader(401)
								_ = json.NewEncoder(w).Encode(protocol.ErrorEnvelope(protocol.CodeUnauthenticated))
								return
							}
						case "socket_closed":
							<-ready
							closeSocket()
						}
						_ = json.NewEncoder(w).Encode(f)
					case protocol.RouteRefresh:
						refreshes.Add(1)
						_ = json.NewEncoder(w).Encode(b)
					case protocol.RouteFarmCommands:
						posts.Add(1)
						w.WriteHeader(500)
					default:
						w.WriteHeader(404)
					}
				}))
				defer srv.Close()
				api, e := New(srv.URL)
				if e != nil {
					t.Fatal(e)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				var farm *FarmSocket
				var town *TownConnection
				var intent ModeCommandIntent
				if scope == ModeFarm {
					farm, e = api.OpenFarmSocket(ctx, a)
					if e != nil {
						t.Fatal(e)
					}
					defer farmStoppedQAClose(t, farm)
					closeSocket = func() { farm.Close() }
					q, e := NewNonToolCommand(1, protocol.CommandRefill, protocol.TilePayload{Row: 1, Col: 1})
					if e != nil {
						t.Fatal(e)
					}
					intent, e = NewModeCommandIntent(a, modeFixture(a), scope, q)
					if e != nil {
						t.Fatal(e)
					}
				} else {
					town, e = api.DialTownFishing(ctx, a.AccessToken, join)
					if e != nil {
						t.Fatal(e)
					}
					defer town.Close()
					if _, e = town.Read(ctx); e != nil {
						t.Fatal(e)
					}
					closeSocket = func() { _ = town.Close() }
					intent = modeTrade(t, a)
				}
				close(ready)
				out := ExecuteModeCommand(ctx, api, a, intent, farm, town, false)
				if out.Receipt != nil || out.RetrySame || !modeNotSent(out.CommandErr) || posts.Load() != 0 || out.ReadErr != nil {
					t.Fatalf("known unsent not cleared: %+v posts=%d", out, posts.Load())
				}
				if scenario == "unauthenticated" && (out.Auth != b || refreshes.Load() != 1) {
					t.Fatal("fresh preflight refresh", out.Auth.Account.ID, refreshes.Load())
				}
				// An already uncertain UUID cannot be retired merely because a new
				// capability GET cannot authorize its receipt replay.
				if scenario == "downgrade" {
					out = ExecuteModeCommand(ctx, api, a, intent, nil, nil, true)
					if !out.RetrySame || !modeNotSent(out.CommandErr) || posts.Load() != 0 {
						t.Fatal("prior uncertainty lost", out)
					}
				}
			})
		}
	}
}

// Even an exact recognized 403 returned by a CAPABILITY GET is not a
// rejection of the original command (the POST was never reached).
func TestModePriorReceiptPreflightRejectedDoesNotResolve(t *testing.T) {
	a := fixtureAuth()
	i := modeTrade(t, a)
	posts := 0
	api := mock(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case protocol.RouteMe:
			return reply(200, modeFixture(a).Profile), nil
		case protocol.RouteFarm:
			return reply(403, protocol.ErrorEnvelope(protocol.CodeForbidden)), nil
		case protocol.RouteFarmCommands:
			posts++
			return reply(500, nil), nil
		default:
			t.Fatal(req.URL.Path)
			return nil, nil
		}
	})
	out := ExecuteModeCommand(context.Background(), api, a, i, nil, nil, true)
	if !out.RetrySame || !modeNotSent(out.CommandErr) || posts != 0 || out.Receipt != nil {
		t.Fatal("lost uncertain receipt", out, posts)
	}
}
func TestModePriorReceiptPreflightRotationOnlyHeaderless(t *testing.T) {
	a := fixtureAuth()
	b := a
	b.AccessToken = qaToken(7)
	b.RefreshToken = qaToken(8)
	i := modeTrade(t, a)
	posts, refreshes := 0, 0
	api := mock(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case protocol.RouteMe:
			if req.Header.Get("Authorization") == "Bearer "+a.AccessToken {
				return reply(401, protocol.ErrorEnvelope(protocol.CodeUnauthenticated)), nil
			}
			return reply(200, modeFixture(a).Profile), nil
		case protocol.RouteFarm:
			f := modeFixture(a).Farm
			f.Revision = 2
			return reply(200, f), nil
		case protocol.RouteRefresh:
			refreshes++
			return reply(200, b), nil
		case protocol.RouteFarmCommands:
			posts++
			if req.Header.Get(protocol.TownGenerationHeader) != "" || req.Header.Get(protocol.FarmGenerationHeader) != "" || req.Header.Get("Authorization") != "Bearer "+b.AccessToken {
				t.Fatal("unexpected fresh authority")
			}
			raw, _ := io.ReadAll(req.Body)
			want, _ := json.Marshal(i.Request())
			if !bytes.Equal(raw, want) {
				t.Fatal("changed immutable receipt query")
			}
			return reply(200, tradeModeReceipt()), nil
		default:
			t.Fatal(req.URL.Path)
			return nil, nil
		}
	})
	out := ExecuteModeCommand(context.Background(), api, a, i, nil, nil, true)
	if out.RetrySame || out.Receipt == nil || out.Auth != b || out.ReadErr != nil || posts != 1 || refreshes != 1 {
		t.Fatal("exact replay after rotation", out, posts, refreshes)
	}
}
