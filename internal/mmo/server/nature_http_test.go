package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/clientreceipt"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
)

// Only this QA spawn is overridden, to the actual shared flower/butterfly
// stance. Production navigator, swept collision and portal gate unchanged.
type natureWireNavigator struct{ town.RiverNavigator }

func (natureWireNavigator) Spawn() world.Vec { return r.At(19, 10).Center() }
func wireNatureReady(t *testing.T) domain.NatureReadiness {
	t.Helper()
	dir := t.TempDir()
	req, ok := r.CollectionNatureRequirements()
	if !ok {
		t.Fatal("registry")
	}
	ims := map[string]*image.NRGBA{}
	for i, row := range req {
		im := ims[row.Asset]
		if im == nil {
			im = image.NewNRGBA(image.Rect(0, 0, 128, 128))
			ims[row.Asset] = im
		}
		for j, q := range row.Frames {
			for y := q[1]; y < q[1]+q[3]; y++ {
				for x := q[0]; x < q[0]+q[2]; x++ {
					im.SetNRGBA(x, y, color.NRGBA{R: uint8(20 + i*40 + j*15), G: 70, B: 80, A: 255})
				}
			}
		}
	}
	for path, im := range ims {
		dest := filepath.Join(dir, filepath.FromSlash(path))
		if e := os.MkdirAll(filepath.Dir(dest), 0700); e != nil {
			t.Fatal(e)
		}
		f, e := os.Create(dest)
		if e != nil {
			t.Fatal(e)
		}
		e = png.Encode(f, im)
		f.Close()
		if e != nil {
			t.Fatal(e)
		}
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	n, e := domain.VerifyNatureContent(root)
	if e != nil || !n.Ready() {
		t.Fatal(e)
	}
	return n
}

func newNatureWire(t *testing.T, ready bool) *farmWireHarness {
	t.Helper()
	ctx := context.Background()
	clock := realtime.NewFakeClock(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC))
	raw := &farmWireRepo{farms: map[string]storage.Snapshot{}, receipts: map[string]farmWireReceipt{}}
	repo := &toolWireRepo{farmWireRepo: raw, deadline: map[string]time.Time{}}
	var h *TownHTTP
	s, e := farmservice.NewWithCadence(repo, clock, farmservice.CadenceOptions{ImpactGate: func(ctx context.Context, o, f, s string, run func() error) error {
		return h.impactGate(ctx, o, f, s, run)
	}})
	if e != nil {
		t.Fatal(e)
	}
	p := Principal{AccountID: fishingRID(501), SessionID: fishingRID(502), Username: "observer", FarmID: fishingRID(503)}
	alt := p
	alt.SessionID = fishingRID(504)
	other := Principal{AccountID: fishingRID(601), SessionID: fishingRID(602), Username: "other", FarmID: fishingRID(603)}
	for _, who := range []Principal{p, other} {
		snap, e := s.Starter(ctx, who.AccountID, who.FarmID)
		if e != nil {
			t.Fatal(e)
		}
		state, e := domain.Decode(domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data})
		if e != nil {
			t.Fatal(e)
		}
		state.Player = r.FarmTownGate().Center()
		state.Player.X++
		snap.Data, e = json.Marshal(state)
		if e != nil {
			t.Fatal(e)
		}
		raw.farms[who.FarmID] = snap
	}
	token, alternate, otherToken := strings.Repeat("A", 43), strings.Repeat("C", 43), strings.Repeat("B", 43)
	au := &socketAuth{users: map[string]Principal{token: p, alternate: alt, otherToken: other}}
	ln := openTownTestListener(t)
	h, e = NewFarmTownHTTP(ctx, NewHandler(au, farmAdapter{s}), town.NewService(natureWireNavigator{}))
	if e != nil {
		ln.Close()
		t.Fatal(e)
	}
	h.farmMovement.commands = newTownRate(8192, 100, 100) // isolate wire semantics from existing command throttle
	if ready {
		n := wireNatureReady(t)
		h.nature = n
		h.base.nature = n
	}
	if e = h.startFishing(repo, clock); e != nil {
		t.Fatal(e)
	}
	h.startToolWorkers()
	srv := HTTPServer(ln.Addr().String(), h)
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close(); h.Close(); <-done })
	return &farmWireHarness{h: h, repo: raw, auth: au, p: p, other: other, token: token, alt: alternate, otherToken: otherToken, url: "http://" + ln.Addr().String(), ws: "ws://" + ln.Addr().String()}
}
func natureWireBody(id string, rev int64, fixture string) string {
	return fmt.Sprintf(`{"request_id":%q,"expected_revision":%d,"type":"collection_observe","payload":{"fixture_id":%q}}`, id, rev, fixture)
}
func natureWireClaim(id string, rev int64, tier string) string {
	return fmt.Sprintf(`{"request_id":%q,"expected_revision":%d,"type":"collection_claim","payload":{"milestone_id":%q}}`, id, rev, tier)
}
func natureWireCall(t *testing.T, q *farmWireHarness, token string, g uint64, body string, want int) []byte {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, q.url+protocol.RouteFarmCommands, strings.NewReader(body))
		if e != nil {
			stop()
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		if g != 0 {
			req.Header.Set(protocol.TownGenerationHeader, strconv.FormatUint(g, 10))
		}
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			stop()
			t.Fatal(e)
		}
		b, e := io.ReadAll(io.LimitReader(resp.Body, 8192))
		resp.Body.Close()
		stop()
		if e != nil {
			t.Fatal(e)
		}
		if resp.StatusCode == 503 && want != 503 && time.Now().Before(deadline) {
			time.Sleep(30 * time.Millisecond)
			continue
		}
		if resp.StatusCode != want {
			t.Fatalf("nature status=%d want=%d body=%s", resp.StatusCode, want, b)
		}
		return b
	}
}
func natureTownSocket(t *testing.T, q *farmWireHarness, join bool) (*websocket.Conn, uint64) {
	t.Helper()
	if join {
		c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
		farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
		q.call(t, http.MethodPost, protocol.RouteTownJoin, q.token, `{"channel_id":"town-001"}`, 200)
	}
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	head := http.Header{"Authorization": []string{"Bearer " + q.token}}
	c, _, e := websocket.Dial(ctx, q.ws+protocol.RouteTownWS, &websocket.DialOptions{HTTPHeader: head, Subprotocols: []string{protocol.FishingTownSubprotocol}, CompressionMode: websocket.CompressionDisabled})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { c.CloseNow() })
	raw := farmReadRaw(t, c, ctx)
	var lease struct {
		Type       string `json:"type"`
		Generation uint64 `json:"generation"`
	}
	if json.Unmarshal(raw, &lease) != nil || lease.Type != "town_fishing_lease" || lease.Generation == 0 {
		t.Fatal(raw)
	}
	return c, lease.Generation
}
func TestNatureActualTCPReadyExactTownLeaseReplayAndRollback(t *testing.T) {
	q := newNatureWire(t, true)
	raw := q.call(t, http.MethodGet, protocol.RouteFarm, q.token, "", 200)
	var view protocol.FarmResponse
	if json.Unmarshal(raw, &view) != nil || !view.NatureReady || bytes.Contains(raw, []byte(`"registry"`)) {
		t.Fatal("missing or leaking metadata")
	}
	gate, rev := committedFishState(t, q)
	if rev != 0 {
		t.Fatal(rev)
	}
	c, g := natureTownSocket(t, q, true)
	body := natureWireBody(fishingRID(1), 0, "garden-butterfly")
	natureWireCall(t, q, q.token, 0, body, 403)
	natureWireCall(t, q, q.token, g+1, body, 403)
	natureWireCall(t, q, q.token, g, natureWireBody(fishingRID(1), 0, "central-cluster-a"), 400)
	natureWireCall(t, q, q.token, g, strings.Replace(body, `"fixture_id":"garden-butterfly"`, `"fixture_id":"garden-butterfly","nature_ready":true`, 1), 400)
	q.repo.mu.Lock()
	q.repo.failCommit = true
	q.repo.mu.Unlock()
	natureWireCall(t, q, q.token, g, body, 503)
	q.repo.mu.Lock()
	q.repo.failCommit = false
	q.repo.mu.Unlock()
	s, rev := committedFishState(t, q)
	if rev != 0 || s.Collection != nil || s.Player != gate.Player {
		t.Fatal("rollback", rev)
	}
	first := natureWireCall(t, q, q.token, g, body, 200)
	var rec farmservice.CommandResponse
	if json.Unmarshal(first, &rec) != nil || rec.Revision != 1 {
		t.Fatal(first)
	}
	if _, e := clientreceipt.Validate(protocol.CommandCollectionObserve, json.RawMessage(`{"fixture_id":"garden-butterfly"}`), rec.Result); e != nil {
		t.Fatal("actual receipt validator", e)
	}
	// Same durable receipt remains recoverable by default-disabled mode after
	// a deployment restart; no live pose/readiness admission may be invoked.
	release, acquired := q.h.accountGates.acquireCleanup(q.h.ctx, q.p.AccountID)
	if !acquired {
		t.Fatal("could not acquire exact account gate")
	}
	disabledReplay, e := q.h.farmMovement.service.CommandForMode(context.Background(), q.p.AccountID, q.p.FarmID, q.p.SessionID, fishingRID(1), 0, domain.Command{Type: string(protocol.CommandCollectionObserve), Payload: json.RawMessage(`{"fixture_id":"garden-butterfly"}`)}, func(domain.CommandLocation) (farmservice.CommandMode, error) {
		return farmservice.CommandMode{}, storage.ErrForbidden
	})
	release()
	if e != nil || !disabledReplay.Replayed || !bytes.Equal(disabledReplay.Response, first) {
		t.Fatal("disabled owner receipt recovery", e)
	}

	s, rev = committedFishState(t, q)
	if rev != 1 || s.Player != gate.Player || s.Collection.Cursor != 1 || s.Coins != gate.Coins {
		t.Fatal("private gate/observe", rev)
	}
	again := natureWireCall(t, q, q.alt, 0, body, 200)
	if !bytes.Equal(first, again) {
		t.Fatal("owner replay not exact")
	}
	natureWireCall(t, q, q.otherToken, 0, body, 403)
	natureWireCall(t, q, q.token, g, natureWireBody(fishingRID(1), 0, "meadow-gold"), 409)
	natureWireCall(t, q, q.token, g, natureWireBody(fishingRID(2), 1, "garden-butterfly"), 400)
	natureWireCall(t, q, q.token, g, natureWireBody(fishingRID(2), 0, "meadow-gold"), 409)
	// Replacement socket changes exact generation; old observation receipt still
	// replays, but stale header cannot observe the other shared fixture.
	c2, g2 := natureTownSocket(t, q, false)
	defer c2.CloseNow()
	if g2 == g {
		t.Fatal("same generation")
	}
	c.CloseNow()
	natureWireCall(t, q, q.token, g, natureWireBody(fishingRID(2), 1, "meadow-gold"), 403)
	natureWireCall(t, q, q.token, g, body, 200)
	natureWireCall(t, q, q.token, g2, natureWireBody(fishingRID(22), 1, "meadow-gold"), 200)
	s, rev = committedFishState(t, q)
	if rev != 2 || s.Collection.Cursor != 2 || s.Collection.Milestones["nature:50"].TotalAtEarn != 4 {
		t.Fatal("shared fixture", s.Collection)
	}
	claim := natureWireClaim(fishingRID(3), 2, "nature:25")
	natureWireCall(t, q, q.token, 0, claim, 403)
	r1 := natureWireCall(t, q, q.token, g2, claim, 200)
	var claimRec farmservice.CommandResponse
	if json.Unmarshal(r1, &claimRec) != nil {
		t.Fatal(r1)
	}
	if _, e := clientreceipt.Validate(protocol.CommandCollectionClaim, json.RawMessage(`{"milestone_id":"nature:25"}`), claimRec.Result); e != nil {
		t.Fatal("actual claim validator", e)
	}
	r2 := natureWireCall(t, q, q.alt, 0, claim, 200)
	if !bytes.Equal(r1, r2) {
		t.Fatal("claim replay")
	}
	natureWireCall(t, q, q.token, g2, natureWireClaim(fishingRID(4), 3, "nature:50"), 200)
	s, rev = committedFishState(t, q)
	if rev != 4 || s.Coins != gate.Coins+800 || s.Collection.Cursor != 2 || s.Player != gate.Player {
		t.Fatal("claim conservation", s.Coins, rev)
	}
	natureWireCall(t, q, q.token, g2, natureWireClaim(fishingRID(5), 4, "nature:25"), 400)
}
func TestNatureActualTCPDefaultDisabled(t *testing.T) {
	q := newNatureWire(t, false)
	raw := q.call(t, http.MethodGet, protocol.RouteFarm, q.token, "", 200)
	var v protocol.FarmResponse
	if json.Unmarshal(raw, &v) != nil || v.NatureReady || bytes.Contains(raw, []byte(`"nature_ready"`)) {
		t.Fatal("default enabled")
	}
	_, g := natureTownSocket(t, q, true)
	natureWireCall(t, q, q.token, g, natureWireBody(fishingRID(1), 0, "garden-butterfly"), 403)
	natureWireCall(t, q, q.token, g, natureWireClaim(fishingRID(2), 0, "nature:25"), 400)
	s, rev := committedFishState(t, q)
	if rev != 0 || s.Collection != nil {
		t.Fatal("unready mutation", rev)
	}
}
