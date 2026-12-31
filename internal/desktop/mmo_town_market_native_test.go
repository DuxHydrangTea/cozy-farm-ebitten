//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/clientreceipt"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
)

func mmoMarketPosition(t *testing.T, venue string) world.Vec {
	t.Helper()
	for _, v := range rc.Active().Town.Fixtures {
		if v.ID == venue && v.Approach != nil {
			return r.At(v.Approach[0], v.Approach[1]).Center()
		}
	}
	t.Fatal("missing actual venue", venue)
	return world.Vec{}
}
func mmoMarketSync(t *testing.T, f domain.Farm, at time.Time) domain.Farm {
	t.Helper()
	for i := 0; i < 30; i++ {
		step, err := domain.Sync(context.Background(), f, at)
		if err != nil {
			t.Fatal(err)
		}
		f = step.Farm
		if step.RemainingMinutes == 0 {
			return f
		}
	}
	t.Fatal("catchup")
	return f
}
func mmoMarketFixture(t *testing.T, fair bool) (domain.Farm, world.Vec, time.Time) {
	t.Helper()
	epoch := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	f, err := domain.NewFarm(context.Background(), epoch)
	if err != nil {
		t.Fatal(err)
	}
	at := epoch.Add(121 * time.Minute)
	venue := r.PlayerStallVenue
	if fair {
		at = epoch.Add(6*24*time.Hour + 2*time.Hour)
		venue = r.ProduceFairVenue
	}
	f = mmoMarketSync(t, f, at)
	s, err := domain.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	s.Player = r.FarmTownGate().Center()
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 800
	s.Economy.Bag[r.EggItem] = 60
	f.Data, err = json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return f, mmoMarketPosition(t, venue), at
}
func mmoMarketState(t *testing.T, f domain.Farm) *r.State {
	t.Helper()
	s, err := domain.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func mmoMarketReadQuote(t *testing.T, f domain.Farm, pos world.Vec, req r.MarketRequest) (mmoMarketQuote, error) {
	t.Helper()
	s := mmoMarketState(t, f)
	before, _ := json.Marshal(s)
	proj, ok := mmoTownProjection(s, client.TownFrame{Self: protocol.TownPeer{PublicActorID: "actor", X: pos.X, Y: pos.Y}})
	if !ok {
		t.Fatal("actual pose projection")
	}
	q, e := marketQuoteNative(proj, req)
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("quote allocated/mutated durable market state")
	}
	return q, e
}
func mmoMarketApply(t *testing.T, f domain.Farm, pos world.Vec, req r.MarketRequest) (domain.Farm, mmoMarketQuote, domain.Result) {
	t.Helper()
	q, e := mmoMarketReadQuote(t, f, pos, req)
	if e != nil {
		t.Fatal(req, e)
	}
	cmd, e := client.NewNonToolCommand(1, q.command, q.payload)
	if e != nil {
		t.Fatal(e)
	}
	prep, e := domain.PrepareCommand(context.Background(), f.LastSimulatedAt, 1, domain.Command{Type: string(cmd.Type), Payload: cmd.Payload})
	if e != nil {
		t.Fatal(e)
	}
	next, raw, e := prep.MutateTownAt(f, domain.TownCommandPose{Position: pos, Facing: protocol.DirectionUp})
	if e != nil {
		t.Fatalf("server rejected review %+v: %v", req, e)
	}
	if _, e = clientreceipt.Validate(cmd.Type, cmd.Payload, raw); e != nil {
		t.Fatal(e, string(raw))
	}
	var result domain.Result
	if e = json.Unmarshal(raw, &result); e != nil {
		t.Fatal(e)
	}
	s := mmoMarketState(t, next)
	if s.InTown() || s.InInterior() || s.Player != r.FarmTownGate().Center() {
		t.Fatal("town projection persisted")
	}
	return next, q, result
}
func TestMMOTownMarketAllTypedQuoteParity(t *testing.T) {
	f, pos, at := mmoMarketFixture(t, false)
	w := r.ProduceItem(r.CropWheat)
	if _, e := mmoMarketReadQuote(t, f, pos, r.MarketRequest{Action: r.MarketDepositGoods, Slot: 0, Item: w, Quantity: 1001, Percent: 100}); e == nil {
		t.Fatal("silent limit clamp")
	}
	if mmoMarketState(t, f).Economy.PlayerStall != nil {
		t.Fatal("fake state initialized")
	}
	f, q, res := mmoMarketApply(t, f, pos, r.MarketRequest{Action: r.MarketDepositGoods, Slot: 0, Item: w, Quantity: 500, Percent: 100})
	if q.quote.UnitPrice != 6 || q.quote.Quantity != 500 || res.Commerce.Slot.Quantity != 500 {
		t.Fatal(q, res)
	}
	if _, e := mmoMarketReadQuote(t, f, pos, r.MarketRequest{Action: r.MarketWithdrawGoods, Slot: 0, Quantity: 501}); e == nil {
		t.Fatal("withdraw clamped")
	}
	f, q, res = mmoMarketApply(t, f, pos, r.MarketRequest{Action: r.MarketWithdrawGoods, Slot: 0, Quantity: 50})
	if q.slot.Item != w || q.quote.Quantity != 50 || res.Commerce.Slot.Quantity != 450 {
		t.Fatal(res)
	}
	f, q, res = mmoMarketApply(t, f, pos, r.MarketRequest{Action: r.MarketRepriceStall, Slot: 0, Percent: 110})
	if q.slot.UnitPrice != 6 || q.quote.UnitPrice != 7 || res.Commerce.Slot.UnitPrice != 7 {
		t.Fatal(res)
	}
	f, _, res = mmoMarketApply(t, f, pos, r.MarketRequest{Action: r.MarketOpenStall})
	if res.Commerce.StallOpen == nil || !*res.Commerce.StallOpen {
		t.Fatal(res)
	}
	if _, e := mmoMarketReadQuote(t, f, pos, r.MarketRequest{Action: r.MarketDepositGoods, Slot: 0, Item: w, Quantity: 1, Percent: 100}); e == nil {
		t.Fatal("deposit during opening")
	}
	f, _, res = mmoMarketApply(t, f, pos, r.MarketRequest{Action: r.MarketCloseStall})
	if res.Commerce.StallOpen == nil || *res.Commerce.StallOpen {
		t.Fatal(res)
	}
	f, _, _ = mmoMarketApply(t, f, pos, r.MarketRequest{Action: r.MarketOpenStall})
	f = mmoMarketSync(t, f, at.Add(8*time.Hour))
	s := mmoMarketState(t, f)
	if s.PlayerMarketView().UnclaimedCoins <= 0 {
		t.Fatal("no deterministic sales")
	}
	s.Coins = s.CoinBalanceLimit() - 1
	f.Data, _ = json.Marshal(s)
	f, q, res = mmoMarketApply(t, f, pos, r.MarketRequest{Action: r.MarketCollectCoins})
	if q.quote.Quantity != 1 || q.unclaimed <= 1 || res.Commerce.CoinDelta != 1 || *res.Commerce.UnclaimedCoins != q.unclaimed-1 {
		t.Fatal("partial collect not disclosed", q, res)
	}
	if _, e := mmoMarketReadQuote(t, f, pos, r.MarketRequest{Action: r.MarketCollectCoins}); e == nil {
		t.Fatal("wallet cap")
	}
}
func TestMMOTownFairAllTypedQuoteParity(t *testing.T) {
	f, pos, at := mmoMarketFixture(t, true)
	w := r.ProduceItem(r.CropWheat)
	if mmoMarketState(t, f).Economy.ProduceFair != nil {
		t.Fatal("fixture fair initialized")
	}
	if _, e := mmoMarketReadQuote(t, f, pos, r.MarketRequest{Action: r.MarketReserveEntry, Item: w, Day: 14}); e == nil {
		t.Fatal("wrong day")
	}
	if q, e := mmoMarketReadQuote(t, f, pos, r.MarketRequest{Action: r.MarketSpecialOrder, Day: 7}); e != nil || q.quote.Economy.Transaction.CoinDelta != 2000 {
		t.Fatal("first order", q, e)
	}
	f, q, res := mmoMarketApply(t, f, pos, r.MarketRequest{Action: r.MarketReserveEntry, Item: w, Day: 7})
	if q.quote.Quantity != 100 || res.Quantity != 100 {
		t.Fatal(res)
	}
	if _, e := mmoMarketReadQuote(t, f, pos, r.MarketRequest{Action: r.MarketReserveEntry, Item: r.ProduceItem(r.CropCorn), Day: 7}); e == nil {
		t.Fatal("duplicate group")
	}
	f, q, res = mmoMarketApply(t, f, pos, r.MarketRequest{Action: r.MarketReserveEntry, Item: r.EggItem, Day: 7})
	if q.quote.Quantity != 10 || res.Quantity != 10 {
		t.Fatal(res)
	}
	f, _, res = mmoMarketApply(t, f, pos, r.MarketRequest{Action: r.MarketSpecialOrder, Day: 7})
	if res.Commerce.CoinDelta != 2000 || *res.Commerce.FairScore != 4 {
		t.Fatal(res)
	}
	f, _, res = mmoMarketApply(t, f, pos, r.MarketRequest{Action: r.MarketClaimReward, Day: 7, Threshold: 2})
	if res.Commerce.CoinDelta != 1000 {
		t.Fatal(res)
	}
	f, _, res = mmoMarketApply(t, f, pos, r.MarketRequest{Action: r.MarketClaimReward, Day: 7, Threshold: 4})
	if res.Commerce.BuildStock == nil || res.Commerce.BuildStock.Delta != 1 || res.Commerce.BuildStock.Kind != int(r.Bench) {
		t.Fatal(res)
	}
	if _, e := mmoMarketReadQuote(t, f, pos, r.MarketRequest{Action: r.MarketClaimReward, Day: 7, Threshold: 4}); e == nil {
		t.Fatal("duplicate reward")
	}
	if _, e := mmoMarketReadQuote(t, f, pos, r.MarketRequest{Action: r.MarketReturnEntry, Day: 7, Slot: 0}); e == nil {
		t.Fatal("early return")
	}
	s := mmoMarketState(t, f)
	s.Economy.Bag = map[r.FarmItem]int{r.RationItem: s.ItemStackLimit(r.RationItem) * r.BagSlots}
	f.Data, _ = json.Marshal(s)
	f = mmoMarketSync(t, f, at.Add(8*time.Hour))
	if _, e := mmoMarketReadQuote(t, f, pos, r.MarketRequest{Action: r.MarketReturnEntry, Day: 7, Slot: 0}); e == nil {
		t.Fatal("full bag return")
	}
	s = mmoMarketState(t, f)
	s.Economy.Bag = map[r.FarmItem]int{}
	f.Data, _ = json.Marshal(s)
	f, q, res = mmoMarketApply(t, f, pos, r.MarketRequest{Action: r.MarketReturnEntry, Day: 7, Slot: 0})
	if q.entry.Item != w || q.quote.Quantity != 100 || res.Quantity != 100 {
		t.Fatal(res)
	}
	if _, e := mmoMarketReadQuote(t, f, pos, r.MarketRequest{Action: r.MarketReturnEntry, Day: 7, Slot: 0}); e == nil {
		t.Fatal("duplicate return")
	}
	if _, e := mmoMarketReadQuote(t, f, r.TownExit().Center(), r.MarketRequest{Action: r.MarketReturnEntry, Day: 7, Slot: 1}); e == nil {
		t.Fatal("remote venue")
	}
}

