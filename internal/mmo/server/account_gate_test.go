package server

import (
	"context"
	"fmt"
	"hash/fnv"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/town"
)

func awaitGate(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("gate condition timeout")
		}
		time.Sleep(time.Millisecond)
	}
}
func idleGates(t *testing.T, g *accountGateRegistry) {
	t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.accounts) != 0 || g.capacityWaiters != 0 || len(g.cleanupSlots) != 0 || len(g.inputSlots) != 0 || g.capacityCleanupWaiters != 0 {
		t.Fatalf("retained gates=%d capwait=%d cleanup=%d input=%d", len(g.accounts), g.capacityWaiters, len(g.cleanupSlots), len(g.inputSlots))
	}
}
func TestExactAccountGateForcedOldStripeCollisionTCP(t *testing.T) {
	oldStripe := func(s string) uint32 { h := fnv.New32a(); _, _ = h.Write([]byte(s)); return h.Sum32() % 1024 }
	seen := map[uint32]string{}
	var a, b string
	for i := 1; i <= 1025; i++ {
		candidate := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		k := oldStripe(candidate)
		if earlier := seen[k]; earlier != "" {
			a, b = earlier, candidate
			break
		}
		seen[k] = candidate
	}
	if a == "" || a == b || oldStripe(a) != oldStripe(b) {
		t.Fatal("forced collision fixture")
	}
	q := farmWireStartPrincipals(t, false, Principal{a, "session-a", "farmer-a", "00000000-0000-4000-8000-999999999991"}, Principal{b, "session-b", "farmer-b", "00000000-0000-4000-8000-999999999992"})
	release, ok := q.h.accountGates.tryAcquire(a)
	if !ok {
		t.Fatal("hold A")
	}
	defer release()
	// Actual authenticated TCP requests into the real admission/read handler,
	// using its existing isolated synthetic repository and auth fixtures.
	q.call(t, "GET", protocol.RouteFarm, q.token, "", 503)
	q.call(t, "GET", protocol.RouteFarm, q.alt, "", 503)
	q.call(t, "GET", protocol.RouteFarm, q.otherToken, "", 200)
	release()
	q.call(t, "GET", protocol.RouteFarm, q.token, "", 200)
	q.call(t, "GET", protocol.RouteFarm, q.alt, "", 200)
	idleGates(t, q.h.accountGates)
}
func TestExactAccountGateCapacityCleanupPriorityAndNoABA(t *testing.T) {
	g := newAccountGateRegistry(1, 2)
	first, ok := g.tryAcquire("one")
	if !ok {
		t.Fatal("initial gate")
	}
	defer first()
	if _, ok = g.tryAcquire("two"); ok {
		t.Fatal("capacity not enforced")
	}
	next := make(chan func(), 1)
	go func() {
		r, ok := g.acquireCleanup(context.Background(), "two")
		if !ok {
			next <- nil
			return
		}
		next <- r
	}()
	awaitGate(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.capacityWaiters == 1 })
	first()
	if _, ok = g.tryAcquire("three"); ok {
		t.Fatal("ordinary request stole capacity from trusted cleanup")
	}
	var clean func()
	select {
	case clean = <-next:
		if clean == nil {
			t.Fatal("trusted cleanup lost")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cleanup did not obtain released capacity")
	}
	if _, ok = g.tryAcquire("one"); ok {
		t.Fatal("cap while cleanup holds")
	}
	clean()
	replacement, ok := g.tryAcquire("one")
	if !ok {
		t.Fatal("released gate unavailable")
	}
	first() // duplicate stale release must not release replacement entry.
	if _, ok = g.tryAcquire("one"); ok {
		t.Fatal("stale release unlocked replacement")
	}
	replacement()
	replacement()
	idleGates(t, g)
}
func TestExactAccountGateSameAccountCleanupPriorityCancellation(t *testing.T) {
	g := newAccountGateRegistry(2, 2)
	release, ok := g.tryAcquire("same")
	if !ok {
		t.Fatal("initial gate")
	}
	defer release()
	done := make(chan func(), 1)
	go func() {
		r, ok := g.acquireCleanup(context.Background(), "same")
		if !ok {
			done <- nil
			return
		}
		done <- r
	}()
	awaitGate(t, func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.accounts["same"] != nil && g.accounts["same"].waiters == 1
	})
	other, ok := g.tryAcquire("other")
	if !ok {
		t.Fatal("unrelated exact account blocked")
	}
	other()
	release()
	if _, ok = g.tryAcquire("same"); ok {
		t.Fatal("ordinary request stole same-account cleanup")
	}
	select {
	case clean := <-done:
		if clean == nil {
			t.Fatal("cleanup canceled unexpectedly")
		}
		clean()
	case <-time.After(3 * time.Second):
		t.Fatal("cleanup did not acquire")
	}
	idleGates(t, g)
	release, ok = g.tryAcquire("same")
	if !ok {
		t.Fatal("reacquire")
	}
	ctx, cancel := context.WithCancel(context.Background())
	out := make(chan bool, 1)
	go func() { _, ok := g.acquireCleanup(ctx, "same"); out <- ok }()
	awaitGate(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.accounts["same"].waiters == 1 })
	cancel()
	select {
	case ok = <-out:
		if ok {
			t.Fatal("canceled cleanup acquired")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancel blocked")
	}
	g.mu.Lock()
	if g.accounts["same"] == nil || g.accounts["same"].waiters != 0 || !g.accounts["same"].held {
		t.Error("canceled waiter removed live holder")
	}
	g.mu.Unlock()
	release()
	idleGates(t, g)
}
func TestExactAccountGateBoundedCleanupSlotsAndShutdown(t *testing.T) {
	g := newAccountGateRegistry(1, 1)
	held, ok := g.tryAcquire("one")
	if !ok {
		t.Fatal("initial")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan bool, 2)
	for _, id := range []string{"two", "three"} {
		go func(id string) {
			r, ok := g.acquireCleanup(ctx, id)
			if ok {
				r()
			}
			done <- ok
		}(id)
	}
	awaitGate(t, func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.capacityWaiters == 1 && len(g.cleanupSlots) == 1
	})
	cancel()
	for i := 0; i < 2; i++ {
		select {
		case ok := <-done:
			if ok {
				t.Fatal("shutdown cleanup acquired")
			}
		case <-time.After(3 * time.Second):
			t.Fatal("shutdown waiter hung")
		}
	}
	held()
	idleGates(t, g)
}
func TestExactAccountGateConcurrentChurn(t *testing.T) {
	g := newAccountGateRegistry(16, 4)
	var wg sync.WaitGroup
	var mu sync.Mutex
	held := map[string]bool{}
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				name := fmt.Sprintf("acct:%d", (i+j)%32)
				release, ok := g.tryAcquire(name)
				if !ok {
					continue
				}
				mu.Lock()
				if held[name] {
					t.Errorf("two holders for %s", name)
				}
				held[name] = true
				mu.Unlock()
				mu.Lock()
				delete(held, name)
				mu.Unlock()
				release()
				release()
			}
		}(i)
	}
	wg.Wait()
	idleGates(t, g)
}

