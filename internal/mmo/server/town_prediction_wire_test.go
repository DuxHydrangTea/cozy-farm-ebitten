package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"github.com/coder/websocket"
	"net/http"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Actual production HTTP+WS on loopback, mixed negotiated/legacy users.
// The public snapshot is still old shape, and all motion is server-side.
func TestTownPredictionActualWireMixedLegacyReconnect(t *testing.T) {
	checkTownPredictionActualWireMixedLegacyReconnect(t, false)
}
func TestTownDiagonalActualWireMixedLegacyReconnect(t *testing.T) {
	checkTownPredictionActualWireMixedLegacyReconnect(t, true)
}
func checkTownPredictionActualWireMixedLegacyReconnect(t *testing.T, diagonal bool) {
	q := farmWireStart(t, true)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	api, err := client.New(q.url)
	if err != nil {
		t.Fatal(err)
	}
	btoken := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32))
	q.auth.mu.Lock()
	q.auth.users[btoken] = q.other
	q.auth.mu.Unlock()
	q.repo.mu.Lock()
	bSnap := farmWireCloneSnapshot(q.repo.farms[q.other.FarmID])
	q.repo.mu.Unlock()
	gate, err := domain.CheckpointPose(ctx, domain.Farm{SchemaVersion: bSnap.SchemaVersion, LastSimulatedAt: bSnap.LastSimulatedAt, Data: bSnap.Data}, r.FarmTownGate().Center())
	if err != nil {
		t.Fatal(err)
	}
	q.repo.mu.Lock()
	bSnap.Data = gate.Data
	q.repo.farms[q.other.FarmID] = bSnap
	q.repo.mu.Unlock()
	af := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	farmReadPose(t, af, func(farmservice.FarmPose) bool { return true })
	bf := q.dial(t, protocol.RouteFarmWS, btoken, "", 101)
	farmReadPose(t, bf, func(farmservice.FarmPose) bool { return true })
	ja, err := api.Join(ctx, q.token, "town-001")
	if err != nil {
		t.Fatal(err)
	}
	jb, err := api.Join(ctx, btoken, "town-001")
	if err != nil {
		t.Fatal(err)
	}
	q.repo.mu.Lock()
	durableA := farmWireCloneSnapshot(q.repo.farms[q.p.FarmID])
	durableB := farmWireCloneSnapshot(q.repo.farms[q.other.FarmID])
	q.repo.mu.Unlock()
	a, err := api.DialTownPrediction(ctx, q.token, ja)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, ok := a.LatestTownPrediction(); ok {
		t.Fatal("prediction before self frame")
	}
	// V1 without prediction must still decode the same public frame.
	b, err := api.DialTown(ctx, btoken, jb)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	read := func(c *client.TownConnection, fn func(client.TownFrame) bool) client.TownFrame {
		t.Helper()
		for {
			f, e := c.Read(ctx)
			if e != nil {
				t.Fatal(e)
			}
			if fn(f) {
				return f
			}
		}
	}
	aa := read(a, func(f client.TownFrame) bool { return len(f.Snapshot.Peers) == 2 })
	if !aa.HasPrediction || aa.Prediction.AcceptedSeq != 0 || aa.Prediction.ProcessedSeq != 0 || aa.Prediction.Generation == 0 || aa.Self.PublicActorID != ja.PublicActorID {
		t.Fatal(aa)
	}
	obs, ok := a.LatestTownPrediction()
	if !ok || obs.Pose != aa.Self || obs.Self != aa.Prediction || obs.Sequence != aa.Snapshot.Sequence || obs.ServerTick != aa.Snapshot.ServerTick || obs.ChannelID != ja.ChannelID || obs.Generation != a.Generation() || obs.Lease != aa.Prediction.Generation || obs.Inputs.Count != 0 || obs.Received != aa.Received {
		t.Fatal("initial observation mismatch", obs)
	}
	oldLease, ok := a.FishingModeLease()
	if !ok || oldLease.TownGeneration != aa.Prediction.Generation {
		t.Fatal("lease mismatch")
	}
	bb := read(b, func(f client.TownFrame) bool { return len(f.Snapshot.Peers) == 2 })
	if bb.HasPrediction || bb.Self.PublicActorID != jb.PublicActorID {
		t.Fatal("legacy frame leaked metadata")
	}
	start := world.Vec{X: aa.Self.X, Y: aa.Self.Y}
	dir := protocol.DirectionStop
	nav := town.RiverNavigator{}
	directions := []protocol.Direction{protocol.DirectionDown, protocol.DirectionUp, protocol.DirectionLeft, protocol.DirectionRight}
	if diagonal {
		directions = []protocol.Direction{protocol.DirectionDownRight, protocol.DirectionDownLeft, protocol.DirectionUpRight, protocol.DirectionUpLeft}
	}
	for _, d := range directions {
		if nav.Step(start, d) != start {
			dir = d
			break
		}
	}
	if dir == protocol.DirectionStop {
		t.Fatal("no legal step")
	}
	if err = a.SendDirection(ctx, dir); err != nil {
		t.Fatal(err)
	}
	moved := read(a, func(f client.TownFrame) bool {
		return f.Prediction.ProcessedSeq == 1 && (f.Self.X != start.X || f.Self.Y != start.Y)
	})
	if (diagonal && (moved.Self.X == start.X || moved.Self.Y == start.Y || moved.Self.Facing != protocol.FacingDirection(dir))) || moved.Prediction.AcceptedSeq != 1 || moved.Prediction.ActorStep <= aa.Prediction.ActorStep || moved.Prediction.EffectiveDirection != dir || !moved.Prediction.Follows(aa.Prediction) {
		t.Fatal(moved)
	}
	if err = a.SendDirection(ctx, protocol.DirectionStop); err != nil {
		t.Fatal(err)
	}
	stopped := read(a, func(f client.TownFrame) bool {
		return f.Prediction.ProcessedSeq == 2 && f.Self.Motion == protocol.MotionIdle
	})
	if stopped.Prediction.EffectiveDirection != protocol.DirectionStop || stopped.Prediction.AcceptedSeq != 2 {
		t.Fatal(stopped)
	}
	obs, ok = a.LatestTownPrediction()
	if !ok || obs.Self != stopped.Prediction || obs.Pose != stopped.Self || obs.Inputs.Count != 2 || obs.Inputs.InFlight.Seq != 0 {
		t.Fatal("intent observation mismatch", obs)
	}
	for i, want := range []protocol.Direction{dir, protocol.DirectionStop} {
		sample := obs.Inputs.Samples[i]
		if sample.Seq != uint64(i+1) || sample.Direction != want || sample.SentAt.IsZero() || sample.CompletedAt.Before(sample.SentAt) {
			t.Fatal("invalid input sample", sample)
		}
	}
	legacyMove := read(b, func(f client.TownFrame) bool {
		for _, p := range f.Snapshot.Peers {
			if p.PublicActorID == ja.PublicActorID && (p.X != start.X || p.Y != start.Y) {
				return true
			}
		}
		return false
	})
	if legacyMove.HasPrediction {
		t.Fatal("legacy self leaked")
	}
	// Two opted-in peers are also isolated: B has its own generation and
	// no accepted inputs even after A advanced to seq2.
	b2, err := api.DialTownPrediction(ctx, btoken, jb)
	if err != nil {
		t.Fatal(err)
	}
	defer b2.Close()
	second := read(b2, func(f client.TownFrame) bool { return len(f.Snapshot.Peers) == 2 })
	if second.Prediction.Generation == stopped.Prediction.Generation || second.Prediction.AcceptedSeq != 0 || second.Prediction.ProcessedSeq != 0 || second.Self.PublicActorID != jb.PublicActorID {
		t.Fatal("peer private self leaked", second)
	}
	_ = b.Close()
	// Replace A socket, exact lease generation changes, no old input accepted.
	next, err := api.DialTownPrediction(ctx, q.token, ja)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	fresh := read(next, func(f client.TownFrame) bool { return true })
	if !fresh.HasPrediction || fresh.Prediction.Generation == stopped.Prediction.Generation || fresh.Prediction.AcceptedSeq != 0 || fresh.Prediction.ProcessedSeq != 0 || fresh.Self.X != stopped.Self.X || fresh.Self.Y != stopped.Self.Y {
		t.Fatal(fresh, stopped)
	}
	// Old close cannot invalidate the new socket.
	_ = a.Close()
	if _, ok := a.LatestTownPrediction(); ok {
		t.Fatal("closed observation present")
	}
	if err = next.SendDirection(ctx, protocol.DirectionStop); err != nil {
		t.Fatal(err)
	}
	newStop := read(next, func(f client.TownFrame) bool { return f.Prediction.ProcessedSeq == 1 })
	if newStop.Prediction.Generation != fresh.Prediction.Generation || newStop.Prediction.EffectiveDirection != protocol.DirectionStop {
		t.Fatal(newStop)
	}
	// Malformed predicted-coordinate/future sequence input stays rejected
	// by the unchanged strict V1 MoveRequest parser. New handshake cannot
	// recover any unauthorized motion; reconnect keeps exact previous pose.
	awaitRelease := func() {
		t.Helper()
		until := time.Now().Add(time.Second)
		for time.Now().Before(until) {
			q.h.mu.Lock()
			active := q.h.sockets[q.p.AccountID] != nil
			q.h.mu.Unlock()
			if !active {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("previous town socket cleanup not complete")
	}
	for _, bad := range []string{
		`{"type":"move","seq":1,"direction":"right","x":9999}`,
		`{"type":"move","seq":18446744073709551615,"direction":"down"}`,
	} {
		raw, _, e := websocket.Dial(ctx, q.ws+protocol.RouteTownWS, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + q.token}}, Subprotocols: []string{protocol.MovementPredictionSubprotocol}})
		if e != nil {
			t.Fatal(e)
		}
		if _, _, e = raw.Read(ctx); e != nil {
			t.Fatal(e)
		} // lease
		if _, _, e = raw.Read(ctx); e != nil {
			t.Fatal(e)
		} // initial self
		if e = raw.Write(ctx, websocket.MessageText, []byte(bad)); e != nil {
			t.Fatal(e)
		}
		// Consume any queued snapshot; expect terminal promptly, not time-out.
		deadline, stop := context.WithTimeout(ctx, time.Second)
		for {
			_, _, e = raw.Read(deadline)
			if e != nil {
				break
			}
		}
		timedOut := deadline.Err() != nil
		stop()
		_ = raw.CloseNow()
		if timedOut {
			t.Fatal("malformed movement did not terminate")
		}
		awaitRelease()
		recovery, e := api.DialTownPrediction(ctx, q.token, ja)
		if e != nil {
			t.Fatal(e)
		}
		rf := read(recovery, func(f client.TownFrame) bool { return true })
		if rf.Self.X != newStop.Self.X || rf.Self.Y != newStop.Self.Y || rf.Prediction.AcceptedSeq != 0 || rf.Prediction.ProcessedSeq != 0 {
			t.Fatal("malformed input changed authority", rf)
		}
		_ = recovery.Close()
		awaitRelease()
	}
	q.repo.mu.Lock()
	afterA := farmWireCloneSnapshot(q.repo.farms[q.p.FarmID])
	afterB := farmWireCloneSnapshot(q.repo.farms[q.other.FarmID])
	q.repo.mu.Unlock()
	if durableA.Revision != afterA.Revision || durableB.Revision != afterB.Revision || !bytes.Equal(durableA.Data, afterA.Data) || !bytes.Equal(durableB.Data, afterB.Data) {
		t.Fatal("town prediction mutated durable player farms")
	}
}
