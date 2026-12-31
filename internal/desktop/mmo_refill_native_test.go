//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMORefillTargetReadOnly(t *testing.T) {
	g, _, _ := makeMMOCommandQA(t)
	s := g.preview.s
	s.Can = 1
	before, _ := json.Marshal(s)
	var well r.Cell
	for _, o := range s.Objects {
		if o.Kind == r.Well {
			well = o.Door()
			break
		}
	}
	target, ok := mmoRefillTarget(mmoFarmActionView{state: s, position: well.Center()})
	if !ok || target != well {
		t.Fatalf("valid well target: %v %v", target, ok)
	}
	foundWater := false
	for row := 0; row < r.Rows && !foundWater; row++ {
		for col := 0; col < r.Cols; col++ {
			land := r.At(row, col)
			if r.Land(land) == r.Water || !s.Fits(land.Center()) {
				continue
			}
			target, ok := mmoRefillTarget(mmoFarmActionView{state: s, position: land.Center()})
			if ok && r.Land(target) == r.Water {
				if world.Dist2(land.Center(), target.Center()) > 76*76 {
					t.Fatal("remote water target")
				}
				foundWater = true
				break
			}
		}
	}
	if !foundWater {
		t.Fatal("fixture lacks reachable shore")
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("read projection mutated snapshot")
	}
	s.Can = s.Capacity()
	if _, ok := mmoRefillTarget(mmoFarmActionView{state: s, position: well.Center()}); ok {
		t.Fatal("full can actionable")
	}
	if g.requestMMORefill() || g.pending != nil {
		t.Fatal("no lease fallback")
	}
}

