package server

import (
	"context"
	"strings"
	"sync"
	"time"
)

const (
	maxAccountGates          = 1024
	maxCleanupWaiters        = 128
	maxHTTPWaitersPerAccount = 2
)

// The registry contains only exact account IDs with a held gate or registered
// cleanup or authenticated input waiter. The mutex protects membership and waiter counts, never
// authentication, room/farm I/O or gameplay. No per-account worker exists.
type accountGateEntry struct {
	held           bool
	waiters        int
	cleanupWaiters int
	httpWaiters    int
	changed        chan struct{}
}
type accountGateRegistry struct {
	mu                     sync.Mutex
	accounts               map[string]*accountGateEntry
	capacity               int
	capacityWaiters        int
	capacityCleanupWaiters int
	capacityChanged        chan struct{}
	// Trusted cleanup and authenticated live input have separate wait budgets.
	// Excess callers wait for a slot with no per-account registry entry.
	cleanupSlots chan struct{}
	inputSlots   chan struct{}
}

func newAccountGateRegistry(capacity, cleanupWaiters int) *accountGateRegistry {
	capacity = max(1, min(maxAccountGates, capacity))
	cleanupWaiters = max(1, min(maxCleanupWaiters, cleanupWaiters))
	return &accountGateRegistry{accounts: make(map[string]*accountGateEntry), capacity: capacity, capacityChanged: make(chan struct{}), cleanupSlots: make(chan struct{}, cleanupWaiters), inputSlots: make(chan struct{}, townMaxConnections)}
}
func validGateAccount(account string) bool { return len(account) > 0 && len(account) <= 128 }

func (g *accountGateRegistry) newHeld(account string) *accountGateEntry {
	e := &accountGateEntry{held: true}
	g.accounts[strings.Clone(account)] = e
	return e
}

// Exact same-account concurrency and total capacity remain fail closed. A
// registered trusted cleanup gets priority over ordinary same-account tries;
// a cleanup waiting for capacity also has priority at actual saturation.
func (g *accountGateRegistry) tryAcquire(account string) (func(), bool) {
	if g == nil || !validGateAccount(account) {
		return nil, false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.accounts[account]; exists {
		return nil, false
	}
	if len(g.accounts) >= g.capacity || g.capacityWaiters > 0 {
		return nil, false
	}
	e := g.newHeld(account)
	return g.releaseFor(account, e), true
}

func (g *accountGateRegistry) notifyEntry(e *accountGateEntry) {
	close(e.changed)
	e.changed = make(chan struct{})
}
func (g *accountGateRegistry) removeIdle(account string, e *accountGateEntry) {
	// Called under g.mu. A live holder/waiter pins its exact entry.
	if !e.held && e.waiters == 0 && g.accounts[account] == e {
		delete(g.accounts, account)
		if g.capacityWaiters > 0 {
			close(g.capacityChanged)
			g.capacityChanged = make(chan struct{})
		}
	}
}
func (g *accountGateRegistry) releaseFor(account string, e *accountGateEntry) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			defer g.mu.Unlock()
			if g.accounts[account] != e || !e.held {
				return
			}
			e.held = false
			if e.waiters > 0 {
				g.notifyEntry(e)
			} else {
				g.removeIdle(account, e)
			}
		})
	}
}

// acquireCleanup is exclusively for trusted revoke/socket cleanup. Its
// caller supplies the owning server lifetime, not a canceled socket context.
func (g *accountGateRegistry) acquireCleanup(ctx context.Context, account string) (func(), bool) {
	return g.acquireWait(ctx, account, true)
}

