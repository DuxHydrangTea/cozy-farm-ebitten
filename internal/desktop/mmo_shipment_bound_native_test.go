//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
)

// Test-only real WS transport with a controllable ACK gate. Fresh monotonic
// server frames continue while a real Stop retry waits for acknowledgment,
// which distinguishes a harmless in-flight retry from changed feet.
func serveShipmentACKWitness(w http.ResponseWriter, req *http.Request, from, to world.Vec, revision int64, hold, changed *atomic.Bool, seen *atomic.Uint64, ceilings ...*atomic.Uint64) {
	var ceiling *atomic.Uint64
	if len(ceilings) != 0 {
		ceiling = ceilings[0]
	}
	c, err := websocket.Accept(w, req, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx, cancel := context.WithCancel(req.Context())
	defer cancel()
	go func() {
		for {
			kind, raw, e := c.Read(ctx)
			if e != nil || kind != websocket.MessageText {
				cancel()
				return
			}
			move, e := protocol.DecodeMove(raw)
			if e != nil {
				cancel()
				return
			}
			seen.Store(move.Seq)
		}
	}()
	p := client.FarmPose{Type: "farm_pose", Generation: 7, Revision: revision, ServerTick: 1, X: from.X, Y: from.Y, Facing: protocol.DirectionDown}
	write := func() bool { b, _ := json.Marshal(p); return c.Write(ctx, websocket.MessageText, b) == nil }
	if !write() {
		return
	}
	tick := time.NewTicker(35 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			p.ServerTick++
			if !hold.Load() {
				p.AckSeq = seen.Load()
			} else if ceiling != nil {
				if cap := ceiling.Load(); cap > p.AckSeq {
					p.AckSeq = min(cap, seen.Load())
				}
			}
			if changed.Load() {
				p.X, p.Y = to.X, to.Y
			} else {
				p.X, p.Y = from.X, from.Y
			}
			if !write() {
				return
			}
		}
	}
}

