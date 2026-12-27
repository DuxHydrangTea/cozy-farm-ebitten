package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
		c.Payload = json.RawMessage(`{"row":59}`)
		c.ConflictPayload = json.RawMessage(`{"row":60}`)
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
	if e != nil || !r.MetricsComplete || r.Paced == nil || r.SuccessfulCommands != 100 || r.Paced.Polls == 0 || r.Paced.DispatchedCommands != 100 || r.Paced.CompletedCommands != 100 || r.Paced.QueueDelay.Count != 100 || r.Paced.PlannedDispatchSpanSeconds != 1.98 || r.Paced.DispatchSpanSeconds < 1.8 || r.Paced.HTTPStatusCounts["POST command 200"] != 100 || r.ObservedCommandWrites != 100 || r.PossibleSyncDeltaSum < 100 || r.ExpectedRequests != r.Requests {
		t.Fatalf("mock paced result %+v paced=%+v err=%v", r, r.Paced, e)
	}
	var dispatches []float64
	for i, x := range r.Paced.Commands {
		if x.Client != i || x.ScheduledMS != float64(i*20) || x.DispatchedMS == nil || x.CompletedMS == nil || *x.DispatchedMS < x.ScheduledMS || *x.CompletedMS < *x.DispatchedMS || x.Outcome != "verified" {
			t.Fatal(x)
		}
		dispatches = append(dispatches, *x.DispatchedMS)
	}
	sort.Float64s(dispatches)
	for i := 1; i < len(dispatches); i++ {
		if dispatches[i]-dispatches[i-1] < 19.999 {
			t.Fatal("actual POST gate compressed dispatch spacing", dispatches[i]-dispatches[i-1])
		}
	}
	mu.Lock()
	for _, a := range accounts {
		if commandCount["Bearer "+a.Token] != 1 {
			t.Error("not exactly one command")
		}
	}
	mu.Unlock()
	t.Logf("MOCK ONLY rate target 50, actual dispatch %.2f/s, polls %d, queue p95 %.2fms", r.Paced.ObservedDispatchCommandsPerSecond, r.Paced.Polls, r.Paced.QueueDelay.P95MS)
	// Deliberate stale failure in one fresh synthetic account; no retry.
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
	if e == nil || r.Paced.SkippedCommands != 100 || r.Paced.DispatchedCommands != 0 || r.Requests != 0 || r.MetricsComplete || !strings.Contains(r.Mode, "not sustained") {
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