func TestExactAccountGateTrustedRevocationWaitsAndCompletes(t *testing.T) {
	q := farmWireStart(t, false)
	_, err := q.h.service.Join(town.Identity{AccountID: q.p.AccountID, SessionID: q.p.SessionID, DisplayName: q.p.Username}, "town-001")
	if err != nil {
		t.Fatal(err)
	}
	release, ok := q.h.accountGates.tryAcquire(q.p.AccountID)
	if !ok {
		t.Fatal("hold account")
	}
	defer release()
	revoked, err := q.auth.Logout(context.Background(), q.token)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { q.h.logout(revoked); close(done) }()
	awaitGate(t, func() bool {
		g := q.h.accountGates
		g.mu.Lock()
		defer g.mu.Unlock()
		e := g.accounts[q.p.AccountID]
		return e != nil && e.waiters == 1
	})
	if present, same := q.h.service.Membership(q.p.AccountID, q.p.SessionID); !present || !same {
		t.Fatal("revocation cleanup skipped gate")
	}
	q.call(t, "GET", protocol.RouteFarm, q.alt, "", 503)
	q.call(t, "GET", protocol.RouteFarm, q.otherToken, "", 200)
	release()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("trusted cleanup lost")
	}
	if present, _ := q.h.service.Membership(q.p.AccountID, q.p.SessionID); present {
		t.Fatal("revoked membership retained")
	}
	q.call(t, "GET", protocol.RouteFarm, q.alt, "", 200)
	idleGates(t, q.h.accountGates)
}

