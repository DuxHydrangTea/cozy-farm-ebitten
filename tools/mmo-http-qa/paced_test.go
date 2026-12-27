package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

func pacedConfig(s *httptest.Server) Config {
	c := mockConfig(s, 100, true)
	c.CommandType = "sow"
	c.Payload = json.RawMessage(`{"row":59,"col":94,"crop_id":0}`)
	c.ConflictPayload = json.RawMessage(`{"row":59,"col":95,"crop_id":0}`)
	c.PacedCommandRate = 50
	return c
}
func TestPacedConfig(t *testing.T) {
	base := defaults()
	base.Base = "http://127.0.0.1:1234"
	for _, rate := range []int{10, 20, 50} {
		c := base
		c.Clients = 100
		c.CommandType = "sow"
		c.PacedCommandRate = rate
		c.Payload = json.RawMessage(`{"row":59,"col":94,"crop_id":0}`)
		c.ConflictPayload = json.RawMessage(`{"row":59,"col":95,"crop_id":0}`)
		client, e := newClient(c)
		if e != nil {
			t.Fatal(e)
		}
		client.http.CloseIdleConnections()
		for _, bad := range []Config{
			func() Config { x := c; x.Rounds = 2; return x }(),
			func() Config { x := c; x.Clients = 99; return x }(),
			func() Config { x := c; x.CommandType = ""; return x }(),
			func() Config { x := c; x.PacedCommandRate = 21; return x }(),
			func() Config { x := c; x.PacedFarmGETInterval = 100 * time.Millisecond; return x }(),
		} {
			if _, e := newClient(bad); e == nil {
				t.Fatal("accepted invalid paced config")
			}
		}
	}
	base.PacedFarmGETInterval = time.Second
	if _, e := newClient(base); e == nil {
		t.Fatal("polling without pacing")
	}
}

func TestPaced100MockWithSerializedPolls(t *testing.T) {
	peer := mockPeer(false)
	peer.SyncOnGET = true
	// Direct measured phase: the separate exact receipt contract deliberately
	// excludes unrelated sync revisions, as in existing mock sync tests.
	var mu sync.Mutex
	active := map[string]int{}
	commandCount := map[string]int{}
	staleToken := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("Authorization")
		isFarm := r.URL.Path == "/api/v1/farm" || r.URL.Path == "/api/v1/farm/commands"
		if isFarm {
			mu.Lock()
			active[token]++
			if active[token] > 1 {
				t.Error("same account overlapping requests")
			}
			if r.Method == "POST" {
				commandCount[token]++
			}
			stale := r.Method == "POST" && token == staleToken
			mu.Unlock()
			defer func() { mu.Lock(); active[token]--; mu.Unlock() }()
			// Real short network wait in fake peer; no fake clock.
			time.Sleep(2 * time.Millisecond)
			if stale {
				apiError(w, 409, "STALE_REVISION")
				return
			}
		}
		peer.ServeHTTP(w, r)
	}))
	defer s.Close()
	c := pacedConfig(s)
	c.PacedFarmGETInterval = time.Second
	client, e := newClient(c)
	if e != nil {
		t.Fatal(e)
	}
	defer client.http.CloseIdleConnections()
	accounts := make([]Account, 100)
	prefix := "paced" + rng()[:4]
	for i := range accounts {
		accounts[i], e = client.registerLogin(context.Background(), prefix, i)
		if e != nil {
			t.Fatal(e)
		}
	}
	r, e := client.load(context.Background(), accounts)
	if e != nil || !r.MetricsComplete || r.Paced == nil || r.SuccessfulCommands != 100 || r.Paced.Polls == 0 || r.Paced.AdmittedCommands != 100 || r.Paced.CompletedAttempts != 100 || r.Paced.ScheduleToAdmissionDelay.Count != 100 || r.Paced.PlannedAdmissionSpanSeconds != 1.98 || r.Paced.AdmissionSpanSeconds < 1.8 || r.Paced.HTTPStatusCounts["POST command 200"] != 100 || r.ObservedCommandWrites != 100 || r.PossibleSyncDeltaSum < 100 || r.ExpectedRequests != r.Requests {
		t.Fatalf("mock paced result %+v paced=%+v err=%v", r, r.Paced, e)
	}
	var dispatches []float64
	for i, x := range r.Paced.Commands {
		if x.Client != i || x.ScheduledMS != float64(i*20) || x.AdmissionClaimMS == nil || x.HTTPAttemptCompleteMS == nil || *x.AdmissionClaimMS < x.ScheduledMS || *x.HTTPAttemptCompleteMS < *x.AdmissionClaimMS || x.Outcome != "verified" {
			t.Fatal(x)
		}
		dispatches = append(dispatches, *x.AdmissionClaimMS)
	}
	sort.Float64s(dispatches)
	for i := 1; i < len(dispatches); i++ {
		if dispatches[i]-dispatches[i-1] < 19.999 {
			t.Fatal("admission gate compressed claim spacing", dispatches[i]-dispatches[i-1])
		}
	}
	mu.Lock()
	for _, a := range accounts {
		if commandCount["Bearer "+a.Token] != 1 {
			t.Error("not exactly one command")
		}
	}
	mu.Unlock()
	t.Logf("MOCK ONLY rate target 50, observed admission %.2f/s, polls %d, queue p95 %.2fms", r.Paced.ObservedAdmissionClaimsPerSecond, r.Paced.Polls, r.Paced.ScheduleToAdmissionDelay.P95MS)
	// Deliberate stale failure in one fresh synthetic account; no retry.
	for i := range accounts {
		accounts[i], e = client.registerLogin(context.Background(), prefix+"stale", i)
		if e != nil {
			t.Fatal(e)
		}
	}
	mu.Lock()
	staleToken = "Bearer " + accounts[3].Token
	commandCount = map[string]int{}
	mu.Unlock()
	r, e = client.load(context.Background(), accounts)
	if e == nil || r.MetricsComplete || r.CommandP95TargetMet != nil || r.Paced.StaleCommands != 1 || r.Paced.HTTPStatusCounts["POST command 409"] != 1 || r.Paced.Commands[3].Outcome != "stale" || r.SuccessfulCommands != 99 {
		t.Fatal("stale masked", r.Paced, e)
	}
	mu.Lock()
	defer mu.Unlock()
	if commandCount[staleToken] != 1 {
		t.Fatal("stale retried")
	}
}
func TestPacedCanceledDoesNotDispatch(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request"); apiError(w, 500, "ERROR") }))
	defer s.Close()
	client, e := newClient(pacedConfig(s))
	if e != nil {
		t.Fatal(e)
	}
	defer client.http.CloseIdleConnections()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, e := client.load(ctx, make([]Account, 100))
	if e == nil || r.Paced.SkippedCommands != 100 || r.Paced.AdmittedCommands != 0 || r.Requests != 0 || r.MetricsComplete || !strings.Contains(r.Mode, "not sustained") {
		t.Fatal(r, e)
	}
}

