package server

import (
	"context"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAccountGateHTTPTimeoutFloodAndCleanup(t *testing.T) {
	g := newAccountGateRegistry(4, 4)
	held, ok := g.tryAcquire("a")
	if !ok {
		t.Fatal("hold")
	}
	defer held()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan func(), 2)
	for range 2 {
		go func() { r, _ := g.acquireTimeout(ctx, "a", time.Second); done <- r }()
	}
	awaitGate(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.accounts["a"].httpWaiters == 2 })
	var wg sync.WaitGroup
	for range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r, ok := g.acquireTimeout(ctx, "a", time.Second); ok {
				r()
				t.Error("third waiter admitted")
			}
		}()
	}
	wg.Wait()
	b, ok := g.acquireTimeout(ctx, "b", time.Second)
	if !ok {
		t.Fatal("other account blocked")
	}
	b()
	clean := make(chan func(), 1)
	go func() { r, _ := g.acquireCleanup(ctx, "a"); clean <- r }()
	awaitGate(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.accounts["a"].cleanupWaiters == 1 })
	held()
	select {
	case r := <-clean:
		if r == nil {
			t.Fatal("cleanup failed")
		}
		select {
		case bad := <-done:
			if bad != nil {
				bad()
			}
			t.Fatal("HTTP bypassed cleanup")
		default:
		}
		r()
	case bad := <-done:
		if bad != nil {
			bad()
		}
		t.Fatal("HTTP before cleanup")
	case <-time.After(time.Second):
		t.Fatal("cleanup blocked")
	}
	for range 2 {
		select {
		case r := <-done:
			if r == nil {
				t.Fatal("waiter lost")
			}
			r()
		case <-time.After(time.Second):
			t.Fatal("waiter deadlocked")
		}
	}
	idleGates(t, g)
	held, ok = g.tryAcquire("a")
	if !ok {
		t.Fatal("hold")
	}
	defer held()
	start := time.Now()
	if r, ok := g.acquireTimeout(ctx, "a", 30*time.Millisecond); ok {
		r()
		t.Fatal("timeout acquired")
	}
	if elapsed := time.Since(start); elapsed < 25*time.Millisecond || elapsed > 200*time.Millisecond {
		t.Fatal("timeout duration", elapsed)
	}
	short, stop := context.WithCancel(ctx)
	stop()
	if _, ok := g.acquireTimeout(short, "a", time.Second); ok {
		t.Fatal("canceled")
	}
	g.mu.Lock()
	if g.accounts["a"].httpWaiters != 0 || g.accounts["a"].waiters != 0 {
		t.Error("wait leak")
	}
	g.mu.Unlock()
	held()
	idleGates(t, g)
}

// Exercises the actual TCP command route, not just the gate. A command that
// authenticated before a short busy window must still authenticate AGAIN
// after admission. Simulate another process invalidating the bearer while
// the command waits, and prove no receipt or revision was committed.
func TestAccountGateHTTPQueuedCommandRevalidatesTCP(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		name := "success"
		if revoke {
			name = "revoked"
		}
		t.Run(name, func(t *testing.T) {
			q := farmWireStart(t, false)
			c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
			pose := farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
			held, ok := q.h.accountGates.tryAcquire(q.p.AccountID)
			if !ok {
				t.Fatal("hold gate")
			}
			defer held()
			reply := make(chan int, 1)
			go func() {
				ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
				defer stop()
				req, e := http.NewRequestWithContext(ctx, "POST", q.url+protocol.RouteFarmCommands, strings.NewReader(modeCommand(41, pose.Revision, "sow", `{"row":59,"col":94,"crop_id":0}`)))
				if e != nil {
					reply <- 0
					return
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+q.token)
				req.Header.Set(protocol.FarmGenerationHeader, testGeneration(protocol.FarmGenerationHeader, pose.Generation).value)
				resp, e := http.DefaultClient.Do(req)
				if e != nil {
					reply <- 0
					return
				}
				defer resp.Body.Close()
				reply <- resp.StatusCode
			}()
			awaitGate(t, func() bool {
				g := q.h.accountGates
				g.mu.Lock()
				defer g.mu.Unlock()
				e := g.accounts[q.p.AccountID]
				return e != nil && e.httpWaiters == 1
			})
			if revoke {
				q.auth.revoke(q.token)
			}
			held()
			want := 200
			if revoke {
				want = 401
			}
			select {
			case got := <-reply:
				if got != want {
					t.Fatalf("queued status=%d want=%d", got, want)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("queued request not resolved")
			}
			q.repo.mu.Lock()
			commits := q.repo.commits
			q.repo.mu.Unlock()
			wantCommits := 1
			if revoke {
				wantCommits = 0
			}
			if commits != wantCommits {
				t.Fatalf("commits=%d want=%d", commits, wantCommits)
			}
		})
	}
}

// Both HTTP waiters may predate a cleanup on another account. With
// capacity saturated, neither can re-pin the entry, even under flooding.
// No trusted same-account input or cleanup budget is reduced.
func TestAccountGateHTTPFloodYieldsSaturatedCapacity(t *testing.T) {
	g := newAccountGateRegistry(1, 2)
	held, ok := g.tryAcquire("a")
	if !ok {
		t.Fatal("hold")
	}
	defer held()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	queued := make(chan func(), 2)
	for range 2 {
		go func() { r, _ := g.acquireTimeout(ctx, "a", time.Second); queued <- r }()
	}
	awaitGate(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.accounts["a"].httpWaiters == 2 })
	cleanup := make(chan func(), 1)
	go func() { r, _ := g.acquireCleanup(ctx, "b"); cleanup <- r }()
	awaitGate(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.capacityCleanupWaiters == 1 })
	var wg sync.WaitGroup
	for range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r, ok := g.acquireTimeout(ctx, "a", time.Second); ok {
				r()
				t.Error("ordinary flood re-pinned account")
			}
		}()
	}
	wg.Wait()
	held()
	for range 2 {
		select {
		case r := <-queued:
			if r != nil {
				r()
				t.Fatal("already queued HTTP bypassed cleanup capacity")
			}
		case <-ctx.Done():
			t.Fatal("queued HTTP did not exit")
		}
	}
	select {
	case r := <-cleanup:
		if r == nil {
			t.Fatal("cleanup rejected")
		}
		r()
	case <-ctx.Done():
		t.Fatal("cleanup starved")
	}
	idleGates(t, g)
	r, ok := g.acquireTimeout(ctx, "a", time.Second)
	if !ok {
		t.Fatal("ordinary admission did not resume")
	}
	r()
	idleGates(t, g)
}