func TestMMOShipmentBoundActualStoppedQuoteAndTownNeutral(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	farm := mmoTestSnapshot(t)
	farm.ModeCommandsBound = true
	s, err := decodeMMOFarm(farm)
	if err != nil {
		t.Fatal(err)
	}
	item := r.ProduceItem(r.CropWheat)
	s.Economy.Bag[item] = 100
	s.Player = r.FarmTownGate().Center()
	if !s.NearTravel() || !s.Fits(s.Player) {
		t.Fatal("real gate fixture")
	}
	from, to := s.Player, mapWitnessPose(t, s)
	farm.Snapshot, _ = json.Marshal(s)
	profile := client.Profile{Account: m.a.Account, FarmID: m.a.FarmID, AppearanceID: "default"}
	var hold, changed atomic.Bool
	var ceiling, seen atomic.Uint64
	var mu sync.Mutex
	var requests []protocol.CommandRequest
	fullReads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.Header.Get("Authorization") != "Bearer "+m.a.AccessToken {
			w.WriteHeader(401)
			return
		}
		switch req.URL.Path {
		case protocol.RouteFarmWS:
			serveShipmentACKWitness(w, req, from, to, 1, &hold, &changed, &seen, &ceiling)
		case protocol.RouteMe:
			json.NewEncoder(w).Encode(profile)
		case protocol.RouteFarm:
			mu.Lock()
			defer mu.Unlock()
			fullReads++
			json.NewEncoder(w).Encode(farm)
		case protocol.RouteFarmCommands:
			mu.Lock()
			defer mu.Unlock()
			var q protocol.CommandRequest
			if json.NewDecoder(req.Body).Decode(&q) != nil || req.Header.Get(protocol.FarmGenerationHeader) != "7" || q.ExpectedRevision != farm.Revision || fullReads < 1 {
				w.WriteHeader(400)
				return
			}
			requests = append(requests, q)
			next, res, e := domain.Execute(req.Context(), domain.Farm{SchemaVersion: 12, LastSimulatedAt: farm.LastSimulatedAt, Data: farm.Snapshot}, farm.ServerTime, domain.Command{Type: string(q.Type), Payload: q.Payload})
			if e != nil {
				w.WriteHeader(500)
				return
			}
			farm.Snapshot = next.Data
			farm.Revision++
			raw, _ := json.Marshal(res)
			json.NewEncoder(w).Encode(protocol.CommandResponse{Revision: farm.Revision, ServerTime: farm.ServerTime, Result: raw})
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	api, e := client.New(server.URL)
	if e != nil {
		t.Fatal(e)
	}
	g.api = api
	g.loaded = client.Loaded{Profile: profile, Farm: farm}
	g.preview.s = s
	g.movement.enabled = true
	socket, e := api.OpenFarmSocket(context.Background(), g.auth)
	if e != nil {
		t.Fatal(e)
	}
	defer socket.Close()
	g.movement.socket = socket
	p, ok := socket.LatestPose()
	if !ok {
		t.Fatal("no live pose")
	}
	g.acceptFarmPose(p)
	wait := func(label string, fn func() bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if p, ok := socket.LatestPose(); ok {
				g.acceptFarmPose(p)
			}
			if fn() {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal(label, g.notice)
	}
	wait("fresh stop", func() bool { return g.canJoinTownPhysical(protocol.DirectionStop) })
	// Even when the real wire sent/acked Stop, prior modal and physical
	// movement admission must be independently neutral.
	if g.canJoinTownPhysical(protocol.DirectionRight) {
		t.Fatal("held movement admitted town")
	}
	g.farmNeutral = true
	if g.canJoinTownPhysical(protocol.DirectionStop) {
		t.Fatal("modal neutral latch admitted town")
	}
	g.farmNeutral = false
	g.inputFocusBlocked = true
	if g.canJoinTownPhysical(protocol.DirectionStop) {
		t.Fatal("focus blocked town admission")
	}
	g.inputFocusBlocked = false
	if !g.canJoinTownPhysical(protocol.DirectionStop) {
		wait("neutral town", func() bool { return g.canJoinTownPhysical(protocol.DirectionStop) })
	}
	g.openMMOShipping()
	g.shipping.item = item
	g.shipping.count = 40
	arm := func() {
		t.Helper()
		wait("arm exact shipment", func() bool { g.armMMOShipment(); return g.shipping.armed && g.shipping.review != nil })
	}
	arm()
	// Same owner/revision snapshot pointer replacement also invalidates the
	// visible review. No reauthorization from a new server read.
	copyState, e := decodeMMOFarm(farm)
	if e != nil {
		t.Fatal(e)
	}
	if !g.installMMOSnapshot(g.loaded, copyState) || g.shipping.armed || g.shipping.review != nil {
		t.Fatal("same-revision new snapshot review survived")
	}
	g.confirmMMOShipment()
	if g.pending != nil {
		t.Fatal("unarmed submitted")
	}
	arm()
	// Exact quantity/price/bag quote is checked as well as pointer identity.
	g.shipping.count = 41
	g.confirmMMOShipment()
	if g.shipping.armed || g.pending != nil {
		t.Fatal("modified quantity consent reused")
	}
	g.shipping.count = 40
	arm()
	createStopRetryACKGap(t, socket, &hold, &ceiling, &seen)
	wait("in-flight Stop retry", func() bool {
		_, _, stopped := socket.StoppedWitness()
		return !stopped && g.validMMOShipmentReview()
	})
	g.confirmMMOShipment()
	if g.pending != nil || !g.shipping.armed || g.shipping.review == nil {
		t.Fatal("heartbeat sent or destroyed immutable consent")
	}
	hold.Store(false)
	wait("ack returned", func() bool { _, _, ok := socket.StoppedWitness(); return ok })
	if !g.validMMOShipmentReview() {
		t.Fatal("harmless stop lost review")
	}
	// Current wire feet changed without revision: stale review cannot send.
	changed.Store(true)
	wait("new live feet", func() bool { pose, ok := socket.LatestPose(); return ok && pose.X == to.X && pose.Y == to.Y })
	g.confirmMMOShipment()
	if g.pending != nil || g.shipping.armed || g.shipping.review != nil {
		t.Fatal("changed feet reused consent")
	}
	changed.Store(false)
	wait("original fresh feet", func() bool { p, _, ok := socket.StoppedWitness(); return ok && p.X == from.X && p.Y == from.Y })
	arm()
	before, _ := json.Marshal(g.preview.s)
	g.confirmMMOShipment()
	if g.pending == nil || g.shipping.armed || g.shipping.review != nil {
		t.Fatal("fresh reviewed command not dispatched")
	}
	if raw, _ := json.Marshal(g.preview.s); !bytes.Equal(before, raw) {
		t.Fatal("optimistic shipment")
	}
	pollCommandQA(t, g)
	if g.commands.retry != nil || g.preview == nil || g.loaded.Farm.Revision != 2 || g.preview.s.BagQty(item) != 60 || g.preview.s.ShipQty(item) != 40 {
		t.Fatalf("authoritative shipment not installed: %s", g.notice)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 1 || fullReads < 2 || requests[0].Type != protocol.CommandShip {
		t.Fatal("unexpected command count or no preflight/read")
	}
	var payload protocol.ItemQuantityPayload
	if json.Unmarshal(requests[0].Payload, &payload) != nil || payload.ItemID != int(item) || payload.Quantity != 40 {
		t.Fatal("wrong exact reviewed payload")
	}
}

func TestMMOFarmModalCloseRequiresPhysicalNeutral(t *testing.T) {
	for _, tc := range []struct {
		name  string
		open  func(*mmoShell)
		close func(*mmoShell)
	}{
		{"F2", func(g *mmoShell) { g.shipping.open = true }, func(g *mmoShell) { g.closeMMOShipping() }},
		{"productive", func(g *mmoShell) { g.productive.open = true }, func(g *mmoShell) { g.closeMMOProductive() }},
		{"B", func(g *mmoShell) { g.building.open = true }, func(g *mmoShell) { g.closeMMOBuild() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, _, _ := makeMMOCommandQA(t)
			g.movement.enabled = true
			tc.open(g)
			tc.close(g)
			if !g.farmNeutral {
				t.Fatal("modal close did not latch physical neutral")
			}
			g.farmNeutral = false
			tc.close(g)
			if g.farmNeutral {
				t.Fatal("closed panel relatched neutral")
			}
			g.movement.enabled = false
			tc.open(g)
			tc.close(g)
			if g.farmNeutral {
				t.Fatal("legacy diagnostic changed")
			}
		})
	}
}

func TestMMOFishingFocusLossPrePollRetainsIntent(t *testing.T) {
	g, _, _ := makeMMOCommandQA(t)
	owner := g.commandOwner()
	cancel := &atomic.Bool{}
	g.fishing.open = true
	g.fishing.cancelFresh = cancel
	intent := mmoFishingIntent{start: &protocol.FishingStartRequest{RequestID: "11111111-1111-4111-8111-111111111111", ExpectedRevision: 1, Mode: "standard"}}
	g.fishingRecovery = map[mmoCommandOwner]mmoFishingIntent{owner: intent}
	// Even if global focus was already blocked, a newly pending fishing
	// result must observe the flag before the shell polls asynchronous work.
	g.inputFocusBlocked = true
	if g.mmoFocusInput(false, false, false) || !cancel.Load() || !g.fishing.closeRequested {
		t.Fatal("fresh preflight not canceled before poll")
	}
	got, ok := g.fishingRecovery[owner]
	if !ok || got.start == nil || *got.start != *intent.start {
		t.Fatal("retained exact intent lost")
	}
}