// Simulate several preflights unblocking simultaneously after a delay. Only
// the current real slot may be claimed; no expired reservations accumulate.
func TestPacedPostGateNoCatchup(t *testing.T) {
	for _, rate := range []int{10, 20, 50} {
		period := time.Second / time.Duration(rate)
		g := &pacedPostGate{period: period}
		g.next = time.Now().Add(-10 * period)
		const n = 6
		start := make(chan struct{})
		got := make(chan time.Time, n)
		var wg sync.WaitGroup
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				ts, ok := g.claim(context.Background())
				if !ok {
					t.Error("claim failed")
					return
				}
				got <- ts
			}()
		}
		close(start)
		wg.Wait()
		close(got)
		var stamps []time.Time
		for ts := range got {
			stamps = append(stamps, ts)
		}
		sort.Slice(stamps, func(i, j int) bool { return stamps[i].Before(stamps[j]) })
		if len(stamps) != n {
			t.Fatal("lost claim")
		}
		for i := 1; i < n; i++ {
			if stamps[i].Sub(stamps[i-1]) < period {
				t.Fatal("catch-up burst", rate, stamps[i].Sub(stamps[i-1]))
			}
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, ok := g.claim(ctx); ok {
			t.Fatal("canceled claim accepted")
		}
	}
}

func TestActualDomainSowProjectionAndNegativeControls(t *testing.T) {
	raw, e := os.ReadFile("testdata/v12-sow-projection.json")
	if e != nil {
		t.Fatal(e)
	}
	node, e := decode(raw)
	if e != nil {
		t.Fatal(e)
	}
	m := node.(map[string]any)
	target, e := parseSowTarget([]byte(`{"row":59,"col":94,"crop_id":0}`))
	if e != nil {
		t.Fatal(e)
	}
	before := Farm{Snapshot: m["before"].(map[string]any)}
	after := Farm{Snapshot: m["after"].(map[string]any)}
	prior, e := inspectSow(before, target)
	if e != nil {
		t.Fatal(e)
	}
	if e = prior.validateBefore(); e != nil {
		t.Fatal(e)
	}
	if prior.Seeds != 12 {
		t.Fatal("real domain starter stock changed", prior.Seeds)
	}
	receiptRaw, _ := json.Marshal(map[string]any{"result": m["result"]})
	receiptNode, _ := decode(receiptRaw)
	if e = checkSowReceipt(Response{Raw: receiptRaw, Node: receiptNode}); e != nil {
		t.Fatal(e)
	}
	if e = verifySow(after, target, prior); e != nil {
		t.Fatal(e)
	}
	if e = checkSowReceipt(pacedJSONResponse(t, `{"result":{"affected":0}}`)); e == nil {
		t.Fatal("accepted wrong affected")
	}
	for _, bad := range []string{
		`{"Version":12,"Fields":{"11894":{"Planted":false,"Bare":false}},"farmEconomy":{"Bag":{"0":11}}}`,
		`{"Version":12,"Fields":{"11894":{"Planted":true,"Bare":false,"crop":1}},"farmEconomy":{"Bag":{"0":11}}}`,
		`{"Version":12,"Fields":{"11894":{"Planted":true,"Bare":true}},"farmEconomy":{"Bag":{"0":11}}}`,
		`{"Version":12,"Fields":{"11894":{"Planted":true,"Bare":false}},"farmEconomy":{"Bag":{"0":12}}}`,
		`{"Version":12,"Fields":{"11894":{"Planted":true,"Bare":false}},"farmEconomy":{"Bag":{"0":10}}}`,
		`{"Version":12,"Fields":{"11894":{"Planted":true,"Bare":false}}}`,
	} {
		x, e := decode([]byte(bad))
		if e != nil {
			t.Fatal(e)
		}
		if e = verifySow(Farm{Snapshot: x.(map[string]any)}, target, prior); e == nil {
			t.Fatal("accepted wrong snapshot", bad)
		}
	}
	if e = verifySow(before, target, prior); e == nil {
		t.Fatal("accepted unchanged farm")
	}
	if prior2, e := inspectSow(after, target); e != nil || prior2.validateBefore() == nil {
		t.Fatal("accepted already planted preflight")
	}
}