// acquireInput preserves serialized move-before-fishing-cancel ordering,
// using a separate bounded wait budget (at most one pending move each live
// socket). Input never consumes trusted cleanup slots.
func (g *accountGateRegistry) acquireInput(ctx context.Context, account string) (func(), bool) {
	return g.acquireWait(ctx, account, false)
}
func (g *accountGateRegistry) notifyCapacity() {
	close(g.capacityChanged)
	g.capacityChanged = make(chan struct{})
}
func (g *accountGateRegistry) dropCapacityWait(cleanup bool) {
	g.capacityWaiters--
	if cleanup {
		g.capacityCleanupWaiters--
	}
	if len(g.accounts) < g.capacity && g.capacityWaiters > 0 {
		g.notifyCapacity()
	}
}
func (g *accountGateRegistry) dropEntryWait(account string, e *accountGateEntry, cleanup bool) {
	e.waiters--
	if cleanup {
		e.cleanupWaiters--
	}
	if !e.held && e.waiters > 0 {
		g.notifyEntry(e)
	}
	g.removeIdle(account, e)
}
func (g *accountGateRegistry) acquireWait(ctx context.Context, account string, cleanup bool) (func(), bool) {
	if g == nil || ctx == nil || !validGateAccount(account) || ctx.Err() != nil {
		return nil, false
	}
	slots := g.inputSlots
	if cleanup {
		slots = g.cleanupSlots
	}
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return nil, false
	}
	defer func() { <-slots }()
	g.mu.Lock()
	capacityWaiting := false
	for {
		if ctx.Err() != nil {
			if capacityWaiting {
				g.dropCapacityWait(cleanup)
			}
			g.mu.Unlock()
			return nil, false
		}
		if e := g.accounts[account]; e != nil {
			if capacityWaiting {
				g.dropCapacityWait(cleanup)
				capacityWaiting = false
			}
			if !e.held && e.waiters == 0 {
				e.held = true
				g.mu.Unlock()
				return g.releaseFor(account, e), true
			}
			e.waiters++
			if cleanup {
				e.cleanupWaiters++
			}
			if e.changed == nil {
				e.changed = make(chan struct{})
			}
			for {
				if ctx.Err() != nil {
					g.dropEntryWait(account, e, cleanup)
					g.mu.Unlock()
					return nil, false
				}
				if !e.held && (cleanup || e.cleanupWaiters == 0) {
					e.waiters--
					if cleanup {
						e.cleanupWaiters--
					}
					e.held = true
					g.mu.Unlock()
					return g.releaseFor(account, e), true
				}
				wake := e.changed
				g.mu.Unlock()
				select {
				case <-wake:
				case <-ctx.Done():
				}
				g.mu.Lock()
			}
		}
		if len(g.accounts) < g.capacity && (cleanup || g.capacityCleanupWaiters == 0) {
			// Reserve the slot before waking other waiters.
			e := g.newHeld(account)
			if capacityWaiting {
				g.dropCapacityWait(cleanup)
			}
			g.mu.Unlock()
			return g.releaseFor(account, e), true
		}
		if !capacityWaiting {
			g.capacityWaiters++
			if cleanup {
				g.capacityCleanupWaiters++
			}
			capacityWaiting = true
		}
		wake := g.capacityChanged
		g.mu.Unlock()
		select {
		case <-wake:
		case <-ctx.Done():
		}
		g.mu.Lock()
	}
}

// acquireTimeout queues only an already occupied exact account, with a
// bounded number of ordinary HTTP waiters and an absolute context deadline.
// It never competes for capacity with trusted cleanup or grants a new account
// slot while cleanup waits. Live socket input and cleanup retain priority.
func (g *accountGateRegistry) acquireTimeout(ctx context.Context, account string, timeout time.Duration) (func(), bool) {
	if g == nil || ctx == nil || !validGateAccount(account) || timeout <= 0 || ctx.Err() != nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	g.mu.Lock()
	e := g.accounts[account]
	if e == nil {
		if ctx.Err() != nil || len(g.accounts) >= g.capacity || g.capacityWaiters > 0 {
			g.mu.Unlock()
			return nil, false
		}
		e = g.newHeld(account)
		g.mu.Unlock()
		return g.releaseFor(account, e), true
	}
	// A new HTTP waiter must not pin a saturated entry while trusted
	// cleanup is waiting for another account slot.
	if e.httpWaiters >= maxHTTPWaitersPerAccount || g.cleanupCapacityBlocked() {
		g.mu.Unlock()
		return nil, false
	}
	e.httpWaiters++
	e.waiters++
	if e.changed == nil {
		e.changed = make(chan struct{})
	}
	for {
		// A cleanup may have registered after this HTTP waiter. Drop the
		// ordinary wait before re-acquiring the held entry; the final
		// waiter removal frees its slot and wakes the capacity queue.
		if ctx.Err() != nil || g.cleanupCapacityBlocked() {
			e.httpWaiters--
			g.dropEntryWait(account, e, false)
			g.mu.Unlock()
			return nil, false
		}
		if !e.held && e.waiters == e.httpWaiters {
			e.httpWaiters--
			e.waiters--
			e.held = true
			g.mu.Unlock()
			return g.releaseFor(account, e), true
		}
		wake := e.changed
		g.mu.Unlock()
		select {
		case <-wake:
		case <-ctx.Done():
		}
		g.mu.Lock()
	}
}

// Caller holds g.mu. Priority is needed only at actual saturation: if a
// free slot already exists, capacity cleanup will be able to reserve it,
// while tryAcquire still refuses new accounts until capacity waiters resolve.
func (g *accountGateRegistry) cleanupCapacityBlocked() bool {
	return len(g.accounts) >= g.capacity && g.capacityCleanupWaiters > 0
}
