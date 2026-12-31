//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
)

func shopQAToken(b byte) string {
	return base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32))
}
func TestMMOTownTradeNativeActualMockWire(t *testing.T) {
	for _, sell := range []bool{false, true} {
		t.Run(fmt.Sprintf("sell=%t", sell), func(t *testing.T) {
			epoch := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
			ctx := context.Background()
			f, err := domain.NewFarm(ctx, epoch)
			if err != nil {
				t.Fatal(err)
			}
			s, err := domain.Decode(f)
			if err != nil {
				t.Fatal(err)
			}
			s.Player = r.FarmTownGate().Center()
			item := r.SeedItem(r.CropWheat)
			qty := 2
			mode := "buy"
			position := r.At(12, 8).Center()
			if sell {
				item = r.ProduceItem(r.CropWheat)
				qty = 100
				mode = "sell"
				position = r.At(25, 44).Center()
				s.Economy.Bag[item] = 100
			}
			f.Data, err = json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			rawBefore := bytes.Clone(f.Data)
			gate := s.Player
			wallet, bag := s.Coins, s.BagQty(item)
			a := client.Auth{AccessToken: shopQAToken(1), RefreshToken: shopQAToken(2), AccessExpiresAt: epoch.Add(time.Hour), RefreshExpiresAt: epoch.Add(2 * time.Hour), Account: protocol.Account{ID: "account", Username: "shop_qa"}, FarmID: "farm"}
			pr := protocol.MeResponse{Account: a.Account, FarmID: a.FarmID, AppearanceID: "default"}
			join := protocol.JoinResponse{ChannelID: "town-001", PublicActorID: "10000000-0000-4000-8000-000000000001"}
			const gen uint64 = 9007199254740999
			var mu sync.Mutex
			var rev int64
			var posted int
			var request protocol.CommandRequest
			var receipt protocol.CommandResponse
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if req.Header.Get("Authorization") != "Bearer "+a.AccessToken {
					w.WriteHeader(401)
					return
				}
				switch req.URL.Path {
				case protocol.RouteTownWS:
					c, e := websocket.Accept(w, req, &websocket.AcceptOptions{Subprotocols: []string{protocol.FishingTownSubprotocol}, CompressionMode: websocket.CompressionDisabled})
					if e != nil {
						return
					}
					defer c.CloseNow()
					ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
					defer stop()
					send := func(v any) { raw, _ := json.Marshal(v); _ = c.Write(ctx, websocket.MessageText, raw) }
					send(map[string]any{"type": "town_fishing_lease", "generation": gen})
					for i := uint64(1); i <= 2; i++ {
						send(protocol.TownSnapshot{Type: "snapshot", ChannelID: join.ChannelID, Sequence: i, ServerTick: i, Peers: []protocol.TownPeer{{PublicActorID: join.PublicActorID, DisplayName: "shop_qa", X: position.X, Y: position.Y, Facing: protocol.DirectionUp, Motion: protocol.MotionIdle, AppearanceKey: "default"}}})
					}
					_, _, _ = c.Read(ctx)
				case protocol.RouteMe:
					_ = json.NewEncoder(w).Encode(pr)
				case protocol.RouteFarm:
					mu.Lock()
					defer mu.Unlock()
					_ = json.NewEncoder(w).Encode(protocol.FarmResponse{ModeCommandsBound: true, FarmID: a.FarmID, SchemaVersion: 12, Revision: rev, ServerTime: f.LastSimulatedAt, LastSimulatedAt: f.LastSimulatedAt, Snapshot: f.Data})
				case protocol.RouteFarmCommands:
					q, e := protocol.DecodeCommand(req.Body)
					if e != nil {
						t.Error(e)
						w.WriteHeader(400)
						return
					}
					mu.Lock()
					defer mu.Unlock()
					if posted > 0 && q.RequestID == request.RequestID {
						if q.ExpectedRevision != request.ExpectedRevision || !bytes.Equal(q.Payload, request.Payload) {
							t.Error("changed replay")
						}
						_ = json.NewEncoder(w).Encode(receipt)
						return
					}
					if req.Header.Get(protocol.TownGenerationHeader) != strconv.FormatUint(gen, 10) || q.Type != protocol.CommandTownTrade || q.ExpectedRevision != rev {
						t.Error("not exact fresh Town command")
						w.WriteHeader(403)
						return
					}
					var data protocol.TownTradePayload
					if json.Unmarshal(q.Payload, &data) != nil || data.Mode != mode || data.ItemID != int(item) || data.Quantity != qty {
						t.Error("wrong selected trade", data)
						w.WriteHeader(400)
						return
					}
					prepared, e := domain.PrepareCommand(ctx, f.LastSimulatedAt, rev, domain.Command{Type: string(q.Type), Payload: q.Payload})
					if e != nil {
						t.Error(e)
						w.WriteHeader(400)
						return
					}
					next, result, e := prepared.MutateTownAt(f, domain.TownCommandPose{Position: position, Facing: protocol.DirectionUp})
					if e != nil {
						t.Error(e)
						w.WriteHeader(400)
						return
					}
					f = next
					rev++
					posted++
					request = q
					receipt = protocol.CommandResponse{Revision: rev, ServerTime: epoch, Result: result}
					_ = json.NewEncoder(w).Encode(receipt)
				default:
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			api, err := client.New(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			out, loaded, err := client.Fetch(ctx, api, a)
			if err != nil || out != a {
				t.Fatal(err)
			}
			state, err := decodeMMOFarm(loaded.Farm)
			if err != nil {
				t.Fatal(err)
			}
			rawBefore, _ = json.Marshal(state)
			conn, err := api.DialTownFishing(ctx, a.AccessToken, join)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			first, err := conn.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			g := &mmoShell{
				mmoSession:          mmoSession{auth: a},
				mmoWorldView:        mmoWorldView{loaded: loaded, preview: &riverGame{s: state}, lastRevision: 0, hasRevision: true},
				mmoNetwork:          mmoNetwork{api: api},
				mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true}},
			}
			g.cachedPreview = g.preview
			g.town = mmoTownRuntime{mode: "town", joined: join, conn: conn, frame: first, hasFrame: true, panel: newRiverMMOTown(100, 100, nil), pump: &mmoTownDirectionPump{desired: protocol.DirectionStop, changed: make(chan struct{}, 1)}}
			if !g.openMMOTownShop() {
				t.Fatal("cannot open actual counter")
			}
			if g.reviewMMOTownShop() {
				t.Fatal("review before fresh self after stop")
			}
			second, err := conn.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			g.town.frame = second
			projection, ok := g.townShopProjection()
			if !ok {
				t.Fatal("projection")
			}
			idx := -1
			for n, id := range g.townShop.items {
				if id == item {
					idx = n
				}
			}
			if idx < 0 {
				t.Fatal("catalog")
			}
			g.townShop.choose(idx)
			g.townShopQty(projection, qty)
			if !g.reviewMMOTownShop() {
				t.Fatal("read-only review")
			}
			g.loaded.Farm.Revision++
			if g.confirmMMOTownShop() || g.pending != nil {
				t.Fatal("stale quote posted")
			}
			g.loaded.Farm.Revision--
			if !g.reviewMMOTownShop() {
				t.Fatal("re-review")
			}
			if !g.confirmMMOTownShop() || g.pending == nil {
				t.Fatal("not posted")
			}
			if g.confirmMMOTownShop() {
				t.Fatal("double confirmation")
			}
			before, err := json.Marshal(state)
			if err != nil || !bytes.Equal(before, rawBefore) {
				t.Fatal("local owner mutated before receipt")
			}
			limit := time.Now().Add(4 * time.Second)
			for g.pending != nil && time.Now().Before(limit) {
				g.poll()
				time.Sleep(time.Millisecond)
			}
			if g.pending != nil || g.commands.retry != nil || g.loaded.Farm.Revision != 1 || g.acknowledgedFloor[g.commandOwner()] != 1 || g.preview.s.InTown() || g.preview.s.Player != gate || g.town.mode != "town" {
				t.Fatal("receipt did not install exact private view", g.notice)
			}
			wantWallet, wantBag := wallet-qty*200, bag+qty
			if sell {
				wantWallet = wallet + qty*6
				wantBag = bag - qty
			}
			mu.Lock()
			count := posted
			mu.Unlock()
			if g.preview.s.Coins != wantWallet || g.preview.s.BagQty(item) != wantBag || count != 1 || g.townShop.review != nil {
				t.Fatal("wrong committed shop state", g.preview.s.Coins, g.preview.s.BagQty(item), count)
			}
		})
	}
}