func TestPacedSemanticFailureIsNotVerified(t *testing.T) {
	raw, e := os.ReadFile("testdata/v12-sow-projection.json")
	if e != nil {
		t.Fatal(e)
	}
	n, e := decode(raw)
	if e != nil {
		t.Fatal(e)
	}
	m := n.(map[string]any)
	for _, fault := range []string{"receipt", "snapshot"} {
		t.Run(fault, func(t *testing.T) {
			posts, reads := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "POST" {
					posts++
					affected := 1
					if fault == "receipt" {
						affected = 0
					}
					reply(w, 200, map[string]any{"revision": 2, "server_time": "2026-12-28T00:00:00Z", "result": map[string]int{"affected": affected}})
					return
				}
				reads++
				revision := 1
				if reads > 1 {
					revision = 2
				}
				// A false success peer does not actually plant or consume seeds.
				reply(w, 200, map[string]any{"farm_id": "synthetic", "schema_version": 12, "revision": revision, "server_time": "2026-12-28T00:00:00Z", "last_simulated_at": "2026-12-28T00:00:00Z", "snapshot": m["before"]})
			}))
			defer server.Close()
			c, e := newClient(pacedConfig(server))
			if e != nil {
				t.Fatal(e)
			}
			defer c.http.CloseIdleConnections()
			now := time.Now()
			out := c.pacedAccount(context.Background(), 0, Account{FarmID: "synthetic"}, now, now, now, &pacedPostGate{period: 20 * time.Millisecond})
			if out.command.Outcome != "acknowledged" || posts != 1 || out.errors["sow "+fault+" semantics"] != 1 || len(out.failures) != 1 {
				t.Fatal("semantic fault accepted or retried", out.command, posts, out.errors, out.failures)
			}
			if fault == "receipt" && reads != 1 || fault == "snapshot" && reads != 2 {
				t.Fatal("unexpected verification sequence", reads)
			}
		})
	}
}

func pacedJSONResponse(t *testing.T, raw string) Response {
	t.Helper()
	n, e := decode([]byte(raw))
	if e != nil {
		t.Fatal(e)
	}
	return Response{Raw: []byte(raw), Node: n, Status: 200}
}

func TestPacedStrictJSONAndEnvelope(t *testing.T) {
	for _, bad := range []string{
		`{"row":59,"row":59,"col":94,"crop_id":0}`,
		`{"row":59,"col":94,"crop_id":0,"crop_id":1}`,
		`{"row":59,"col":94,"crop_id":"0"}`,
	} {
		if _, e := parseSowTarget([]byte(bad)); e == nil {
			t.Fatal("ambiguous payload", bad)
		}
	}
	for _, bad := range []string{
		`{"result":{"affected":1,"pending":true}}`,
		`{"result":{"affected":0,"affected":1}}`,
		`{"result":{"affected":1},"result":{"affected":1}}`,
		`{"result":{"affected":"1"}}`,
		`{"result":{"affected":1,"\u0061ffected":1}}`,
	} {
		if e := checkSowReceipt(pacedJSONResponse(t, bad)); e == nil {
			t.Fatal("ambiguous receipt", bad)
		}
	}
	for _, bad := range []string{
		`{"schema_version":11,"snapshot":{"Version":12}}`,
		`{"schema_version":"12","snapshot":{"Version":12}}`,
		`{"schema_version":11,"schema_version":12,"snapshot":{"Version":12}}`,
		`{"schema_version":12,"snapshot":{"Version":12,"Fields":{"11894":{"Planted":false,"Planted":true}}}}`,
		`{"schema_version":12,"snapshot":{"Version":12,"farmEconomy":{"Bag":{"0":12,"0":11}}}}`,
	} {
		if e := checkPacedFarmEnvelope(pacedJSONResponse(t, bad)); e == nil {
			t.Fatal("ambiguous farm envelope", bad)
		}
	}
	if e := checkPacedFarmEnvelope(pacedJSONResponse(t, `{"schema_version":12,"snapshot":{"Version":12,"Fields":[]}}`)); e != nil {
		t.Fatal(e)
	}
}