// Actual local TCP HTTP/WS + canonical domain.Execute. The synthetic server
// fixture emulates the owned durable transaction/revision, not Postgres or
// production auth. No asset pack, real save or graphics window.
func TestMMORefillTCPDomain(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	farm := mmoTestSnapshot(t)
	farm.ModeCommandsBound = true
	s, err := decodeMMOFarm(farm)
	if err != nil {
		t.Fatal(err)
	}
	s.Can = 1
	for _, o := range s.Objects {
		if o.Kind == r.Well {
			s.Player = o.Door().Center()
			break
		}
	}
	farm.Snapshot, _ = json.Marshal(s)
	before := bytes.Clone(farm.Snapshot)
	poseState := s
	stop := make(chan struct{})
	var mu sync.Mutex
	var requests []protocol.CommandRequest
	rejectFirst := true
	var receipt protocol.CommandResponse
	profile := client.Profile{Account: m.a.Account, FarmID: m.a.FarmID, AppearanceID: "default"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.Header.Get("Authorization") != "Bearer "+m.a.AccessToken {
			w.WriteHeader(401)
			return
		}
		switch req.URL.Path {
		case protocol.RouteFarmWS:
			serveMovementWitness(w, req, poseState, 1, stop)
		case protocol.RouteMe:
			json.NewEncoder(w).Encode(profile)
		case protocol.RouteFarm:
			mu.Lock()
			defer mu.Unlock()
			json.NewEncoder(w).Encode(farm)
		case protocol.RouteFarmCommands:
			mu.Lock()
			defer mu.Unlock()
			var q protocol.CommandRequest
			if json.NewDecoder(req.Body).Decode(&q) != nil {
				w.WriteHeader(400)
				return
			}
			requests = append(requests, q)
			if rejectFirst {
				if req.Header.Get(protocol.FarmGenerationHeader) != "7" {
					w.WriteHeader(403)
					return
				}
				// Commit on server, lose response. Replay must reuse the same
				// UUID and exact payload; no optimistic local refill.
				next, res, e := domain.Execute(req.Context(), domain.Farm{SchemaVersion: 12, LastSimulatedAt: farm.LastSimulatedAt, Data: farm.Snapshot}, farm.ServerTime, domain.Command{Type: string(q.Type), Payload: q.Payload})
				if e != nil || q.ExpectedRevision != farm.Revision {
					w.WriteHeader(500)
					return
				}
				farm.Snapshot = next.Data
				farm.Revision++
				raw, _ := json.Marshal(res)
				receipt = protocol.CommandResponse{Revision: farm.Revision, ServerTime: farm.ServerTime, Result: raw}
				rejectFirst = false
				w.WriteHeader(503)
				return
			}
			if req.Header.Get(protocol.FarmGenerationHeader) != "" || q.RequestID != requests[0].RequestID || !bytes.Equal(q.Payload, requests[0].Payload) || q.ExpectedRevision != requests[0].ExpectedRevision {
				w.WriteHeader(500)
				return
			}
			json.NewEncoder(w).Encode(receipt)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	defer close(stop)
	api, err := client.New(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	g.api = api
	g.loaded = client.Loaded{Profile: profile, Farm: farm}
	g.preview.s = s
	g.movement.enabled = true
	socket, err := api.OpenFarmSocket(context.Background(), g.auth)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	g.movement.socket = socket
	p, ok := socket.LatestPose()
	if !ok {
		t.Fatal("no live pose")
	}
	g.acceptFarmPose(p)
	deadline := time.Now().Add(time.Second)
	var view mmoFarmActionView
	for {
		view, ok = g.plainFarmView()
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fresh stopped view unavailable")
		}
		time.Sleep(time.Millisecond)
	}
	// A locally requested movement invalidates the stopped witness before
	// a server frame has changed. Merely pressing Stop again is not a
	// substitute for the real wire acknowledgment if movement was sent.
	if !socket.SetDirection(protocol.DirectionUp) {
		t.Fatal("move intent unavailable")
	}
	if _, ok := g.plainFarmView(); ok || g.requestMMORefill() {
		t.Fatal("unacknowledged movement allowed plain action")
	}
	if !socket.SetDirection(protocol.DirectionStop) {
		t.Fatal("stop intent unavailable")
	}
	deadline = time.Now().Add(time.Second)
	for {
		view, ok = g.plainFarmView()
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("stop not acknowledged")
		}
		time.Sleep(time.Millisecond)
	}
	g.town.mode = "town"
	if _, ok := g.plainFarmView(); ok {
		t.Fatal("town stale farm view actionable")
	}
	g.town.mode = ""
	g.inputFocusBlocked = true
	if g.sendPlainFarmAction(view, protocol.CommandRefill, protocol.TilePayload{Row: 1, Col: 1}) {
		t.Fatal("unfocused submit")
	}
	g.inputFocusBlocked = false
	g.lastRevision++
	if _, ok := g.plainFarmView(); ok {
		t.Fatal("stale revision considered live")
	}
	g.lastRevision--
	if !g.requestMMORefill() {
		t.Fatal("refill not submitted", g.notice)
	}
	if raw, _ := json.Marshal(g.preview.s); !bytes.Equal(raw, before) {
		t.Fatal("optimistic mutation")
	}
	pollCommandQA(t, g)
	if g.commands.retry == nil || g.preview.s.Can != 1 {
		t.Fatal("uncertain result did not retain old view")
	}
	if g.requestMMORefill() {
		t.Fatal("new command while pending")
	}
	q := *g.commands.retry
	g.sendFarmCommand(q)
	pollCommandQA(t, g)
	if g.commands.retry != nil || g.preview == nil || g.preview.s.Can != g.preview.s.Capacity() || g.loaded.Farm.Revision != 2 || g.acknowledgedFloor[g.commandOwner()] != 2 {
		t.Fatalf("receipt reconciliation failed: %s", g.notice)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 2 || requests[0].Type != protocol.CommandRefill || requests[0].RequestID != requests[1].RequestID {
		t.Fatal("wrong command/replay")
	}
	if !farm.LastSimulatedAt.Equal(m.farm.LastSimulatedAt) || g.preview.s.Minutes != s.Minutes {
		t.Fatal("refill advanced time")
	}
}

func TestMMORefillReceiptTankWitness(t *testing.T) {
	for _, tc := range []struct {
		name         string
		qty          int
		revision     int64
		tank         int
		wantMismatch bool
	}{
		{"matching", 19, 2, 20, false},
		{"wrong delta", 18, 2, 20, true},
		{"same revision stale tank", 19, 2, 1, true},
		{"newer read may differ", 19, 3, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, _, _ := makeMMOCommandQA(t)
			owner := g.commandOwner()
			s := g.preview.s
			cap := s.Capacity()
			if cap != 20 {
				t.Fatalf("fixture capacity %d", cap)
			}
			s.Can = tc.tank
			q, err := client.NewNonToolCommand(1, protocol.CommandRefill, protocol.TilePayload{Row: 1, Col: 1})
			if err != nil {
				t.Fatal(err)
			}
			g.refillWitnesses = map[mmoCommandOwner]mmoRefillWitness{owner: {requestID: q.RequestID, before: 1, capacity: cap}}
			raw, _ := json.Marshal(map[string]int{"affected": 1, "quantity": tc.qty})
			receipt := protocol.CommandResponse{Revision: 2, Result: raw}
			out := client.CommandOutcome{Receipt: &receipt, Loaded: client.Loaded{Farm: client.Farm{Revision: tc.revision}}}
			if mismatch := g.verifyMMORefillResult(owner, &q, &out, s) != nil; mismatch != tc.wantMismatch {
				t.Fatal("wrong witness outcome", mismatch)
			}
			if _, exists := g.refillWitnesses[owner]; exists {
				t.Fatal("terminal witness retained")
			}
			if s.Can != tc.tank {
				t.Fatal("tank synthesized")
			}
			if g.refillAnomalyLocked() != tc.wantMismatch {
				t.Fatal("wrong anomaly lock")
			}
			if tc.wantMismatch {
				a := g.refillAnomalies[owner]
				if a.request.RequestID != q.RequestID || !bytes.Equal(a.request.Payload, q.Payload) || !bytes.Equal(a.receipt.Result, receipt.Result) {
					t.Fatal("anomaly lost exact intent/receipt")
				}
				g.acknowledgedFloor = map[mmoCommandOwner]int64{owner: 2}
				read := client.Loaded{Profile: client.Profile{Account: g.auth.Account, FarmID: owner.farm}, Farm: client.Farm{FarmID: owner.farm, Revision: 2}}
				if g.reconcileMMORefill(read, s) {
					t.Fatal("contradictory same-revision GET unlocked")
				}
				// Explicit newer verified GET can recover without fabricating the old result.
				read.Farm.Revision = 3
				if !g.reconcileMMORefill(read, s) || g.refillAnomalyLocked() || s.Can != tc.tank {
					t.Fatal("newer read recovery failed")
				}
			}
		})
	}
}

// The real desktop completion/reconnect path must not turn a plausible but
// contradictory accepted response into a retry or a success announcement.
func TestMMORefillAnomalyRequiresExplicitVerifiedRead(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	owner := g.commandOwner()
	q, e := client.NewNonToolCommand(1, protocol.CommandRefill, protocol.TilePayload{Row: 1, Col: 1})
	if e != nil {
		t.Fatal(e)
	}
	g.tracker.begin(owner, q, client.ModeFarm, nil)
	g.refillWitnesses = map[mmoCommandOwner]mmoRefillWitness{owner: {requestID: q.RequestID, before: 1, capacity: 20}}
	s, e := decodeMMOFarm(m.farm)
	if e != nil {
		t.Fatal(e)
	}
	s.Can = 20
	m.farm.Snapshot, _ = json.Marshal(s)
	profile := client.Profile{Account: g.auth.Account, FarmID: owner.farm, AppearanceID: "default"}
	receipt := protocol.CommandResponse{Revision: 2, ServerTime: m.farm.ServerTime, Result: json.RawMessage(`{"affected":1,"quantity":18}`)}
	outcome := client.CommandOutcome{Auth: g.auth, Loaded: client.Loaded{Profile: profile, Farm: m.farm}, Receipt: &receipt}
	(mmoCommandResult{owner: owner, command: &outcome, request: &q, state: s}).applyMMO(g, mmoViewWitness{})
	if !g.refillAnomalyLocked() || g.preview != nil || g.acknowledgedFloor[owner] != 2 || g.commands.retry != nil {
		t.Fatalf("not fail closed: %s", g.notice)
	}
	g.sendFarmCommand(q)
	if g.pending != nil {
		t.Fatal("anomalous receipt auto retried")
	}
	g.reconnect()
	pollCommandQA(t, g)
	if !g.refillAnomalyLocked() || g.preview != nil {
		t.Fatal("same-rev contradictory receipt unlocked")
	}
	m.farm.Revision = 3
	g.reconnect()
	pollCommandQA(t, g)
	if g.refillAnomalyLocked() || g.preview == nil || g.loaded.Farm.Revision != 3 || g.preview.s.Can != 20 || len(m.requests) != 0 {
		t.Fatalf("newer authoritative read did not recover: %s", g.notice)
	}
}