// The pure quote/selection logic can be verified without a render surface.
func TestMMOTownTradeQuoteRejectsClampAndNeverMutates(t *testing.T) {
	ctx := context.Background()
	f, e := domain.NewFarm(ctx, time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC))
	if e != nil {
		t.Fatal(e)
	}
	s, e := domain.Decode(f)
	if e != nil {
		t.Fatal(e)
	}
	s.Player = r.FarmTownGate().Center()
	before, _ := json.Marshal(s)
	p := r.At(12, 8).Center()
	projection, ok := mmoTownProjection(s, client.TownFrame{Self: protocol.TownPeer{PublicActorID: "self", X: p.X, Y: p.Y}})
	if !ok {
		t.Fatal("projection")
	}
	g := &mmoShell{
		mmoPanels: mmoPanels{townShop: mmoTownShop{open: true, mode: r.TownBuy, venue: "seed-house", items: []r.FarmItem{r.SeedItem(r.CropWheat)}, quantity: 1}},
	}
	q, ok := g.townShopQuote(projection)
	if !ok || q.Unit != 200 || q.Quantity != 1 {
		t.Fatal(q)
	}
	g.townShop.quantity = q.Limit + 1
	if _, ok = g.townShopQuote(projection); ok {
		t.Fatal("silently clamped quote")
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("quote changed canonical owner")
	}
}
