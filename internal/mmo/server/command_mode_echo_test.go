package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/town"
	"github.com/coder/websocket"
)

// Explicit caller-supplied wire generation, never an inspection of current
// server routing maps. Stale and absent echoes remain testable.
type testModeHeader struct{ name, value string }

func testGeneration(name string, gen uint64) testModeHeader {
	return testModeHeader{name, strconv.FormatUint(gen, 10)}
}
func readBoundTownGeneration(t *testing.T, c *websocket.Conn) uint64 {
	t.Helper()
	if c.Subprotocol() != protocol.FishingTownSubprotocol {
		t.Fatal("town bound negotiation missing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var lease struct {
		Type       string `json:"type"`
		Generation uint64 `json:"generation"`
	}
	if e := json.Unmarshal(farmReadRaw(t, c, ctx), &lease); e != nil || lease.Type != "town_fishing_lease" || lease.Generation == 0 {
		t.Fatal("invalid town generation frame", e)
	}
	return lease.Generation
}
func (q *farmWireHarness) dialBoundTown(t *testing.T, token string) (*websocket.Conn, uint64) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, res, e := websocket.Dial(ctx, q.ws+protocol.RouteTownWS, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + token}}, Subprotocols: []string{protocol.FishingTownSubprotocol}, CompressionMode: websocket.CompressionDisabled})
	if e != nil {
		if res != nil && res.Body != nil {
			res.Body.Close()
		}
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c, readBoundTownGeneration(t, c)
}
func TestBoundCommandFarmLeaseAndReceiptActualTCP(t *testing.T) {
	q := farmWireStart(t, false)
	c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	p := farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
	body := modeCommand(8001, p.Revision, "sow", `{"row":59,"col":94,"crop_id":0}`)
	route := protocol.RouteFarmCommands
	farm := testGeneration(protocol.FarmGenerationHeader, p.Generation)
	town := testGeneration(protocol.TownGenerationHeader, p.Generation)
	indoor := testGeneration(protocol.IndoorGenerationHeader, p.Generation)
	before, _ := modeFarmState(t, q)
	q.call(t, "POST", route, q.token, body, 403) // fresh headerless
	q.call(t, "POST", route, q.token, body, 403, town)
	q.call(t, "POST", route, q.token, body, 403, indoor)
	q.call(t, "POST", route, q.token, body, 403, testGeneration(protocol.FarmGenerationHeader, p.Generation+1))
	q.call(t, "POST", route, q.alt, body, 403, farm)
	// Same durable session, different refreshed token must not borrow old WS.
	replacement := strings.Repeat("D", 43)
	q.auth.mu.Lock()
	q.auth.users[replacement] = q.p
	q.auth.mu.Unlock()
	q.call(t, "POST", route, replacement, body, 403, farm)
	for _, headers := range [][]testModeHeader{
		{farm, town}, {farm, indoor}, {town, indoor}, {farm, farm},
		{{protocol.FarmGenerationHeader, "0"}}, {{protocol.FarmGenerationHeader, "01"}},
		{{protocol.FarmGenerationHeader, "18446744073709551616"}}, {{protocol.FarmGenerationHeader, "+1"}},
		{{protocol.IndoorGenerationHeader, "9223372036854775808"}},
	} {
		q.call(t, "POST", route, q.token, body, 400, headers...)
		time.Sleep(140 * time.Millisecond)
	}
	time.Sleep(500 * time.Millisecond)
	same, _ := modeFarmState(t, q)
	if same.Revision != before.Revision || !bytes.Equal(same.Data, before.Data) {
		t.Fatal("rejected request mutated durable farm")
	}
	next := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	newPose := farmReadPose(t, next, func(farmservice.FarmPose) bool { return true })
	if newPose.Generation == p.Generation || newPose.Revision != p.Revision {
		t.Fatal("replacement fixture")
	}
	// This exact UUID was NEVER committed. A delayed old echo cannot execute.
	q.call(t, "POST", route, q.token, body, 403, farm)
	q.call(t, "POST", route, q.token, body, 403)
	time.Sleep(500 * time.Millisecond)
	fresh := testGeneration(protocol.FarmGenerationHeader, newPose.Generation)
	// Explicit new user intent has a new UUID, not a rebound old command.
	committed := modeCommand(8002, newPose.Revision, "sow", `{"row":59,"col":94,"crop_id":0}`)
	receipt := q.call(t, "POST", route, q.token, committed, 200, fresh)
	for _, hs := range [][]testModeHeader{nil, {farm}, {town}} {
		if replay := q.call(t, "POST", route, q.alt, committed, 200, hs...); !bytes.Equal(receipt, replay) {
			t.Fatal("immutable replay", string(replay))
		}
	}
	q.call(t, "POST", route, q.token, committed, 400, farm, town)
	after, _ := modeFarmState(t, q)
	if after.Revision != before.Revision+1 {
		t.Fatal("not exactly one commit", after.Revision)
	}
}

