package server

import (
	"context"
	"testing"
	"time"
)

// At global saturation, a waiting trusted cleanup for a DIFFERENT account
// must not be overtaken/pinned by newly queued ordinary HTTP commands.
func TestPauliGateCapacityCleanupBeforeHTTP(t *testing.T) {
	for _, queuedBeforeCleanup := range []bool{false, true} {
		name := "after_cleanup_waits"
		if queuedBeforeCleanup {
			name = "already_queued"
		}
		t.Run(name, func(t *testing.T) {
			g := newAccountGateRegistry(1, 1)
			held, ok := g.tryAcquire("a")
			if !ok {
				t.Fatal("initial gate")
			}
			defer held()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			httpDone := make(chan func(), 1)
			cleanDone := make(chan func(), 1)
			startHTTP := func() { go func() { r, _ := g.acquireTimeout(ctx, "a", time.Second); httpDone <- r }() }
			startClean := func() { go func() { r, _ := g.acquireCleanup(ctx, "b"); cleanDone <- r }() }
			waitHTTP := func() {
				deadline := time.NewTimer(time.Second)
				defer deadline.Stop()
				for {
					g.mu.Lock()
					n := g.accounts["a"].httpWaiters
					g.mu.Unlock()
					if n == 1 {
						return
					}
					select {
					case r := <-httpDone:
						if r != nil {
							r()
							t.Fatal("HTTP passed held gate")
						}
						httpDone <- nil
						return
					case <-deadline.C:
						t.Fatal("HTTP admission never resulted")
					case <-time.After(time.Millisecond):
					}
				}
			}
			waitClean := func() {
				awaitGate(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.capacityCleanupWaiters == 1 })
			}
			if queuedBeforeCleanup {
				startHTTP()
				waitHTTP()
				startClean()
				waitClean()
			} else {
				startClean()
				waitClean()
				startHTTP()
				waitHTTP()
			}
			held()
			// If HTTP is rejected, cleanup succeeds. An HTTP grant cannot
			// happen before cleanup has had a chance to obtain capacity.
			select {
			case r := <-httpDone:
				if r != nil {
					r()
					t.Fatal("ordinary HTTP pinned saturated account ahead of trusted cleanup")
				}
				select {
				case r := <-cleanDone:
					if r == nil {
						t.Fatal("cleanup rejected")
					}
					r()
				case <-ctx.Done():
					t.Fatal("cleanup blocked")
				}
			case r := <-cleanDone:
				if r == nil {
					t.Fatal("cleanup rejected")
				}
				r()
				select {
				case h := <-httpDone:
					if h != nil {
						h()
					}
				case <-ctx.Done():
					t.Fatal("HTTP not resolved")
				}
			case <-ctx.Done():
				t.Fatal("neither waiter resolved")
			}
			idleGates(t, g)
		})
	}
}