func TestExactAccountGateInputCleanupSeparatePriorityAndCancel(t *testing.T) {
	g := newAccountGateRegistry(1, 1)
	held, ok := g.tryAcquire("one")
	if !ok {
		t.Fatal("hold")
	}
	input := make(chan func(), 1)
	cleanup := make(chan func(), 1)
	go func() { r, _ := g.acquireInput(context.Background(), "one"); input <- r }()
	awaitGate(t, func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.accounts["one"].waiters == 1 && len(g.inputSlots) == 1 && len(g.cleanupSlots) == 0
	})
	go func() { r, _ := g.acquireCleanup(context.Background(), "one"); cleanup <- r }()
	awaitGate(t, func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.accounts["one"].waiters == 2 && g.accounts["one"].cleanupWaiters == 1 && len(g.cleanupSlots) == 1
	})
	held()
	select {
	case r := <-cleanup:
		if r == nil {
			t.Fatal("cleanup lost")
		}
		select {
		case <-input:
			t.Fatal("input bypassed held cleanup")
		default:
		}
		r()
	case <-input:
		t.Fatal("input bypassed cleanup priority")
	case <-time.After(3 * time.Second):
		t.Fatal("cleanup blocked by live-input slots")
	}
	select {
	case r := <-input:
		if r == nil {
			t.Fatal("input lost")
		}
		r()
	case <-time.After(3 * time.Second):
		t.Fatal("input blocked after cleanup")
	}
	idleGates(t, g)
	held, ok = g.tryAcquire("one")
	if !ok {
		t.Fatal("hold")
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { r, _ := g.acquireInput(ctx, "one"); input <- r }()
	awaitGate(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.accounts["one"].waiters == 1 })
	cancel()
	select {
	case r := <-input:
		if r != nil {
			r()
			t.Fatal("canceled input acquired")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("input context blocked")
	}
	held()
	idleGates(t, g)
}

func TestExactAccountGateCapacityCleanupPriorityOverInput(t *testing.T) {
	g := newAccountGateRegistry(1, 1)
	held, _ := g.tryAcquire("one")
	input := make(chan func(), 1)
	cleanup := make(chan func(), 1)
	go func() { r, _ := g.acquireInput(context.Background(), "two"); input <- r }()
	awaitGate(t, func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.capacityWaiters == 1 && g.capacityCleanupWaiters == 0
	})
	go func() { r, _ := g.acquireCleanup(context.Background(), "three"); cleanup <- r }()
	awaitGate(t, func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.capacityWaiters == 2 && g.capacityCleanupWaiters == 1
	})
	held()
	select {
	case r := <-cleanup:
		if r == nil {
			t.Fatal("cleanup lost")
		}
		r()
	case <-input:
		t.Fatal("capacity cleanup starved")
	case <-time.After(3 * time.Second):
		t.Fatal("capacity wait hung")
	}
	select {
	case r := <-input:
		if r == nil {
			t.Fatal("input lost")
		}
		r()
	case <-time.After(3 * time.Second):
		t.Fatal("input capacity wait hung")
	}
	idleGates(t, g)
}

func TestExactAccountGateFishingFarmCanceledInputTCP(t *testing.T) {
	q, _ := newFishingWire(t, false)
	c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	initial := farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
	sock := q.h.farmSocketFor(q.p)
	if sock == nil {
		t.Fatal("socket missing")
	}
	held, ok := q.h.accountGates.tryAcquire(q.p.AccountID)
	if !ok {
		t.Fatal("hold account")
	}
	defer held()
	farmSend(t, c, `{"type":"move","seq":1,"direction":"up"}`)
	awaitGate(t, func() bool {
		g := q.h.accountGates
		g.mu.Lock()
		defer g.mu.Unlock()
		e := g.accounts[q.p.AccountID]
		return e != nil && e.waiters == 1 && len(g.inputSlots) == 1
	})
	q.call(t, "GET", protocol.RouteFarm, q.otherToken, "", 200)
	sock.cancel()
	awaitGate(t, func() bool {
		g := q.h.accountGates
		g.mu.Lock()
		defer g.mu.Unlock()
		e := g.accounts[q.p.AccountID]
		return e != nil && e.waiters == 1 && e.cleanupWaiters == 1 && len(g.inputSlots) == 0
	})
	pose, e := q.h.farmMovement.service.MovementPose(sock.lease)
	if e != nil || pose.AckSeq != initial.AckSeq || pose.X != initial.X || pose.Y != initial.Y {
		t.Fatal("canceled queued input moved", e, pose)
	}
	held()
	awaitGate(t, func() bool { return q.h.farmSocketFor(q.p) == nil })
	state, rev := committedFishState(t, q)
	if rev != 0 || state.Player.X != initial.X || state.Player.Y != initial.Y {
		t.Fatal("canceled input persisted movement")
	}
	awaitGate(t, func() bool { g := q.h.accountGates; g.mu.Lock(); defer g.mu.Unlock(); return len(g.accounts) == 0 })
	idleGates(t, q.h.accountGates)
}