func TestBoundCommandCapabilityCurrentFullUnchangedAndLegacy(t *testing.T) {
	q, _ := newFishingWire(t, false)
	full := conditionalModeGET(t, q, q.token, "", 200)
	if v := full.full(t, q, 0, false); !v.ModeCommandsBound {
		t.Fatal("guard capability missing full")
	}
	initial := conditionalModeGET(t, q, q.token, protocol.FarmViewInit, 200)
	if v := initial.full(t, q, 0, true); !v.ModeCommandsBound {
		t.Fatal("guard capability missing init")
	}
	if v := conditionalModeGET(t, q, q.token, initial.token, 200).unchanged(t, q, 0, initial.token); !v.ModeCommandsBound {
		t.Fatal("guard capability missing unchanged")
	}
	// Existing standalone M1 backend remains explicit false and legacy plain.
	legacy := NewHandler(&fakeAuth{p: Principal{AccountID: "account", SessionID: "session", FarmID: "farm", Username: "farmer"}}, &fakeFarm{})
	raw := call(legacy, http.MethodGet, protocol.RouteFarm, "", testToken)
	var v protocol.FarmResponse
	if raw.Code != 200 || json.Unmarshal(raw.Body.Bytes(), &v) != nil || v.ModeCommandsBound || bytes.Contains(raw.Body.Bytes(), []byte("mode_commands_bound")) {
		t.Fatal("legacy capability changed", raw.Code)
	}
}

// Restart the actual HTTP service over the same isolated durable repository
// and authenticated session, after closing the old live connection. An
// unknown old command UUID must not be admitted by a fresh service.
func TestBoundCommandRestartSameDurableSessionActualTCP(t *testing.T) {
	q := farmWireStart(t, false)
	c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	old := farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
	_ = c.CloseNow()
	// Await removal of the old exact socket before recreating the runtime.
	until := time.Now().Add(2 * time.Second)
	for q.h.farmSocketFor(q.p) != nil {
		if time.Now().After(until) {
			t.Fatal("old socket cleanup deadline")
		}
		time.Sleep(10 * time.Millisecond)
	}
	fs, e := farmservice.New(q.repo, q.clock)
	if e != nil {
		t.Fatal(e)
	}
	room, e := town.NewServiceChecked(town.RiverNavigator{})
	if e != nil {
		t.Fatal(e)
	}
	h, e := NewFarmTownHTTP(context.Background(), NewHandler(q.auth, farmAdapter{fs}), room)
	if e != nil {
		t.Fatal(e)
	}
	ln := openTownTestListener(t)
	srv := HTTPServer(ln.Addr().String(), h)
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close(); h.Close(); <-done })
	next := &farmWireHarness{h: h, repo: q.repo, clock: q.clock, auth: q.auth, p: q.p, other: q.other, token: q.token, alt: q.alt, otherToken: q.otherToken, url: "http://" + ln.Addr().String(), ws: "ws://" + ln.Addr().String()}
	d := next.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	current := farmReadPose(t, d, func(farmservice.FarmPose) bool { return true })
	if current.Generation == old.Generation || current.Revision != old.Revision || current.X != old.X || current.Y != old.Y {
		t.Fatal("restart witness")
	}
	body := modeCommand(8010, old.Revision, "sow", `{"row":59,"col":94,"crop_id":0}`)
	next.call(t, "POST", protocol.RouteFarmCommands, q.token, body, 403, testGeneration(protocol.FarmGenerationHeader, old.Generation))
	next.call(t, "POST", protocol.RouteFarmCommands, q.token, body, 403)
	fresh := modeCommand(8011, current.Revision, "sow", `{"row":59,"col":94,"crop_id":0}`)
	next.call(t, "POST", protocol.RouteFarmCommands, q.token, fresh, 200, testGeneration(protocol.FarmGenerationHeader, current.Generation))
	after, _ := modeFarmState(t, next)
	if after.Revision != old.Revision+1 {
		t.Fatal("restart stale request committed")
	}
}
