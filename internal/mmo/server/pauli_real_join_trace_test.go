package server

import (
	"database/sql"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/persistv2"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// Diagnostic only, no goroutine ID tricks or instrumentation in the runtime.
// Stack attribution uses concrete synchronous call sites. Asynchronous
// scheduled impact/checkpoint and direct test witnesses are separate labels;
// never attribute all process-wide joins to a request.
type pauliRealJoinTrace struct {
	inner  persistv2.Codec
	phase  atomic.Pointer[string]
	mu     sync.Mutex
	counts map[string]int
}

func (c *pauliRealJoinTrace) Split(raw []byte) (persistv2.Projection, error) {
	return c.inner.Split(raw)
}
func (c *pauliRealJoinTrace) Join(p persistv2.Projection) ([]byte, error) {
	route, operation := pauliRealJoinCaller()
	if route == "GET.farm.conditional" {
		if phase := c.phase.Load(); phase != nil {
			route += "." + *phase
		}
	}
	c.mu.Lock()
	c.counts[route+"/"+operation]++
	c.mu.Unlock()
	return c.inner.Join(p)
}
func (c *pauliRealJoinTrace) setPhase(s string) {
	if c != nil {
		c.phase.Store(&s)
	}
}
func (c *pauliRealJoinTrace) report(t *testing.T) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var keys []string
	total := 0
	for k, n := range c.counts {
		keys = append(keys, k)
		total += n
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Logf("JOIN_TRACE %s=%d", k, c.counts[k])
	}
	t.Logf("JOIN_TRACE total=%d", total)
}
func pauliRealJoinCaller() (route, op string) {
	var pcs [48]uintptr
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs[:])])
	var names []string
	for {
		f, more := frames.Next()
		names = append(names, f.Function)
		if !more {
			break
		}
	}
	has := func(s string) bool {
		for _, v := range names {
			if strings.Contains(v, s) {
				return true
			}
		}
		return false
	}
	op = "unknown"
	if has("storage.(*Postgres).splitCanonical") {
		op = "write-roundtrip"
	} else if has("storage.(*Postgres).joinProjection") {
		op = "canonical-read"
	}
	switch {
	case has("storage.(*Postgres).MigrateFarmV2"):
		route = "fixture.migrate"
	case has("farmservice.(*Service).ArmAction"):
		route = "POST.action.arm"
	case has("farmservice.(*Service).ReleaseAction"):
		route = "POST.action.release"
	case has("farmservice.(*Service).StatusAction"):
		route = "POST.action.status"
	case has("farmservice.(*Service).CancelAction"):
		route = "POST.action.cancel"
	case has("farmservice.(*Service).commitDueAction"):
		route = "worker.impact"
	case has("server.(*TownHTTP).commandInMode") || has("farmservice.(*Service).commandForSession"):
		route = "POST.farm.commands"
	case has("server.(*TownHTTP).readConditionalInMode") || has("farmservice.(*Service).ReadConditionalBeforeSync"):
		route = "GET.farm.conditional"
	case has("server.(*TownHTTP).readInMode") || has("farmservice.(*Service).ReadBeforeSync") || has("server.farmAdapter.Read"):
		route = "GET.farm.legacy"
	case has("server.(*TownHTTP).serveFarmSocket"):
		route = "WS.connect"
	case has("server.(*TownHTTP).runFarmCheckpoints"):
		route = "worker.checkpoint"
	case has("server.(*TownHTTP).runFarmTicks"):
		route = "worker.tick"
	case has("server.pauliRealSizes"):
		route = "witness.size"
	case has("server.(*mixedRun).snapshot"):
		route = "witness.action"
	case has("server.testPostgresStorageWriters"):
		route = "fixture.direct"
	default:
		// Summarize only Go functions (no credentials, request bodies or state).
		var relevant []string
		for _, v := range names {
			if strings.Contains(v, "/internal/mmo/") {
				relevant = append(relevant, v[strings.LastIndex(v, "/")+1:])
			}
		}
		route = fmt.Sprintf("unclassified[%s]", strings.Join(relevant, "|"))
	}
	return
}

// Trace-only phase barriers permit synchronous GET stack attribution to
// requested init/hit separately. Timing is deliberately not mixed with the
// uninstrumented comparative results; a natural clock miss may join and is
// counted by the actual returned full response, not hidden.
func pauliTraceReadPhase(t *testing.T, q *mixedRun, db *sql.DB, ps []*mixedPlayer, trace *pauliRealJoinTrace) []pauliRealToken {
	t.Helper()
	tokens := make([]pauliRealToken, len(ps))
	var gameBefore, totalBefore, gameAfter, totalAfter int64
	if e := db.QueryRowContext(q.ctx, storageWriterReceiptCounts).Scan(&gameBefore, &totalBefore); e != nil {
		t.Fatal(e)
	}
	for round := 0; round < 10; round++ {
		begin := time.Now()
		for _, phase := range []string{"init", "hit-request"} {
			trace.setPhase(phase)
			var wg sync.WaitGroup
			for i, p := range ps {
				wg.Add(1)
				go func(i int, p *mixedPlayer) {
					defer wg.Done()
					prior := tokens[i]
					request := protocol.FarmViewInit
					if phase == "hit-request" {
						request = prior.token
					}
					next, hit, n, d, e := pauliRealGET(q, p, request)
					if e != nil {
						t.Error(e)
						return
					}
					if phase == "init" {
						if hit {
							t.Error("init returned hit")
							return
						}
						q.m.duration("trace.full_get_ms", d)
						q.m.sample("trace.full_bytes", float64(n))
					} else if hit {
						if next.revision != prior.revision || !next.cursor.Equal(prior.cursor) {
							t.Error("hit anchor drift")
							return
						}
						q.m.duration("trace.valid_hit_ms", d)
					} else {
						if next.revision == prior.revision && next.cursor.Equal(prior.cursor) {
							t.Error("same anchor miss")
							return
						}
						q.m.count("trace.natural_clock_miss")
						q.m.duration("trace.natural_clock_miss_ms", d)
					}
					tokens[i] = next
				}(i, p)
			}
			wg.Wait()
		}
		if d := 750*time.Millisecond - time.Since(begin); d > 0 {
			time.Sleep(d)
		}
	}
	trace.setPhase("other")
	if e := db.QueryRowContext(q.ctx, storageWriterReceiptCounts).Scan(&gameAfter, &totalAfter); e != nil || gameBefore != gameAfter {
		t.Fatal("trace read created gameplay receipt")
	}
	t.Logf("TRACE_READ_INTERNAL_RECEIPTS delta=%d", totalAfter-totalBefore)
	return tokens
}
