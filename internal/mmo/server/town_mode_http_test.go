package server

import (
	"bytes"
	"container/heap"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
)

type wirePathNode struct {
	prev      world.Vec
	direction protocol.Direction
}
type wirePathItem struct {
	pos    world.Vec
	cost   int
	remain float64
	order  int
}
type wirePathQueue []wirePathItem

func (q wirePathQueue) Len() int { return len(q) }
func (q wirePathQueue) Less(i, j int) bool {
	a, b := q[i], q[j]
	fa, fb := float64(a.cost)+a.remain, float64(b.cost)+b.remain
	if fa != fb {
		return fa < fb
	}
	if a.remain != b.remain {
		return a.remain < b.remain
	}
	return a.order < b.order
}
func (q wirePathQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *wirePathQueue) Push(v any)   { *q = append(*q, v.(wirePathItem)) }
func (q *wirePathQueue) Pop() any     { old := *q; x := old[len(old)-1]; *q = old[:len(old)-1]; return x }

// A* over actual swept cardinal edges at the 5.25px authoritative lattice.
// The estimate orders QA input exploration only, never overrides collision.
// Bounding visited states and using the authored target avoids repeatedly
// breadth-first scanning the full town under race-instrumented CI.
func townWirePath(t *testing.T, start, target world.Vec, goal func(world.Vec) bool) []protocol.Direction {
	t.Helper()
	nav := town.RiverNavigator{}
	if goal(start) {
		return nil
	}
	heuristic := func(p world.Vec) float64 { return (math.Abs(p.X-target.X) + math.Abs(p.Y-target.Y)) / town.StepPixels }
	queue := &wirePathQueue{{pos: start, remain: heuristic(start)}}
	previous := map[world.Vec]wirePathNode{start: {}}
	costs := map[world.Vec]int{start: 0}
	dirs := []protocol.Direction{protocol.DirectionUp, protocol.DirectionLeft, protocol.DirectionRight, protocol.DirectionDown}
	order := 0
	for queue.Len() > 0 && len(costs) <= 70000 {
		item := heap.Pop(queue).(wirePathItem)
		if costs[item.pos] != item.cost {
			continue
		}
		if goal(item.pos) {
			var reverse []protocol.Direction
			for next := item.pos; next != start; {
				edge := previous[next]
				reverse = append(reverse, edge.direction)
				next = edge.prev
			}
			path := make([]protocol.Direction, len(reverse))
			for j := range reverse {
				path[j] = reverse[len(reverse)-1-j]
			}
			return path
		}
		for _, d := range dirs {
			next := nav.Step(item.pos, d)
			if next == item.pos {
				continue
			}
			cost := item.cost + 1
			if old, ok := costs[next]; ok && old <= cost {
				continue
			}
			previous[next] = wirePathNode{item.pos, d}
			costs[next] = cost
			order++
			heap.Push(queue, wirePathItem{next, cost, heuristic(next), order})
		}
	}
	t.Fatal("authored town venue unreachable by real swept edges")
	return nil
}

type townWireObservation struct {
	peer protocol.TownPeer
	tick uint64
}

// QA uses a client-like receive pump so delayed planning/HTTP work cannot
// leave stale snapshots queued in the TCP stream or miss a heartbeat.
type townWireObserver struct {
	conn   *websocket.Conn
	latest chan townWireObservation
	done   chan struct{}
	err    error // written only before done closes
}

func newTownWireObserver(c *websocket.Conn, actor string) *townWireObserver {
	o := &townWireObserver{conn: c, latest: make(chan townWireObservation, 1), done: make(chan struct{})}
	go func() {
		defer close(o.done)
		for {
			typ, raw, err := c.Read(context.Background())
			if err != nil {
				o.err = err
				return
			}
			if typ != websocket.MessageText {
				o.err = fmt.Errorf("non-text town snapshot")
				return
			}
			var snap protocol.TownSnapshot
			if err = json.Unmarshal(raw, &snap); err != nil {
				o.err = err
				return
			}
			for _, peer := range snap.Peers {
				if peer.PublicActorID != actor {
					continue
				}
				select {
				case <-o.latest:
				default:
				}
				select {
				case o.latest <- townWireObservation{peer, snap.ServerTick}:
				default:
				}
				break
			}
		}
	}()
	return o
}
func (o *townWireObserver) next(t *testing.T, ctx context.Context) townWireObservation {
	t.Helper()
	select {
	case p := <-o.latest:
		return p
	case <-o.done:
		t.Fatal("town route socket closed", o.err)
	case <-ctx.Done():
		t.Fatal("town route snapshot deadline", ctx.Err())
	}
	return townWireObservation{}
}
func (o *townWireObserver) waitClosed(t *testing.T) {
	t.Helper()
	select {
	case <-o.done:
	case <-time.After(3 * time.Second):
		t.Fatal("town observer did not see socket close")
	}
}