// Native shell with actual TCP/WS transport and real domain mutation,
// synthetic owned repository/auth/pose fixture only (no PG or physical input).
func TestMMOTownMarketNativeActualMockWire(t *testing.T) {
	for _, fair := range []bool{false, true} {
		t.Run(fmt.Sprint("fair=", fair), func(t *testing.T) { mmoMarketWireCase(t, fair) })
	}
}
func mmoMarketWireCase(t *testing.T, fair bool) {
	ctx := context.Background()
	f, pos, at := mmoMarketFixture(t, fair)
	kind := protocol.CommandMarketDeposit
	if fair {
		kind = protocol.CommandFairEntry
	}
	a := client.Auth{AccessToken: shopQAToken(1), RefreshToken: shopQAToken(2), AccessExpiresAt: at.Add(time.Hour), RefreshExpiresAt: at.Add(2 * time.Hour), Account: protocol.Account{ID: "account", Username: "shop_qa"}, FarmID: "farm"}
	pr := protocol.MeResponse{Account: a.Account, FarmID: a.FarmID, AppearanceID: "default"}
	join := protocol.JoinResponse{ChannelID: "town-001", PublicActorID: "10000000-0000-4000-8000-000000000001"}
	const gen uint64 = 9007199254740999
	var mu sync.Mutex
	var rev int64
	reads, posts := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer "+a.AccessToken {
			w.WriteHeader(401)
			return
		}
		switch req.URL.Path {
		case protocol.RouteTownWS:
			c, e := websocket.Accept(w, req, &websocket.AcceptOptions{Subprotocols: []string{protocol.FishingTownSubprotocol}})
			if e != nil {
				return
			}
			defer c.CloseNow()
			life, stop := context.WithTimeout(req.Context(), 8*time.Second)
			defer stop()
			send := func(v any) bool { raw, _ := json.Marshal(v); return c.Write(life, websocket.MessageText, raw) == nil }
			if !send(map[string]any{"type": "town_fishing_lease", "generation": gen}) {
				return
			}
			ticker := time.NewTicker(30 * time.Millisecond)
			defer ticker.Stop()
			for i := uint64(1); ; i++ {
				if !send(protocol.TownSnapshot{Type: "snapshot", ChannelID: join.ChannelID, Sequence: i, ServerTick: i, Peers: []protocol.TownPeer{{PublicActorID: join.PublicActorID, DisplayName: "shop_qa", X: pos.X, Y: pos.Y, Facing: protocol.DirectionUp, Motion: protocol.MotionIdle, AppearanceKey: "default"}}}) {
					return
				}
				select {
				case <-life.Done():
					return
				case <-ticker.C:
				}
			}
		case protocol.RouteMe:
			json.NewEncoder(w).Encode(pr)
		case protocol.RouteFarm:
			mu.Lock()
			defer mu.Unlock()
			reads++
			json.NewEncoder(w).Encode(protocol.FarmResponse{ModeCommandsBound: true, FarmID: a.FarmID, SchemaVersion: 12, Revision: rev, ServerTime: f.LastSimulatedAt, LastSimulatedAt: f.LastSimulatedAt, Snapshot: f.Data})
		case protocol.RouteFarmCommands:
			mu.Lock()
			defer mu.Unlock()
			q, e := protocol.DecodeCommand(req.Body)
			if e != nil || q.Type != kind || q.ExpectedRevision != rev || req.Header.Get(protocol.TownGenerationHeader) != strconv.FormatUint(gen, 10) {
				t.Error("wrong fresh command", e, q.Type)
				w.WriteHeader(400)
				return
			}
			if fair {
				var payload protocol.FairEntryPayload
				if json.Unmarshal(q.Payload, &payload) != nil || payload.ItemID != int(r.ProduceItem(r.CropWheat)) {
					t.Error("fair payload", payload)
					w.WriteHeader(400)
					return
				}
			} else {
				var payload protocol.MarketDepositPayload
				if json.Unmarshal(q.Payload, &payload) != nil || payload.Slot != 1 || payload.Quantity != 100 || payload.Percent != 110 {
					t.Error("stall payload", payload)
					w.WriteHeader(400)
					return
				}
			}
			prep, e := domain.PrepareCommand(ctx, f.LastSimulatedAt, rev, domain.Command{Type: string(q.Type), Payload: q.Payload})
			if e != nil {
				t.Error(e)
				w.WriteHeader(400)
				return
			}
			next, result, e := prep.MutateTownAt(f, domain.TownCommandPose{Position: pos, Facing: protocol.DirectionUp})
			if e != nil {
				t.Error(e)
				w.WriteHeader(400)
				return
			}
			f = next
			rev++
			posts++
			json.NewEncoder(w).Encode(protocol.CommandResponse{Revision: rev, ServerTime: f.LastSimulatedAt, Result: result})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	api, e := client.New(srv.URL)
	if e != nil {
		t.Fatal(e)
	}
	_, loaded, e := client.Fetch(ctx, api, a)
	if e != nil {
		t.Fatal(e)
	}
	state, e := decodeMMOFarm(loaded.Farm)
	if e != nil {
		t.Fatal(e)
	}
	conn, e := api.DialTownFishing(ctx, a.AccessToken, join)
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Close()
	first, e := conn.Read(ctx)
	if e != nil {
		t.Fatal(e)
	}
	g := &mmoShell{
		mmoSession:          mmoSession{auth: a},
		mmoWorldView:        mmoWorldView{loaded: loaded, preview: &riverGame{s: state}, hasRevision: true},
		mmoNetwork:          mmoNetwork{api: api},
		mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true}},
	}
	g.cachedPreview = g.preview
	g.town = mmoTownRuntime{mode: "town", joined: join, conn: conn, frame: first, hasFrame: true, panel: newRiverMMOTown(100, 100, nil), pump: &mmoTownDirectionPump{desired: protocol.DirectionStop, changed: make(chan struct{}, 1)}}
	if !g.openMMOTownMarket() || g.pending == nil {
		t.Fatal("open must trigger owned GET")
	}
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for g.pending != nil && time.Now().Before(deadline) {
			g.poll()
			time.Sleep(time.Millisecond)
		}
		if g.pending != nil {
			t.Fatal("pending timeout")
		}
	}
	wait()
	if !g.townMarket.open || g.townMarket.readAt.IsZero() {
		t.Fatal("read not installed", g.notice, g.townMarket.message)
	}
	req := r.MarketRequest{Action: r.MarketDepositGoods, Slot: 1, Item: r.ProduceItem(r.CropWheat), Quantity: 100, Percent: 110}
	if fair {
		req = r.MarketRequest{Action: r.MarketReserveEntry, Day: 7, Item: req.Item}
	}
	g.marketReview(req)
	if g.townMarket.review != nil {
		t.Fatal("no fresh stopped frame")
	}
	second, e := conn.Read(ctx)
	if e != nil {
		t.Fatal(e)
	}
	g.town.frame = second
	g.marketReview(req)
	if g.townMarket.review == nil {
		t.Fatal("review denied", g.townMarket.message)
	}
	original := g.preview.s
	before, _ := json.Marshal(original)
	g.loaded.Farm.Revision++
	g.confirmMMOMarket()
	if g.pending != nil || g.townMarket.review != nil {
		t.Fatal("stale quote submitted")
	}
	g.loaded.Farm.Revision--
	g.marketReview(req)
	if g.townMarket.review == nil {
		t.Fatal("re-review")
	}
	g.confirmMMOMarket()
	if g.pending == nil {
		t.Fatal("send", g.notice, g.townMarket.message)
	}
	g.confirmMMOMarket()
	after, _ := json.Marshal(original)
	if !bytes.Equal(before, after) {
		t.Fatal("optimistic mutation")
	}
	wait()
	if g.preview == nil || g.loaded.Farm.Revision != 1 || g.preview.s.BagQty(req.Item) != 700 {
		t.Fatal("committed result mismatch", g.notice)
	}
	if fair {
		x := g.preview.s.FairMarketView().Instance(7)
		if len(x.Entries) != 1 || x.Entries[0].Item != req.Item || x.Score() != 1 {
			t.Fatal("fair committed state")
		}
	} else if g.preview.s.PlayerMarketView().Slots[1].Quantity != 100 {
		t.Fatal("stall committed state")
	}
	// A stale clock cannot mint a new review or a second command.
	g.townMarket.readAt = time.Now().Add(-16 * time.Second)
	g.marketReview(req)
	if g.townMarket.review != nil || g.pending != nil {
		t.Fatal("stale observed clock permitted review")
	}
	mu.Lock()
	defer mu.Unlock()
	if posts != 1 || reads < 3 {
		t.Fatal(fmt.Sprintf("post/read %d/%d", posts, reads))
	}
}

func TestMMOTownMarketFirstOpenAndFairFirstOrder(t *testing.T) {
	f, pos, _ := mmoMarketFixture(t, false)
	f, _, res := mmoMarketApply(t, f, pos, r.MarketRequest{Action: r.MarketOpenStall})
	if res.Commerce.StallOpen == nil || !*res.Commerce.StallOpen || mmoMarketState(t, f).Economy.PlayerStall == nil {
		t.Fatal("first open")
	}
	f, pos, _ = mmoMarketFixture(t, true)
	f, q, res := mmoMarketApply(t, f, pos, r.MarketRequest{Action: r.MarketSpecialOrder, Day: 7})
	if q.quote.Economy.Transaction.CoinDelta != 2000 || res.Commerce.CoinDelta != 2000 || mmoMarketState(t, f).FairMarketView().Instance(7).Score() != 2 {
		t.Fatal("first special order")
	}
}
