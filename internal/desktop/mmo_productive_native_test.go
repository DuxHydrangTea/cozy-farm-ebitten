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
	"cozyfarm.local/golang/internal/mmo/clientreceipt"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

type mmoProductionFixture struct {
	t *testing.T
	f client.Farm
	s *r.State
}

func newMMOProductionFixture(t *testing.T) *mmoProductionFixture {
	f := mmoTestSnapshot(t)
	s, e := decodeMMOFarm(f)
	if e != nil {
		t.Fatal(e)
	}
	return &mmoProductionFixture{t, f, s}
}
func (f *mmoProductionFixture) raw() []byte {
	b, e := json.Marshal(f.s)
	if e != nil {
		f.t.Fatal(e)
	}
	return b
}
func (f *mmoProductionFixture) view() mmoFarmActionView {
	return mmoFarmActionView{state: f.s, position: f.s.Player}
}
func (f *mmoProductionFixture) domainFarm() domain.Farm {
	return domain.Farm{SchemaVersion: 12, LastSimulatedAt: f.f.LastSimulatedAt, Data: f.raw()}
}
func (f *mmoProductionFixture) install(next domain.Farm, now time.Time) {
	f.f.Snapshot = next.Data
	f.f.LastSimulatedAt = next.LastSimulatedAt
	f.f.ServerTime = now
	s, e := decodeMMOFarm(f.f)
	if e != nil {
		f.t.Fatal(e)
	}
	f.s = s
}
func (f *mmoProductionFixture) run(action protocol.CommandType, payload any) domain.Result {
	f.t.Helper()
	before := f.raw()
	q, e := client.NewNonToolCommand(1, action, payload)
	if e != nil {
		f.t.Fatal(e)
	}
	next, res, e := domain.Execute(context.Background(), f.domainFarm(), f.f.ServerTime, domain.Command{Type: string(q.Type), Payload: q.Payload})
	if e != nil {
		f.t.Fatalf("%s: %v", action, e)
	}
	raw, _ := json.Marshal(res)
	if _, e = clientreceipt.Validate(q.Type, q.Payload, raw); e != nil {
		f.t.Fatal(e)
	}
	if !bytes.Equal(before, f.raw()) {
		f.t.Fatal("local optimistic mutation")
	}
	f.install(next, f.f.ServerTime)
	return res
}
func (f *mmoProductionFixture) quote(target mmoProductiveTarget, action protocol.CommandType, animalID int) mmoProductiveReview {
	f.t.Helper()
	before := f.raw()
	p, reason := mmoProductiveQuote(f.view(), target, action, animalID)
	if reason != "" || !bytes.Equal(before, f.raw()) {
		f.t.Fatalf("read-only %s: %s", action, reason)
	}
	return p
}
func (f *mmoProductionFixture) syncTo(minute int) {
	f.t.Helper()
	for f.s.Minutes < minute {
		step := min(720, minute-f.s.Minutes)
		now := f.f.ServerTime.Add(time.Duration(step) * time.Minute)
		next, e := domain.Sync(context.Background(), f.domainFarm(), now)
		if e != nil || next.RemainingMinutes != 0 {
			f.t.Fatalf("sync: %v", e)
		}
		f.install(next.Farm, now)
	}
}
func TestMMOProductivePenActualTimedLoop(t *testing.T) {
	for _, k := range []r.Kind{r.Coop, r.Barn} {
		t.Run(r.Catalog[k].Name, func(t *testing.T) {
			f := newMMOProductionFixture(t)
			var target mmoProductiveTarget
			for i, o := range f.s.Objects {
				if o.Kind == k {
					f.s.Player = o.Door().Center()
					target, _ = mmoProductiveRef(f.s, i)
					break
				}
			}
			if near, ok := mmoProductiveNear(f.view()); !ok || near != target {
				t.Fatal("real door not detected")
			}
			i := f.s.Index(target.foot)
			feed := f.s.PlanPenFeed(i)
			if feed.ForDawn <= 0 {
				t.Fatal("no feed demand")
			}
			before := f.raw()
			m, ok := mmoProductiveRead(f.view(), target)
			if !ok || m.feed != feed || !bytes.Equal(before, f.raw()) {
				t.Fatal("read model mismatch")
			}
			p := f.quote(target, protocol.CommandPenFeedNext, 0)
			res := f.run(p.action, p.payload)
			if res.Quantity != feed.ForDawn {
				t.Fatal("feed amount")
			}
			i = f.s.Index(target.foot)
			due := f.s.NextPenProductionMinute(i)
			forecast := f.s.NextPenDawn(i)
			f.syncTo(due)
			i = f.s.Index(target.foot)
			want := forecast.Producing * f.s.PenGoodsYield(k)
			if want <= 0 || f.s.PenCollection(i).ProductOnHand != want {
				t.Fatal("no actual timed production")
			}
			p = f.quote(target, protocol.CommandPenCollect, 0)
			res = f.run(p.action, p.payload)
			if res.Quantity != want {
				t.Fatal("actual collection mismatch")
			}
			f.s.Coins = 100000
			p = f.quote(target, protocol.CommandPenBuy, 0)
			res = f.run(p.action, p.payload)
			if res.Pen == nil || res.Pen.PenID == 0 {
				t.Fatal("buy must allocate stable ID")
			}
			if _, reason := mmoProductiveQuote(f.view(), target, protocol.CommandPenFeed, 0); reason == "" {
				t.Fatal("legacy zero wildcard")
			}
			target.id = res.Pen.PenID
			if _, reason := mmoProductiveQuote(f.view(), target, protocol.CommandPenRetire, res.Pen.AnimalID); reason == "" {
				t.Fatal("juvenile retire allowed")
			}
			f.s.Player = r.StarterPosition().Center()
			if _, reason := mmoProductiveQuote(f.view(), target, protocol.CommandPenFeed, 0); reason == "" {
				t.Fatal("remote pen allowed")
			}
		})
	}
}
func TestMMOProductiveHiveActualTimedLoop(t *testing.T) {
	f := newMMOProductionFixture(t)
	f.s.Coins = 100000
	f.run(protocol.CommandHiveBuy, protocol.HiveBuyPayload{})
	found := false
	var place mmoBuildReview
	for dr := -4; dr <= 4 && !found; dr++ {
		for dc := -4; dc <= 4; dc++ {
			cell := r.Locate(f.s.Player).Add(dr, dc)
			var reason string
			place, reason = mmoSpecialReview(f.view(), r.Hive, mmoBuildPlace, cell, nil)
			if reason == "" {
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no hive spot")
	}
	f.run(place.action, place.payload)
	i := f.s.Index(place.object.Foot)
	f.s.Player = f.s.Objects[i].Door().Center()
	target, ok := mmoProductiveRef(f.s, i)
	if !ok || target.id == 0 {
		t.Fatal("missing hive")
	}
	if near, ok := mmoProductiveNear(f.view()); !ok || near != target {
		t.Fatal("real hive door not detected")
	}
	if _, reason := mmoProductiveQuote(f.view(), target, protocol.CommandHiveCollect, 0); reason == "" {
		t.Fatal("empty hive collect preview")
	}
	h, _ := f.s.HiveView(target.id)
	f.syncTo(h.NextReadyMinute)
	p := f.quote(target, protocol.CommandHiveCollect, 0)
	res := f.run(p.action, p.payload)
	if res.Quantity != f.s.HiveProduction(1) {
		t.Fatal("actual hive yield")
	}
	p = f.quote(target, protocol.CommandHiveUpgrade, 0)
	res = f.run(p.action, p.payload)
	if res.Livestock == nil || res.Livestock.Level == nil || *res.Livestock.Level != 2 {
		t.Fatal("upgrade mismatch")
	}
	wrong := target
	wrong.id++
	if _, reason := mmoProductiveQuote(f.view(), wrong, protocol.CommandHiveUpgrade, 0); reason == "" {
		t.Fatal("stale hive id")
	}
}

// Real loopback HTTP and WS through the mode-bound native sender. The test
// server uses the canonical domain for the synthetic owned farm and rejects
// any missing generation header. No production DB or human input claim.
func TestMMOProductiveTCPModeBoundFeed(t *testing.T) {
	f := newMMOProductionFixture(t)
	g, m, _ := makeMMOCommandQA(t)
	farm := f.f
	farm.ModeCommandsBound = true
	var target mmoProductiveTarget
	for i, o := range f.s.Objects {
		if o.Kind == r.Coop {
			f.s.Player = o.Door().Center()
			target, _ = mmoProductiveRef(f.s, i)
			break
		}
	}
	farm.Snapshot = f.raw()
	before := bytes.Clone(farm.Snapshot)
	poseState := f.s
	stop := make(chan struct{})
	var mu sync.Mutex
	var requests []protocol.CommandRequest
	fullReads := 0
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
			fullReads++
			json.NewEncoder(w).Encode(farm)
		case protocol.RouteFarmCommands:
			mu.Lock()
			defer mu.Unlock()
			var q protocol.CommandRequest
			if json.NewDecoder(req.Body).Decode(&q) != nil || req.Header.Get(protocol.FarmGenerationHeader) != "7" || fullReads < 1 || q.ExpectedRevision != farm.Revision {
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
	defer close(stop)
	api, e := client.New(server.URL)
	if e != nil {
		t.Fatal(e)
	}
	g.api = api
	g.loaded = client.Loaded{Profile: profile, Farm: farm}
	g.preview.s = f.s
	g.movement.enabled = true
	socket, e := api.OpenFarmSocket(context.Background(), g.auth)
	if e != nil {
		t.Fatal(e)
	}
	defer socket.Close()
	g.movement.socket = socket
	pose, ok := socket.LatestPose()
	if !ok {
		t.Fatal("missing pose")
	}
	g.acceptFarmPose(pose)
	var v mmoFarmActionView
	deadline := time.Now().Add(time.Second)
	for {
		v, ok = g.plainFarmView()
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("stop witness")
		}
		time.Sleep(time.Millisecond)
	}
	model, ok := mmoProductiveRead(v, target)
	if !ok {
		t.Fatal("actual door projection")
	}
	g.productive = mmoProductiveUI{open: true, target: target, model: model}
	g.beginMMOProductive(protocol.CommandPenFeedNext)
	if g.productive.review == nil {
		t.Fatal("no review", g.notice)
	}
	if raw, _ := json.Marshal(g.preview.s); !bytes.Equal(raw, before) {
		t.Fatal("review mutated snapshot")
	}
	g.confirmMMOProductive()
	if g.pending == nil {
		t.Fatal("did not submit", g.notice)
	}
	if raw, _ := json.Marshal(g.preview.s); !bytes.Equal(raw, before) {
		t.Fatal("optimistic mutation")
	}
	pollCommandQA(t, g)
	if g.commands.retry != nil || g.preview == nil || g.loaded.Farm.Revision != 2 || g.acknowledgedFloor[g.commandOwner()] != 2 {
		t.Fatalf("did not reconcile: %s", g.notice)
	}
	if g.preview.s.Objects[g.preview.s.Index(target.foot)].Feed != model.feed.ForDawn {
		t.Fatal("wrong authoritative feed")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 1 || requests[0].Type != protocol.CommandPenFeedNext || fullReads < 2 {
		t.Fatal("missing preflight/post-read or exact feed intent")
	}
	var payload protocol.PenTargetPayload
	if json.Unmarshal(requests[0].Payload, &payload) != nil || payload.PenID != target.id || payload.Row != target.foot.Row || payload.Col != target.foot.Col {
		t.Fatal("wrong target payload")
	}
}