// Use observed WS snapshots to steer the real actor. Long runs stop one step
// early; narrow turns pulse a cardinal input and wait for fresh stationary
// snapshots. A latest-only receive pump prevents stale-idle oscillation.
// No fake actor assignment, server tick advance, or timing changes.
func walkTownWire(t *testing.T, o *townWireObserver, seq *uint64, target world.Vec, goal func(world.Vec) bool) protocol.TownPeer {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 75*time.Second)
	defer stop()
	send := func(d protocol.Direction) {
		(*seq)++
		farmSend(t, o.conn, fmt.Sprintf(`{"type":"move","seq":%d,"direction":%q}`, *seq, d))
	}
	posOf := func(p townWireObservation) world.Vec { return world.Vec{X: p.peer.X, Y: p.peer.Y} }
	settle := func(from townWireObservation) townWireObservation {
		send(protocol.DirectionStop)
		sent := time.Now()
		var old world.Vec
		stable := 0
		for {
			p := o.next(t, ctx)
			if p.tick <= from.tick {
				continue
			}
			pos := posOf(p)
			if p.peer.Motion != protocol.MotionIdle {
				stable = 0
				continue
			}
			if stable == 0 || pos != old {
				stable = 1
				old = pos
			} else {
				stable++
			}
			if stable >= 2 && time.Since(sent) >= 100*time.Millisecond {
				return p
			}
		}
	}
	p := o.next(t, ctx)
	if p.peer.Motion != protocol.MotionIdle {
		p = settle(p)
	}
	recent := make([]string, 0, 8)
	for turns := 0; turns < 240; turns++ {
		start := posOf(p)
		if goal(start) {
			return p.peer
		}
		path := townWirePath(t, start, target, goal)
		if len(path) == 0 {
			return p.peer
		}
		direction := path[0]
		run := 1
		for run < len(path) && path[run] == direction {
			run++
		}
		if len(recent) == 8 {
			recent = recent[1:]
		}
		recent = append(recent, fmt.Sprintf("(%.2f,%.2f) %s×%d", start.X, start.Y, direction, run))
		send(direction)
		if run <= 3 {
			// With 20Hz server ticks and 10Hz snapshots, reading only snapshots
			// cannot reliably execute an odd single-step turn. A short real input
			// pulse followed by stable idle observation resolves narrow turns.
			time.Sleep(time.Duration(run)*50*time.Millisecond + 5*time.Millisecond)
			p = settle(p)
			continue
		}
		begin, refresh := time.Now(), time.Now()
		threshold := float64(run-1) * town.StepPixels
		for {
			p = o.next(t, ctx)
			if goal(posOf(p)) || world.Dist2(start, posOf(p)) >= threshold*threshold || time.Since(begin) > 500*time.Millisecond && p.peer.Motion == protocol.MotionIdle {
				break
			}
			if time.Since(refresh) > 750*time.Millisecond {
				send(direction)
				refresh = time.Now()
			}
		}
		p = settle(p)
	}
	t.Fatalf("town route could not converge using actual input; recent %v", recent)
	return protocol.TownPeer{}
}

func modeCommand(n int, rev int64, kind, payload string) string {
	return fmt.Sprintf(`{"request_id":"12345678-1234-4abc-8def-%012x","expected_revision":%d,"type":%q,"payload":%s}`, n, rev, kind, payload)
}
func modeFarmState(t *testing.T, q *farmWireHarness) (storage.Snapshot, *r.State) {
	t.Helper()
	q.repo.mu.Lock()
	snap := farmWireCloneSnapshot(q.repo.farms[q.p.FarmID])
	q.repo.mu.Unlock()
	state, err := domain.Decode(domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data})
	if err != nil {
		t.Fatal(err)
	}
	return snap, state
}