func TestExactAccountGateFishingShutdownDoesNotWaitOnHeldGate(t *testing.T) {
	q, _ := newFishingWire(t, false)
	c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	initial := farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
	held, ok := q.h.accountGates.tryAcquire(q.p.AccountID)
	if !ok {
		t.Fatal("hold account")
	}
	defer held()
	farmSend(t, c, `{"type":"move","seq":1,"direction":"up"}`)
	awaitGate(t, func() bool {
		g := q.h.accountGates
		g.mu.Lock()
		defer g.mu.Unlock()
		e := g.accounts[q.p.AccountID]
		return e != nil && e.waiters == 1
	})
	stopped := make(chan struct{})
	go func() { q.h.Close(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown blocked on canceled input/cleanup")
	}
	state, rev := committedFishState(t, q)
	if rev != 0 || state.Player.X != initial.X || state.Player.Y != initial.Y {
		t.Fatal("shutdown applied queued input")
	}
	if q.h.farmSocketFor(q.p) != nil {
		t.Fatal("generation-safe cleanup omitted")
	}
	held()
	idleGates(t, q.h.accountGates)
}

func TestExactAccountGateFishingTownCanceledInputTCP(t *testing.T) {
	q, _ := newFishingWire(t, true)
	farm := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	_ = farmReadPose(t, farm, func(farmservice.FarmPose) bool { return true })
	q.call(t, "POST", protocol.RouteTownJoin, q.token, `{"channel_id":"town-001"}`, 200)
	c := q.dial(t, protocol.RouteTownWS, q.token, "", 101)
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	_ = farmReadRaw(t, c, ctx)
	stop()
	q.h.mu.Lock()
	sock := q.h.sockets[q.p.AccountID]
	q.h.mu.Unlock()
	if sock == nil {
		t.Fatal("town socket missing")
	}
	initial, face, e := q.h.service.FishingPose(sock.lease)
	if e != nil {
		t.Fatal(e)
	}
	held, ok := q.h.accountGates.tryAcquire(q.p.AccountID)
	if !ok {
		t.Fatal("hold account")
	}
	defer held()
	farmSend(t, c, `{"type":"move","seq":1,"direction":"up"}`)
	awaitGate(t, func() bool {
		g := q.h.accountGates
		g.mu.Lock()
		defer g.mu.Unlock()
		e := g.accounts[q.p.AccountID]
		return e != nil && e.waiters == 1 && len(g.inputSlots) == 1
	})
	sock.cancel()
	awaitGate(t, func() bool {
		g := q.h.accountGates
		g.mu.Lock()
		defer g.mu.Unlock()
		e := g.accounts[q.p.AccountID]
		return e != nil && e.waiters == 1 && e.cleanupWaiters == 1 && len(g.inputSlots) == 0
	})
	pos, gotFace, e := q.h.service.FishingPose(sock.lease)
	if e != nil || pos != initial || gotFace != face {
		t.Fatal("canceled town input changed pose", e, pos, gotFace)
	}
	held()
	awaitGate(t, func() bool { q.h.mu.Lock(); defer q.h.mu.Unlock(); return q.h.sockets[q.p.AccountID] == nil })
	if _, _, e = q.h.service.FishingPose(sock.lease); e == nil {
		t.Fatal("canceled town lease retained")
	}
	awaitGate(t, func() bool { g := q.h.accountGates; g.mu.Lock(); defer g.mu.Unlock(); return len(g.accounts) == 0 })
	idleGates(t, q.h.accountGates)
}
