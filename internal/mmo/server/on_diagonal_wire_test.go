package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/indoor"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Exercise the actual authenticated wire (not merely the direction helper).
var onDiagonalDirections = []struct {
	name         string
	signX, signY float64
}{
	{"up_left", -1, -1},
	{"up_right", 1, -1},
	{"down_left", -1, 1},
	{"down_right", 1, 1},
}

func onAssertDiagonal(t *testing.T, dx, dy, sx, sy, step float64, facing protocol.Direction) {
	t.Helper()
	if sx*dx <= 0 || sy*dy <= 0 || math.Abs(math.Abs(dx)-math.Abs(dy)) > 1e-4 {
		t.Fatalf("not a diagonal displacement: (%f,%f)", dx, dy)
	}
	n := math.Hypot(dx, dy) / step
	if n < 0.999 || math.Abs(n-math.Round(n)) > 1e-4 {
		t.Fatalf("not normalized to authoritative step %f: distance %f", step, math.Hypot(dx, dy))
	}
	switch facing {
	case protocol.DirectionUp, protocol.DirectionDown, protocol.DirectionLeft, protocol.DirectionRight:
	default:
		t.Fatalf("sprite/action facing must remain 4-way: %q", facing)
	}
}

func onPlaceDiagonalFarm(t *testing.T, q *farmWireHarness, sx, sy float64) {
	snap := q.repo.farms[q.p.FarmID]
	f := domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data}
	st, err := domain.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	// Pick a legal open patch, independent of map edits and buildings.
	var start world.Vec
	found := false
	for row := 8; row < r.Rows-8 && !found; row++ {
		for col := 8; col < r.Cols-8; col++ {
			p := r.At(row, col).Center()
			// The old farm predicate accepts cardinal segments only. Check
			// a whole open diagonal corridor using both axis orders.
			clear := true
			for i := 0; i < 12; i++ {
				a := p.Add(world.Vec{X: sx * float64(i) * 4, Y: sy * float64(i) * 4})
				b := a.Add(world.Vec{X: sx * 4, Y: sy * 4})
				x := world.Vec{X: b.X, Y: a.Y}
				y := world.Vec{X: a.X, Y: b.Y}
				if !st.FarmSweepClear(a, x) || !st.FarmSweepClear(x, b) || !st.FarmSweepClear(a, y) || !st.FarmSweepClear(y, b) {
					clear = false
					break
				}
			}
			if clear {
				start = p
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no legal diagonal QA route")
	}
	prepared, err := domain.CheckpointPose(context.Background(), f, start)
	if err != nil {
		t.Fatal(err)
	}
	snap.Data = prepared.Data
	q.repo.mu.Lock()
	q.repo.farms[q.p.FarmID] = snap
	q.repo.mu.Unlock()
}

func TestOnDiagonalFarmActualWire(t *testing.T) {
	for _, d := range onDiagonalDirections {
		t.Run(d.name, func(t *testing.T) {
			q := farmWireStart(t, false)
			onPlaceDiagonalFarm(t, q, d.signX, d.signY)

			a := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
			b := q.dial(t, protocol.RouteFarmWS, q.otherToken, "", 101)
			any := func(farmservice.FarmPose) bool { return true }
			p0, pb := farmReadPose(t, a, any), farmReadPose(t, b, any)
			farmSend(t, a, fmt.Sprintf(`{"type":"move","seq":1,"direction":%q}`, d.name))
			p1 := farmReadPose(t, a, func(p farmservice.FarmPose) bool { return p.AckSeq == 1 && p.Moving && p.X != p0.X && p.Y != p0.Y })
			onAssertDiagonal(t, p1.X-p0.X, p1.Y-p0.Y, d.signX, d.signY, farmservice.MovementStepPixels, p1.Facing)
			farmSend(t, a, `{"type":"move","seq":2,"direction":"stop"}`)
			stopped := farmReadPose(t, a, func(p farmservice.FarmPose) bool { return p.AckSeq == 2 && !p.Moving })
			again := farmReadPose(t, a, func(p farmservice.FarmPose) bool { return p.ServerTick > stopped.ServerTick })
			if again.X != stopped.X || again.Y != stopped.Y || again.Moving {
				t.Fatal("diagonal stop drift", stopped, again)
			}
			other := farmReadPose(t, b, any)
			if pb.X != other.X || pb.Y != other.Y {
				t.Fatal("cross-farm movement")
			}
			// A stale input must not resurrect movement.
			farmSend(t, a, `{"type":"move","seq":1,"direction":"down_right"}`)
			stable := farmReadPose(t, a, func(p farmservice.FarmPose) bool { return p.ServerTick > again.ServerTick })
			if stable.X != stopped.X || stable.Y != stopped.Y || stable.AckSeq != 2 {
				t.Fatal("stale diagonal moved actor", stable)
			}
		})
	}
}

func TestOnDiagonalTownActualWire(t *testing.T) {
	q := farmWireStart(t, true)
	a := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	_ = farmReadPose(t, a, func(farmservice.FarmPose) bool { return true })
	q.call(t, "POST", protocol.RouteTownJoin, q.token, `{"channel_id":"town-001"}`, 200)
	farmWaitClosed(t, a)
	c := q.dial(t, protocol.RouteTownWS, q.token, "", 101)
	read := func(pred func(protocol.TownPeer) bool) protocol.TownPeer {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		for {
			var s protocol.TownSnapshot
			if err := json.Unmarshal(farmReadRaw(t, c, ctx), &s); err != nil || len(s.Peers) != 1 {
				t.Fatalf("town snapshot %v", err)
			}
			if pred(s.Peers[0]) {
				return s.Peers[0]
			}
		}
	}
	p0 := read(func(protocol.TownPeer) bool { return true })
	pos := world.Vec{X: p0.X, Y: p0.Y}
	for _, d := range onDiagonalDirections {
		if !r.TownSweepClear(pos, pos.Add(world.Vec{X: d.signX * 12, Y: d.signY * 12})) {
			continue
		}
		farmSend(t, c, fmt.Sprintf(`{"type":"move","seq":1,"direction":%q}`, d.name))
		p1 := read(func(p protocol.TownPeer) bool { return p.Motion == protocol.MotionWalk && p.X != p0.X && p.Y != p0.Y })
		onAssertDiagonal(t, p1.X-p0.X, p1.Y-p0.Y, d.signX, d.signY, town.StepPixels, p1.Facing)
		farmSend(t, c, `{"type":"move","seq":2,"direction":"stop"}`)
		stop := read(func(p protocol.TownPeer) bool { return p.Motion == protocol.MotionIdle })
		next := read(func(protocol.TownPeer) bool { return true })
		if stop.X != next.X || stop.Y != next.Y {
			t.Fatal("town drift after stop")
		}
		return
	}
	t.Fatal("town portal fixture has no clear diagonal")
}

// Check real negotiated V2 client decoding and direction/intent bindings in
// addition to the legacy raw WS path above.
func TestOnDiagonalFarmPredictionActualWire(t *testing.T) {
	q := farmWireStart(t, false)
	onPlaceDiagonalFarm(t, q, 1, -1)
	api, err := client.New(q.url)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	refresh := [32]byte{1}
	access := [32]byte{2}
	token := base64.RawURLEncoding.EncodeToString(access[:])
	q.auth.mu.Lock()
	q.auth.users[token] = q.p
	q.auth.mu.Unlock()
	a := client.Auth{Account: client.Account{ID: q.p.AccountID, Username: q.p.Username}, FarmID: q.p.FarmID, AccessToken: token, RefreshToken: base64.RawURLEncoding.EncodeToString(refresh[:]), AccessExpiresAt: now.Add(time.Minute), RefreshExpiresAt: now.Add(time.Hour)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := api.OpenFarmPredictionSocket(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	initial, ok := c.LatestFarmPrediction()
	if !ok {
		t.Fatal("no initial V2 observation")
	}
	d := protocol.Direction("up_right")
	if !c.SetDirectionWithIntent(d, 11, 1) {
		t.Fatal("V2 client refused diagonal intent")
	}
	wait := func(check func(client.FarmPredictionObservation) bool) client.FarmPredictionObservation {
		t.Helper()
		for {
			if p, ok := c.LatestFarmPrediction(); ok && check(p) {
				return p
			}
			select {
			case <-ctx.Done():
				t.Fatalf("V2 timeout: %v", c.Err())
			case <-time.After(time.Millisecond):
			}
		}
	}
	moved := wait(func(p client.FarmPredictionObservation) bool {
		return p.Pose.Moving && p.Self.AcceptedSeq >= 1 && p.Inputs.Count >= 1 && p.Self.EffectiveDirection == d
	})
	onAssertDiagonal(t, moved.Pose.X-initial.Pose.X, moved.Pose.Y-initial.Pose.Y, 1, -1, farmservice.MovementStepPixels, moved.Pose.Facing)
	if moved.Self.ProcessedSeq != moved.Pose.AckSeq || moved.Self.ProcessedTick != moved.Pose.ServerTick || moved.SentThrough < moved.Pose.AckSeq {
		t.Fatal("V2 boundary mismatch", moved.Self)
	}
	if !c.SetDirectionWithIntent(protocol.DirectionStop, 12, 1) {
		t.Fatal("V2 stop refused")
	}
	stopped := wait(func(p client.FarmPredictionObservation) bool {
		_, _, ok := c.StoppedWitness()
		return ok && !p.Pose.Moving && p.Pose.AckSeq > moved.Pose.AckSeq && p.Self.EffectiveDirection == protocol.DirectionStop
	})
	if stopped.Self.ActorStep <= moved.Self.ActorStep {
		t.Fatal("V2 actor step did not advance")
	}
}

func TestOnDiagonalIndoorActualWire(t *testing.T) {
	indoorRegistry(t)
	q := farmWireStart(t, false)
	_, dir := indoorFixtureNearDoor(t, q)
	f := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	initial := farmReadPose(t, f, func(farmservice.FarmPose) bool { return true })
	_, st, _ := indoorStateFarm(t, q)
	feet := initial
	seq := uint64(0)
	for i := 0; i < 5; i++ {
		st.Player = world.Vec{X: feet.X, Y: feet.Y}
		if st.NearInteriorEntrance() {
			break
		}
		seq++
		farmSend(t, f, fmt.Sprintf(`{"type":"move","seq":%d,"direction":%q}`, seq, dir))
		time.Sleep(65 * time.Millisecond)
		seq++
		farmSend(t, f, fmt.Sprintf(`{"type":"move","seq":%d,"direction":"stop"}`, seq))
		feet = farmReadPose(t, f, func(p farmservice.FarmPose) bool { return p.AckSeq == seq && !p.Moving })
	}
	st.Player = world.Vec{X: feet.X, Y: feet.Y}
	if !st.NearInteriorEntrance() {
		t.Fatal("doorway not reached")
	}
	indoorCall(t, q, "POST", protocol.RouteIndoorEnter, q.token, protocol.FarmGenerationHeader, indoorGen(initial.Generation), indoorRev(feet.Revision), 200)
	farmWaitClosed(t, f)
	c := q.dial(t, protocol.RouteIndoorWS, q.token, "", 101)
	p0 := indoorRead(t, c, func(protocol.IndoorPose) bool { return true })
	_, detached, _ := indoorStateFarm(t, q)
	if !detached.EnterInterior() {
		t.Fatal("cannot construct detached QA interior")
	}
	geo, err := detached.NewIndoorGeometry()
	if err != nil {
		t.Fatal(err)
	}
	pos := world.Vec{X: p0.X, Y: p0.Y}
	for _, d := range onDiagonalDirections {
		if !geo.SweepClear(pos, pos.Add(world.Vec{X: d.signX * 9, Y: d.signY * 9})) {
			continue
		}
		farmSend(t, c, fmt.Sprintf(`{"type":"move","seq":1,"direction":%q}`, d.name))
		p1 := indoorRead(t, c, func(p protocol.IndoorPose) bool { return p.AckSeq == 1 && p.Moving && p.X != p0.X && p.Y != p0.Y })
		onAssertDiagonal(t, p1.X-p0.X, p1.Y-p0.Y, d.signX, d.signY, indoor.StepPixels, p1.Facing)
		farmSend(t, c, `{"type":"move","seq":2,"direction":"stop"}`)
		stopped := indoorRead(t, c, func(p protocol.IndoorPose) bool { return p.AckSeq == 2 && !p.Moving })
		next := indoorRead(t, c, func(p protocol.IndoorPose) bool { return p.ServerTick > stopped.ServerTick })
		if stopped.X != next.X || stopped.Y != next.Y {
			t.Fatal("indoor drift after stop")
		}
		return
	}
	t.Fatal("no clear diagonal in authored room")
}