func TestTownModeActualWireTradeJournalReplayAndReturn(t *testing.T) {
	q := farmWireStart(t, true)
	buy := modeCommand(1, 0, "town_trade", `{"mode":"buy","item_id":0,"quantity":2}`)
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, modeCommand(2, 0, "sow", `{"row":61,"col":97,"crop_id":0}`), 403) // no live farm
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, buy, 403)                                                         // no live town
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, modeCommand(3, 0, "resident_pin", `{"offer_id":"unknown","pinned":true}`), 403)
	farm := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	gatePose := farmReadPose(t, farm, func(farmservice.FarmPose) bool { return true })
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, buy, 403)
	var joined protocol.JoinResponse
	if err := json.Unmarshal(q.call(t, "POST", protocol.RouteTownJoin, q.token, `{"channel_id":"town-001"}`, 200), &joined); err != nil || joined.PublicActorID == "" {
		t.Fatal("invalid join")
	}
	farmWaitClosed(t, farm)
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, buy, 403) // reservation isn't a connected lease
	time.Sleep(400 * time.Millisecond)                               // allow ordinary account rate budget to refill
	tc, townGen := q.dialBoundTown(t, q.token)
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, buy, 403)
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, buy, 403, testGeneration(protocol.TownGenerationHeader, townGen+1))
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, buy, 403, testGeneration(protocol.FarmGenerationHeader, gatePose.Generation))
	time.Sleep(300 * time.Millisecond)
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, buy, 400, testGeneration(protocol.TownGenerationHeader, townGen)) // spawn is not a counter
	q.call(t, "POST", protocol.RouteFarmCommands, q.alt, buy, 403)
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, modeCommand(4, 0, "sow", `{"row":56,"col":98,"crop_id":0}`), 403)
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, modeCommand(5, 0, "furniture_buy", `{"decor":"rug"}`), 400, testGeneration(protocol.TownGenerationHeader, townGen)) // disabled online
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, modeCommand(6, 0, "town_trade", `{"mode":"buy","item_id":0,"quantity":2,"x":136,"y":200}`), 400)                    // no client pose

	// Resolve actual authored seed-shop approach; never set the actor's position.
	var target world.Vec
	found := false
	for _, v := range rc.Active().Town.Fixtures {
		if v.Service == "seed_shop" && v.Approach != nil {
			target = r.At(v.Approach[0], v.Approach[1]).Center()
			found = true
			break
		}
	}
	if !found {
		t.Fatal("missing seed service")
	}
	q.repo.mu.Lock()
	frameReads, frameCommits := q.repo.reads, q.repo.commits
	q.repo.mu.Unlock()
	var seq uint64
	townObserver := newTownWireObserver(tc, joined.PublicActorID)
	reached := walkTownWire(t, townObserver, &seq, target, func(v world.Vec) bool { return world.Dist2(v, target) <= 64 })
	t.Logf("real town WS reached seed shop approach from spawn: (%.2f,%.2f), target (%.2f,%.2f)", reached.X, reached.Y, target.X, target.Y)
	q.repo.mu.Lock()
	unchangedFrames := q.repo.reads == frameReads && q.repo.commits == frameCommits
	q.repo.mu.Unlock()
	if !unchangedFrames {
		t.Fatal("town movement performed farm DB work per frame")
	}
	before, state := modeFarmState(t, q)
	replacement := strings.Repeat("D", 43)
	q.auth.mu.Lock()
	q.auth.users[replacement] = q.p
	q.auth.mu.Unlock()
	q.call(t, "POST", protocol.RouteFarmCommands, replacement, buy, 403, testGeneration(protocol.TownGenerationHeader, townGen))
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, buy, 403)
	item := r.SeedItem(r.CropWheat)
	coins, qty := state.Coins, state.BagQty(item)
	q.repo.mu.Lock()
	q.repo.failCommit = true
	q.repo.mu.Unlock()
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, buy, 503, testGeneration(protocol.TownGenerationHeader, townGen))
	q.repo.mu.Lock()
	q.repo.failCommit = false
	q.repo.mu.Unlock()
	failed, _ := modeFarmState(t, q)
	if failed.Revision != before.Revision || !bytes.Equal(failed.Data, before.Data) {
		t.Fatal("failed town DB action changed durable candidate")
	}
	if present, same := q.h.service.Membership(q.p.AccountID, q.p.SessionID); !present || !same {
		t.Fatal("failed town action removed live membership")
	}

	// Second account joins through a trusted isolated gate fixture. Block
	// A's actual HTTP transaction after mutation/pose capture and prove B's
	// town WS continues moving while A cannot concurrently switch mode.
	q.repo.mu.Lock()
	bSnap := farmWireCloneSnapshot(q.repo.farms[q.other.FarmID])
	q.repo.mu.Unlock()
	bGate, err := domain.CheckpointPose(context.Background(), domain.Farm{SchemaVersion: bSnap.SchemaVersion, LastSimulatedAt: bSnap.LastSimulatedAt, Data: bSnap.Data}, r.FarmTownGate().Center())
	if err != nil {
		t.Fatal("second QA gate fixture", err)
	}
	q.repo.mu.Lock()
	bSnap.Data = bGate.Data
	q.repo.farms[q.other.FarmID] = bSnap
	q.repo.mu.Unlock()
	bFarm := q.dial(t, protocol.RouteFarmWS, q.otherToken, "", 101)
	_ = farmReadPose(t, bFarm, func(farmservice.FarmPose) bool { return true })
	var bJoined protocol.JoinResponse
	if err = json.Unmarshal(q.call(t, "POST", protocol.RouteTownJoin, q.otherToken, `{"channel_id":"town-001"}`, 200), &bJoined); err != nil {
		t.Fatal(err)
	}
	farmWaitClosed(t, bFarm)
	bTown := q.dial(t, protocol.RouteTownWS, q.otherToken, "", 101)
	bRead := func(predicate func(protocol.TownPeer) bool) protocol.TownPeer {
		t.Helper()
		readCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		for {
			var snap protocol.TownSnapshot
			if e := json.Unmarshal(farmReadRaw(t, bTown, readCtx), &snap); e != nil {
				t.Fatal(e)
			}
			for _, peer := range snap.Peers {
				if peer.PublicActorID == bJoined.PublicActorID && predicate(peer) {
					return peer
				}
			}
		}
	}
	bFirst := bRead(func(protocol.TownPeer) bool { return true })
	release, entered := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	q.repo.mu.Lock()
	q.repo.blockApply, q.repo.blockEntered = release, entered
	q.repo.mu.Unlock()
	type commandHTTPResult struct {
		status int
		raw    []byte
		err    error
	}
	commandDone := make(chan commandHTTPResult, 1)
	go func() {
		ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		req, e := http.NewRequestWithContext(ctx, "POST", q.url+protocol.RouteFarmCommands, strings.NewReader(buy))
		if e != nil {
			commandDone <- commandHTTPResult{err: e}
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+q.token)
		req.Header.Set(protocol.TownGenerationHeader, testGeneration(protocol.TownGenerationHeader, townGen).value)
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			commandDone <- commandHTTPResult{err: e}
			return
		}
		defer resp.Body.Close()
		body, e := io.ReadAll(io.LimitReader(resp.Body, 65536))
		commandDone <- commandHTTPResult{status: resp.StatusCode, raw: body, err: e}
	}()
	select {
	case <-entered:
	case <-time.After(6 * time.Second):
		t.Fatal("town command did not reach blocked SQL boundary")
	}
	farmSend(t, bTown, `{"type":"move","seq":1,"direction":"down"}`)
	bMoved := bRead(func(p protocol.TownPeer) bool { return p.Y > bFirst.Y })
	if bMoved.Y <= bFirst.Y {
		t.Fatal("other town actor blocked by DB")
	}
	farmSend(t, bTown, `{"type":"move","seq":2,"direction":"stop"}`)
	q.call(t, "POST", protocol.RouteLogout, q.token, "", 503)
	q.call(t, "GET", protocol.RouteMe, q.token, "", 200) // busy logout did not revoke bearer
	q.call(t, "POST", protocol.RouteTownLeave, q.token, "{}", 503)
	q.call(t, "POST", protocol.RouteTownJoin, q.token, `{"channel_id":"town-001"}`, 503)
	q.dial(t, protocol.RouteFarmWS, q.token, "", 503)
	select {
	case <-commandDone:
		t.Fatal("command escaped blocked transaction")
	default:
	}
	unblock()
	var first []byte
	select {
	case result := <-commandDone:
		if result.err != nil || result.status != 200 {
			t.Fatal("unblocked trade failed", result.status, result.err)
		}
		first = result.raw
	case <-time.After(5 * time.Second):
		t.Fatal("unblocked town trade stalled")
	}
	_ = bTown.CloseNow()
	t.Log("second town actor moved while first trade was blocked in repository; same-account mode handoff rejected")

	var response protocol.CommandResponse
	var result domain.Result
	if err := json.Unmarshal(first, &response); err != nil || json.Unmarshal(response.Result, &result) != nil || response.Revision != 1 || result.Commerce == nil || result.Commerce.UnitPrice != 200 || result.Commerce.CoinDelta != -400 || result.Quantity != 2 {
		t.Fatal("wrong native trade receipt")
	}
	after, st := modeFarmState(t, q)
	gate := world.Vec{X: gatePose.X, Y: gatePose.Y}
	if after.Revision != 1 || st.Player != gate || st.InTown() || st.TownVisit != nil || st.InInterior() || st.Coins != coins-400 || st.BagQty(item) != qty+2 || !st.ResidentMet("lien") {
		t.Fatal("town trade leaked temporary mode/pose or wrong economics")
	}
	if replay := q.call(t, "POST", protocol.RouteFarmCommands, q.alt, buy, 200); !bytes.Equal(first, replay) {
		t.Fatal("owner receipt did not replay across session")
	}
	q.call(t, "POST", protocol.RouteFarmCommands, q.alt, modeCommand(1, 0, "town_trade", `{"mode":"buy","item_id":0,"quantity":1}`), 409)
	q.call(t, "POST", protocol.RouteFarmCommands, q.alt, modeCommand(7, 1, "town_trade", `{"mode":"buy","item_id":0,"quantity":1}`), 403)
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, modeCommand(8, 0, "town_trade", `{"mode":"buy","item_id":0,"quantity":1}`), 409)
	offers := st.ResidentOffers()
	if len(offers) == 0 {
		t.Fatal("genuine counter did not unlock journal offer")
	}
	o := offers[0]
	pin := modeCommand(9, 1, "resident_pin", fmt.Sprintf(`{"offer_id":%q,"pinned":%t}`, o.ID, !o.Pinned))
	journal := q.call(t, "POST", protocol.RouteFarmCommands, q.token, pin, 200, testGeneration(protocol.TownGenerationHeader, townGen))
	journalSnap, journalState := modeFarmState(t, q)
	if journalSnap.Revision != 2 || journalState.Player != gate || journalState.InTown() || journalState.TownVisit != nil {
		t.Fatal("journal in town leaked mode/pose")
	}
	// New town-only action after a disconnected lease cannot be admitted.
	_ = tc.CloseNow()
	deadline := time.Now().Add(time.Second)
	for {
		q.h.mu.Lock()
		sock := q.h.sockets[q.p.AccountID]
		q.h.mu.Unlock()
		if sock == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("town socket cleanup stuck")
		}
		time.Sleep(time.Millisecond)
	}
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, modeCommand(10, 2, "town_trade", `{"mode":"buy","item_id":0,"quantity":1}`), 403)
	if replay := q.call(t, "POST", protocol.RouteFarmCommands, q.token, buy, 200); !bytes.Equal(first, replay) {
		t.Fatal("receipt replay needed a live lease")
	}
	tc2, townGen2 := q.dialBoundTown(t, q.token)
	if townGen2 == townGen {
		t.Fatal("town generation reused")
	}
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, modeCommand(13, 2, "resident_pin", fmt.Sprintf(`{"offer_id":%q,"pinned":%t}`, o.ID, o.Pinned)), 403, testGeneration(protocol.TownGenerationHeader, townGen))
	seq = 0
	returnObserver := newTownWireObserver(tc2, joined.PublicActorID)
	returned := walkTownWire(t, returnObserver, &seq, r.TownExit().Center(), r.TownPortalReach)
	t.Logf("real town WS walked to actual exit (%.2f,%.2f)", returned.X, returned.Y)
	q.call(t, "POST", protocol.RouteTownLeave, q.token, "{}", 204)
	returnObserver.waitClosed(t)
	reopened := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	restored := farmReadPose(t, reopened, func(farmservice.FarmPose) bool { return true })
	if restored.X != gate.X || restored.Y != gate.Y || restored.Revision != 2 {
		t.Fatal("private gate/revision not restored")
	}
	if replay := q.call(t, "POST", protocol.RouteFarmCommands, q.alt, buy, 200); !bytes.Equal(first, replay) {
		t.Fatal("town receipt failed after mode handoff")
	}
	if replay := q.call(t, "POST", protocol.RouteFarmCommands, q.token, pin, 200); !bytes.Equal(journal, replay) {
		t.Fatal("journal receipt failed after mode handoff")
	}
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, modeCommand(11, 2, "town_trade", `{"mode":"buy","item_id":0,"quantity":1}`), 403)
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, modeCommand(12, 2, "resident_pin", fmt.Sprintf(`{"offer_id":%q,"pinned":%t}`, o.ID, o.Pinned)), 200, testGeneration(protocol.FarmGenerationHeader, restored.Generation))
	end, finish := modeFarmState(t, q)
	if end.Revision != 3 || finish.Player != gate || finish.InTown() || finish.TownVisit != nil || finish.Coins != coins-400 || finish.BagQty(item) != qty+2 {
		t.Fatal("mode replay or journal changed trade twice")
	}
}
