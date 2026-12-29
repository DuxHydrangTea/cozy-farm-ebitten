package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
)

func indoorRegistry(t *testing.T) {
	t.Helper()
	before := rc.Active()
	pack, err := rc.LoadDir("../../../content/river")
	if err != nil {
		t.Fatal(err)
	}
	if err = rc.Activate(pack); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := rc.Activate(before); err != nil {
			t.Error(err)
		}
	})
}
func indoorCall(t *testing.T, q *farmWireHarness, method, path, token, header, gen, body string, want int) []byte {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, method, q.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if header != "" {
		req.Header.Set(header, gen)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != want {
		t.Fatalf("%s: got %d want %d: %.300s", path, res.StatusCode, want, raw)
	}
	return raw
}
func indoorRead(t *testing.T, c *websocket.Conn, pred func(protocol.IndoorPose) bool) protocol.IndoorPose {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	for {
		raw := farmReadRaw(t, c, ctx)
		var p protocol.IndoorPose
		if err := json.Unmarshal(raw, &p); err != nil || p.Type != "indoor_pose" || p.RoomID != "river.main-house" || p.Generation == 0 {
			t.Fatal("invalid private frame", string(raw), err)
		}
		for _, key := range []string{"account_id", "farm_id", "session_id", "epoch", "stock", "lease", "peer"} {
			if bytes.Contains(raw, []byte(key)) {
				t.Fatal("private metadata in frame", key)
			}
		}
		if pred(p) {
			return p
		}
	}
}
func indoorGen(v uint64) string { return fmt.Sprint(v) }
func indoorRev(v int64) string  { return fmt.Sprintf(`{"expected_revision":%d}`, v) }
func indoorStateFarm(t *testing.T, q *farmWireHarness) (domain.Farm, *r.State, int64) {
	t.Helper()
	s, st := modeFarmState(t, q)
	return domain.Farm{SchemaVersion: s.SchemaVersion, LastSimulatedAt: s.LastSimulatedAt, Data: s.Data}, st, s.Revision
}
func indoorFixtureNearDoor(t *testing.T, q *farmWireHarness) (world.Vec, protocol.Direction) {
	t.Helper()
	f, st, _ := indoorStateFarm(t, q)
	door := st.Objects[0].Door().Center()
	// Use a verified virgin checkpoint outside the doorstep, then require
	// genuine cardinal WS movement for entry. No calls to runtime actor setters.
	for _, v := range []struct {
		delta world.Vec
		dir   protocol.Direction
	}{
		{world.Vec{X: -10.5}, protocol.DirectionRight}, {world.Vec{X: 10.5}, protocol.DirectionLeft}, {world.Vec{Y: 10.5}, protocol.DirectionUp}, {world.Vec{Y: -10.5}, protocol.DirectionDown},
	} {
		pos := door.Add(v.delta)
		cp, err := domain.CheckpointPose(context.Background(), f, pos)
		if err != nil || !st.FarmSweepClear(pos, door) {
			continue
		}
		n, err := domain.Decode(cp)
		if err != nil || n.NearInteriorEntrance() {
			continue
		}
		q.repo.mu.Lock()
		snap := q.repo.farms[q.p.FarmID]
		snap.Data = cp.Data
		q.repo.farms[q.p.FarmID] = snap
		q.repo.mu.Unlock()
		return pos, v.dir
	}
	t.Fatal("no reachable adjacent native farm doorway point")
	return world.Vec{}, protocol.DirectionStop
}
func indoorLegalPlacement(t *testing.T, f domain.Farm, exterior world.Vec, p protocol.IndoorPose, kind string, ref protocol.FurnitureRef) string {
	t.Helper()
	state, err := domain.Decode(f)
	if err != nil || !state.EnterInterior() {
		t.Fatal("QA preview", err)
	}
	// Native detached projection uses actual observed actor feet. Search only
	// for a legal candidate; all mutation is via HTTP, not this preview.
	state.Interior.Visit.Position = world.Vec{X: p.X, Y: p.Y}
	chair, _ := r.ActiveInteriorRoom().Find("interior.chair")
	for y := 48; y < 144; y += chair.Step {
		for x := 16; x < 176; x += chair.Step {
			req := r.InteriorRequest{Operation: r.InteriorPlace, Decor: chair.ID, X: x, Y: y}
			if kind == "furniture_move" {
				if x == ref.X && y == ref.Y {
					continue
				}
				req.Operation = r.InteriorMove
				req.Decor = ""
				req.PlacementID = ref.PlacementID
			}
			tk, err := state.PreviewInterior(req)
			if err != nil {
				continue
			}
			tk.Cancel()
			if kind == "furniture_move" {
				raw, _ := json.Marshal(protocol.FurnitureMovePayload{Target: ref, To: protocol.FurnitureDestination{X: x, Y: y}})
				return string(raw)
			}
			raw, _ := json.Marshal(protocol.FurniturePlacePayload{Decor: chair.ID, X: x, Y: y})
			return string(raw)
		}
	}
	t.Fatal("no native preview legal placement")
	return ""
}
func indoorResultRef(t *testing.T, raw []byte) protocol.FurnitureRef {
	t.Helper()
	var env struct {
		Result struct {
			Furniture *domain.FurnitureMutationResult `json:"furniture"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || env.Result.Furniture == nil || env.Result.Furniture.Placement == nil {
		t.Fatal("missing placement receipt", string(raw), err)
	}
	return *env.Result.Furniture.Placement
}
func TestIndoorActualWireFurnitureHandoffReplayAndBusy(t *testing.T) {
	indoorRegistry(t)
	q := farmWireStart(t, false)
	start, _ := indoorFixtureNearDoor(t, q)
	q.dial(t, protocol.RouteIndoorWS, "", "", 401)
	q.dial(t, protocol.RouteIndoorWS, q.token, "https://localhost", 403)
	q.dial(t, protocol.RouteIndoorWS+"?token=abc", q.token, "", 400)
	q.dial(t, protocol.RouteIndoorWS, q.token, "", 403)
	farm := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	initial := farmReadPose(t, farm, func(farmservice.FarmPose) bool { return true })
	if initial.X != start.X || initial.Y != start.Y {
		t.Fatal("wrong fixture checkpoint")
	}
	fgen := indoorGen(initial.Generation)
	post := func(path, token, header, gen, body string, want int) []byte {
		return indoorCall(t, q, "POST", path, token, header, gen, body, want)
	}
	post(protocol.RouteIndoorEnter, q.token, protocol.FarmGenerationHeader, fgen, `{"expected_revision":0,"room_id":"other"}`, 400)
	post(protocol.RouteIndoorEnter, q.alt, protocol.FarmGenerationHeader, fgen, indoorRev(0), 403)
	post(protocol.RouteIndoorEnter, q.token, protocol.FarmGenerationHeader, fgen, indoorRev(0), 400)
	// Use bounded closed-loop brief input pulses (no direct pose setter).
	_, st, _ := indoorStateFarm(t, q)
	target := st.Objects[0].Door().Center()
	feet := initial
	seq := uint64(0)
	for step := 0; step < 20; step++ {
		st.Player = world.Vec{X: feet.X, Y: feet.Y}
		if st.NearInteriorEntrance() {
			break
		}
		dir := protocol.DirectionRight
		if feet.X != target.X && start.Y == target.Y {
			if feet.X > target.X {
				dir = protocol.DirectionLeft
			}
		} else {
			dir = protocol.DirectionDown
			if feet.Y > target.Y {
				dir = protocol.DirectionUp
			}
		}
		seq++
		farmSend(t, farm, fmt.Sprintf(`{"type":"move","seq":%d,"direction":%q}`, seq, dir))
		time.Sleep(65 * time.Millisecond)
		seq++
		farmSend(t, farm, fmt.Sprintf(`{"type":"move","seq":%d,"direction":"stop"}`, seq))
		feet = farmReadPose(t, farm, func(p farmservice.FarmPose) bool { return p.AckSeq == seq && !p.Moving })
	}
	st.Player = world.Vec{X: feet.X, Y: feet.Y}
	if !st.NearInteriorEntrance() || feet.X == start.X && feet.Y == start.Y {
		t.Fatalf("actual pulse did not reach doorway, start=%+v final=%+v", start, feet)
	}
	exterior := st.Player
	var enter protocol.IndoorEnterResponse
	if err := json.Unmarshal(post(protocol.RouteIndoorEnter, q.token, protocol.FarmGenerationHeader, fgen, indoorRev(feet.Revision), 200), &enter); err != nil || enter.RoomID != "river.main-house" || enter.Revision != feet.Revision+1 {
		t.Fatal("entry receipt", enter, err)
	}
	farmWaitClosed(t, farm)
	_, st, rev := indoorStateFarm(t, q)
	if st.Player != exterior || st.InInterior() || st.InTown() || st.Interior == nil || st.Interior.Visit != nil {
		t.Fatal("durable visit or wrong exterior")
	}
	oldCoins, oldStock, oldCount := st.Coins, st.InteriorStock("interior.chair"), len(st.InteriorPlacements())
	q.dial(t, protocol.RouteFarmWS, q.token, "", 403)
	q.dial(t, protocol.RouteFarmWS, q.alt, "", 403)
	q.dial(t, protocol.RouteTownWS, q.token, "", 403)
	q.dial(t, protocol.RouteIndoorWS, q.alt, "", 403)
	post(protocol.RouteTownJoin, q.token, "", "", `{"channel_id":"town-001"}`, 403)
	room := q.dial(t, protocol.RouteIndoorWS, q.token, "", 101)
	pose := indoorRead(t, room, func(protocol.IndoorPose) bool { return true })
	gen := indoorGen(pose.Generation)
	// A normal GET cannot replace the current authenticated WebSocket.
	indoorCall(t, q, "GET", protocol.RouteIndoorWS, q.token, "", "", "", 426)
	same := indoorRead(t, room, func(p protocol.IndoorPose) bool { return p.Generation == pose.Generation })
	if same.X != pose.X || same.Y != pose.Y {
		t.Fatal("malformed upgrade changed actor")
	}
	buy := modeCommand(901, rev, "furniture_buy", `{"decor":"interior.chair"}`)
	post(protocol.RouteFarmCommands, q.token, "", "", buy, 403)
	post(protocol.RouteFarmCommands, q.token, protocol.IndoorGenerationHeader, "01", buy, 400)
	post(protocol.RouteFarmCommands, q.alt, protocol.IndoorGenerationHeader, gen, buy, 403)
	replacement := strings.Repeat("D", 43)
	q.auth.mu.Lock()
	q.auth.users[replacement] = q.p
	q.auth.mu.Unlock()
	post(protocol.RouteFarmCommands, replacement, protocol.IndoorGenerationHeader, gen, buy, 403)
	post(protocol.RouteFarmCommands, q.token, protocol.IndoorGenerationHeader, gen, modeCommand(902, rev, "sow", `{"row":61,"col":97,"crop_id":0}`), 403)
	// Block a real furniture transaction after candidate generation; movement
	// while frozen is dropped without closing connection or accumulating input.
	q.repo.mu.Lock()
	wait, entered := make(chan struct{}), make(chan struct{})
	q.repo.blockApply = wait
	q.repo.blockEntered = entered
	q.repo.mu.Unlock()
	result := make(chan []byte, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "POST", q.url+protocol.RouteFarmCommands, strings.NewReader(buy))
		req.Header.Set("Authorization", "Bearer "+q.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(protocol.IndoorGenerationHeader, gen)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			result <- nil
			return
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			result <- nil
			return
		}
		result <- b
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("buy never reached callback")
	}
	busy := indoorRead(t, room, func(p protocol.IndoorPose) bool { return p.Busy })
	farmSend(t, room, `{"type":"move","seq":1,"direction":"up"}`)
	frozen := indoorRead(t, room, func(p protocol.IndoorPose) bool { return p.Busy && p.ServerTick > busy.ServerTick })
	if frozen.X != busy.X || frozen.Y != busy.Y || frozen.AckSeq != 0 {
		t.Fatal("frozen movement admitted")
	}
	close(wait)
	var receipt []byte
	select {
	case receipt = <-result:
	case <-time.After(8 * time.Second):
		t.Fatal("buy did not complete")
	}
	if receipt == nil {
		t.Fatal("buy failed")
	}
	pose = indoorRead(t, room, func(p protocol.IndoorPose) bool { return p.Revision == rev+1 && !p.Busy })
	rev++
	f, st, _ := indoorStateFarm(t, q)
	chair, _ := r.ActiveInteriorRoom().Find("interior.chair")
	if st.Coins != oldCoins-st.CoinScale(chair.Price) || st.InteriorStock(chair.ID) != oldStock+1 {
		t.Fatal("wrong durable buy")
	}
	// Cross-session exact replay bypasses current header and mode admission.
	if got := post(protocol.RouteFarmCommands, q.alt, "", "", buy, 200); !bytes.Equal(got, receipt) {
		t.Fatal("replay changed receipt")
	}
	place := modeCommand(903, rev, "furniture_place", indoorLegalPlacement(t, f, exterior, pose, "furniture_place", protocol.FurnitureRef{}))
	ref := indoorResultRef(t, post(protocol.RouteFarmCommands, q.token, protocol.IndoorGenerationHeader, gen, place, 200))
	rev++
	pose = indoorRead(t, room, func(p protocol.IndoorPose) bool { return p.Revision == rev && !p.Busy })
	f, st, _ = indoorStateFarm(t, q)
	if len(st.InteriorPlacements()) != oldCount+1 || st.InteriorStock(chair.ID) != oldStock {
		t.Fatal("place stock")
	}
	move := modeCommand(904, rev, "furniture_move", indoorLegalPlacement(t, f, exterior, pose, "furniture_move", ref))
	next := indoorResultRef(t, post(protocol.RouteFarmCommands, q.token, protocol.IndoorGenerationHeader, gen, move, 200))
	rev++
	if next.PlacementID != ref.PlacementID || (next.X == ref.X && next.Y == ref.Y) {
		t.Fatal("move stable identity")
	}
	pose = indoorRead(t, room, func(p protocol.IndoorPose) bool { return p.Revision == rev && !p.Busy })
	reclaim, _ := json.Marshal(protocol.FurnitureReclaimPayload{Target: next, Confirm: true})
	post(protocol.RouteFarmCommands, q.token, protocol.IndoorGenerationHeader, gen, modeCommand(905, rev, "furniture_reclaim", string(reclaim)), 200)
	rev++
	pose = indoorRead(t, room, func(p protocol.IndoorPose) bool { return p.Revision == rev && !p.Busy })
	f, st, _ = indoorStateFarm(t, q)
	if len(st.InteriorPlacements()) != oldCount || st.InteriorStock(chair.ID) != oldStock+1 || st.Player != exterior || st.Interior.Visit != nil {
		t.Fatal("reclaim/exterior")
	}
	// Actual directional input after freeze; use bounded pulses until
	// native exit reach is false, not a fixed count dependent on scheduling.
	anchor, err := domain.LoadIndoorAnchor(f)
	if err != nil {
		t.Fatal(err)
	}
	away := pose
	seq = 1 // dropped busy frame 1 was never acked
	for i := 0; i < 12 && anchor.Geometry().NearExit(world.Vec{X: away.X, Y: away.Y}); i++ {
		seq++
		farmSend(t, room, fmt.Sprintf(`{"type":"move","seq":%d,"direction":"up"}`, seq))
		time.Sleep(100 * time.Millisecond)
		seq++
		farmSend(t, room, fmt.Sprintf(`{"type":"move","seq":%d,"direction":"stop"}`, seq))
		away = indoorRead(t, room, func(p protocol.IndoorPose) bool { return p.AckSeq == seq && !p.Moving })
	}
	if anchor.Geometry().NearExit(world.Vec{X: away.X, Y: away.Y}) {
		t.Fatal("did not move away from exit", away)
	}
	post(protocol.RouteIndoorLeave, q.token, protocol.IndoorGenerationHeader, gen, indoorRev(rev), 400)
	newer := q.dial(t, protocol.RouteIndoorWS, q.token, "", 101)
	recovered := indoorRead(t, newer, func(protocol.IndoorPose) bool { return true })
	if recovered.Generation == pose.Generation || recovered.X != away.X || recovered.Y != away.Y || recovered.AckSeq != 0 {
		t.Fatal("reconnect lost private feet")
	}
	farmWaitClosed(t, room)
	post(protocol.RouteFarmCommands, q.token, protocol.IndoorGenerationHeader, gen, modeCommand(906, rev, "furniture_buy", `{"decor":"interior.chair"}`), 403)
	gen = indoorGen(recovered.Generation)
	// Move back to the native door using real input until true exit reach.
	farmSend(t, newer, `{"type":"move","seq":1,"direction":"down"}`)
	_ = indoorRead(t, newer, func(p protocol.IndoorPose) bool {
		return p.AckSeq == 1 && anchor.Geometry().NearExit(world.Vec{X: p.X, Y: p.Y})
	})
	farmSend(t, newer, `{"type":"move","seq":2,"direction":"stop"}`)
	_ = indoorRead(t, newer, func(p protocol.IndoorPose) bool { return p.AckSeq == 2 && !p.Moving })
	post(protocol.RouteIndoorLeave, q.token, protocol.IndoorGenerationHeader, gen, indoorRev(rev), 204)
	farmWaitClosed(t, newer)
	back := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	final := farmReadPose(t, back, func(farmservice.FarmPose) bool { return true })
	if final.X != exterior.X || final.Y != exterior.Y || final.Revision != rev {
		t.Fatal("return not exact committed exterior", final)
	}
	if got := post(protocol.RouteFarmCommands, q.token, protocol.IndoorGenerationHeader, gen, buy, 200); !bytes.Equal(got, receipt) {
		t.Fatal("handoff replay changed receipt")
	}
}

// Failure/catchup/grace test uses a trusted isolated checkpoint at the real
// door; the separate roundtrip witness above requires actual movement there.
func TestIndoorWireRefreshGraceRollbackAndScopedLogout(t *testing.T) {
	indoorRegistry(t)
	q := farmWireStart(t, false)
	f, st, _ := indoorStateFarm(t, q)
	cp, err := domain.CheckpointPose(context.Background(), f, st.Objects[0].Door().Center())
	if err != nil {
		t.Fatal(err)
	}
	q.repo.mu.Lock()
	snap := q.repo.farms[q.p.FarmID]
	snap.Data = cp.Data
	q.repo.farms[q.p.FarmID] = snap
	q.repo.mu.Unlock()
	post := func(path, token, header, gen, body string, want int) []byte {
		return indoorCall(t, q, "POST", path, token, header, gen, body, want)
	}
	farm := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	fp := farmReadPose(t, farm, func(farmservice.FarmPose) bool { return true })
	q.repo.mu.Lock()
	q.repo.failCommit = true
	q.repo.mu.Unlock()
	post(protocol.RouteIndoorEnter, q.token, protocol.FarmGenerationHeader, indoorGen(fp.Generation), indoorRev(fp.Revision), 503)
	_, state, rev := indoorStateFarm(t, q)
	if rev != fp.Revision || state.Interior != nil {
		t.Fatal("failed entry mutated durable farm")
	}
	// Ambiguous entry retires the actor; next farm opens the checkpoint.
	q.repo.mu.Lock()
	q.repo.failCommit = false
	q.repo.mu.Unlock()
	farmWaitClosed(t, farm)
	farm = q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	fp = farmReadPose(t, farm, func(farmservice.FarmPose) bool { return true })
	post(protocol.RouteIndoorEnter, q.token, protocol.FarmGenerationHeader, indoorGen(fp.Generation), indoorRev(fp.Revision), 200)
	farmWaitClosed(t, farm)
	room := q.dial(t, protocol.RouteIndoorWS, q.token, "", 101)
	pose := indoorRead(t, room, func(protocol.IndoorPose) bool { return true })
	rev = pose.Revision
	gen := indoorGen(pose.Generation)
	// Invalid domain command proves rollback and preserves actor and revision.
	post(protocol.RouteFarmCommands, q.token, protocol.IndoorGenerationHeader, gen, modeCommand(910, rev, "furniture_place", `{"decor":"interior.chair","x":96,"y":132}`), 400)
	_ = indoorRead(t, room, func(p protocol.IndoorPose) bool { return p.Revision == rev && !p.Busy })
	q.clock.Advance(3 * time.Minute)
	get := func(token string) protocol.FarmResponse {
		t.Helper()
		var out protocol.FarmResponse
		raw := indoorCall(t, q, "GET", protocol.RouteFarm, token, "", "", "", 200)
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if x := get(q.alt); x.Revision != rev {
		t.Fatal("alternate GET performed mutable catchup")
	}
	connected := get(q.token)
	if connected.Revision <= rev {
		t.Fatal("same connected session GET failed to reconcile catchup")
	}
	rev = connected.Revision
	_ = indoorRead(t, room, func(p protocol.IndoorPose) bool { return p.Revision == rev && !p.Busy })
	// Logout other session cannot close exact live actor.
	post(protocol.RouteLogout, q.alt, "", "", "{}", 204)
	_ = indoorRead(t, room, func(p protocol.IndoorPose) bool { return p.Revision == rev })
	_ = room.CloseNow()
	deadline := time.Now().Add(3 * time.Second)
	for q.h.indoorSocketFor(q.p) != nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if q.h.indoorSocketFor(q.p) != nil {
		t.Fatal("closed socket retained")
	}
	q.clock.Advance(3 * time.Minute)
	if x := get(q.token); x.Revision != rev {
		t.Fatal("grace GET advanced durable revision")
	}
	q.dial(t, protocol.RouteFarmWS, q.token, "", 403)
	room = q.dial(t, protocol.RouteIndoorWS, q.token, "", 101)
	pose = indoorRead(t, room, func(protocol.IndoorPose) bool { return true })
	if pose.Revision != rev || indoorGen(pose.Generation) == gen {
		t.Fatal("reconnect mismatch")
	}
	gen = indoorGen(pose.Generation)
	// Read failure during explicit exit is known no mutation; stay indoor.
	q.repo.mu.Lock()
	q.repo.failRead = true
	q.repo.mu.Unlock()
	post(protocol.RouteIndoorLeave, q.token, protocol.IndoorGenerationHeader, gen, indoorRev(rev), 503)
	q.repo.mu.Lock()
	q.repo.failRead = false
	q.repo.mu.Unlock()
	_ = indoorRead(t, room, func(p protocol.IndoorPose) bool { return !p.Busy && p.Revision == rev })
	// Ambiguous post-candidate failure retires collision, returns no success.
	q.repo.mu.Lock()
	q.repo.failCommit = true
	q.repo.mu.Unlock()
	post(protocol.RouteFarmCommands, q.token, protocol.IndoorGenerationHeader, gen, modeCommand(911, rev, "furniture_buy", `{"decor":"interior.chair"}`), 503)
	q.repo.mu.Lock()
	q.repo.failCommit = false
	q.repo.mu.Unlock()
	if _, _, actual := indoorStateFarm(t, q); actual != rev {
		t.Fatal("fixture failure wrote durable revision")
	}
	farmWaitClosed(t, room)
	farm = q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	fp = farmReadPose(t, farm, func(farmservice.FarmPose) bool { return true })
	post(protocol.RouteIndoorEnter, q.token, protocol.FarmGenerationHeader, indoorGen(fp.Generation), indoorRev(fp.Revision), 200)
	farmWaitClosed(t, farm)
	room = q.dial(t, protocol.RouteIndoorWS, q.token, "", 101)
	_ = indoorRead(t, room, func(protocol.IndoorPose) bool { return true })
	post(protocol.RouteLogout, q.token, "", "", "{}", 204)
	farmWaitClosed(t, room)
	q.dial(t, protocol.RouteIndoorWS, q.token, "", 401)
	if present, _ := q.h.indoorMembership(q.p); present {
		t.Fatal("logout retained indoor actor")
	}
}

// Simulate an external/corrupt writer at the same durable revision in the
// isolated synthetic repository, never a real save. A known inconsistent
// checkpoint must retire exact old collision, not thaw it after failed exit.
func TestIndoorWireExitSameRevisionDivergence(t *testing.T) {
	indoorRegistry(t)
	for _, kind := range []string{"valid-layout", "valid-exterior", "corrupt"} {
		t.Run(kind, func(t *testing.T) {
			q := farmWireStart(t, false)
			f, st, _ := indoorStateFarm(t, q)
			door := st.Objects[0].Door().Center()
			cp, err := domain.CheckpointPose(context.Background(), f, door)
			if err != nil {
				t.Fatal(err)
			}
			q.repo.mu.Lock()
			snap := q.repo.farms[q.p.FarmID]
			snap.Data = cp.Data
			q.repo.farms[q.p.FarmID] = snap
			q.repo.mu.Unlock()
			farm := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
			fp := farmReadPose(t, farm, func(farmservice.FarmPose) bool { return true })
			indoorCall(t, q, "POST", protocol.RouteIndoorEnter, q.token, protocol.FarmGenerationHeader, indoorGen(fp.Generation), indoorRev(fp.Revision), 200)
			farmWaitClosed(t, farm)
			room := q.dial(t, protocol.RouteIndoorWS, q.token, "", 101)
			pose := indoorRead(t, room, func(protocol.IndoorPose) bool { return true })
			f, st, rev := indoorStateFarm(t, q)
			if st.Player != door || st.Interior.Visit != nil || rev != pose.Revision {
				t.Fatal("wrong committed entry")
			}
			anchor, err := domain.LoadIndoorAnchor(f)
			if err != nil {
				t.Fatal(err)
			}
			other := q.dial(t, protocol.RouteFarmWS, q.otherToken, "", 101)
			op := farmReadPose(t, other, func(farmservice.FarmPose) bool { return true })
			var changed []byte
			want := 409
			switch kind {
			case "corrupt":
				changed = []byte("{")
				want = 500
			case "valid-exterior":
				replacement := world.Vec{X: door.X + 1.25, Y: door.Y}
				changedFarm, e := domain.CheckpointPose(context.Background(), f, replacement)
				if e != nil {
					t.Fatal(e)
				}
				next, e := domain.LoadIndoorAnchor(changedFarm)
				if e != nil || next.Exterior() != replacement || next.SameCheckpoint(anchor) {
					t.Fatal("invalid divergence fixture", e)
				}
				changed = changedFarm.Data
			case "valid-layout":
				// Build a different, fully validated furniture layout on detached
				// candidate data using the same canonical native command path.
				observed := f.LastSimulatedAt
				ip := domain.IndoorCommandPose{Exterior: door, Position: world.Vec{X: pose.X, Y: pose.Y}, Facing: pose.Facing}
				prepared, e := domain.PrepareCommand(context.Background(), observed, rev, domain.Command{Type: "furniture_buy", Payload: json.RawMessage(`{"decor":"interior.chair"}`)})
				if e != nil {
					t.Fatal(e)
				}
				nf, _, e := prepared.MutateInteriorAt(f, ip)
				if e != nil {
					t.Fatal(e)
				}
				payload := indoorLegalPlacement(t, nf, door, pose, "furniture_place", protocol.FurnitureRef{})
				prepared, e = domain.PrepareCommand(context.Background(), observed, rev+1, domain.Command{Type: "furniture_place", Payload: json.RawMessage(payload)})
				if e != nil {
					t.Fatal(e)
				}
				nf, _, e = prepared.MutateInteriorAt(nf, ip)
				if e != nil {
					t.Fatal(e)
				}
				next, e := domain.LoadIndoorAnchor(nf)
				if e != nil || !next.SameDoor(anchor) || next.SameCheckpoint(anchor) {
					t.Fatal("invalid layout divergence fixture", e)
				}
				// It is still a valid native exit at the actual feet: only the
				// exact committed-anchor comparison catches the same-revision change.
				if out, e := domain.VerifyIndoorExit(context.Background(), nf, ip); e != nil || out != door {
					t.Fatal("fixture must allow native exit despite different layout", e)
				}
				changed = nf.Data
			}
			q.repo.mu.Lock()
			s := q.repo.farms[q.p.FarmID]
			s.Data = bytes.Clone(changed)
			q.repo.farms[q.p.FarmID] = s
			commits := q.repo.commits
			q.repo.mu.Unlock()
			// Alternate session can't exploit the broken snapshot to retire current
			// actor. It is rejected before reading the checkpoint.
			indoorCall(t, q, "POST", protocol.RouteIndoorLeave, q.alt, protocol.IndoorGenerationHeader, indoorGen(pose.Generation), indoorRev(rev), 403)
			_ = indoorRead(t, room, func(p protocol.IndoorPose) bool { return p.Generation == pose.Generation })
			indoorCall(t, q, "POST", protocol.RouteIndoorLeave, q.token, protocol.IndoorGenerationHeader, indoorGen(pose.Generation), indoorRev(rev), want)
			farmWaitClosed(t, room)
			if present, _ := q.h.indoorMembership(q.p); present {
				t.Fatal("known divergent checkpoint retained obsolete actor")
			}
			q.repo.mu.Lock()
			after := q.repo.farms[q.p.FarmID]
			unchanged := after.Revision == rev && bytes.Equal(after.Data, changed) && q.repo.commits == commits
			q.repo.mu.Unlock()
			if !unchanged {
				t.Fatal("failed exit wrote or rewound private save")
			}
			nextOther := farmReadPose(t, other, func(p farmservice.FarmPose) bool { return p.ServerTick > op.ServerTick })
			if nextOther.Generation != op.Generation || nextOther.Revision != op.Revision || nextOther.X != op.X || nextOther.Y != op.Y {
				t.Fatal("unrelated actor disturbed")
			}
			q.dial(t, protocol.RouteIndoorWS, q.token, "", 403)
			if kind != "corrupt" {
				back := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
				restored := farmReadPose(t, back, func(farmservice.FarmPose) bool { return true })
				expected := door
				if kind == "valid-exterior" {
					expected.X += 1.25
				}
				if restored.X != expected.X || restored.Y != expected.Y || restored.Revision != rev {
					t.Fatal("safe fallback did not use verified private exterior", restored)
				}
			}
		})
	}
}
