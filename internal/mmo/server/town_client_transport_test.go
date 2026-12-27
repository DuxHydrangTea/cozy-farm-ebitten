package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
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

// Actual TCP HTTP + WebSocket handlers, real authored River movement and mode
// gates, with the existing isolated in-memory repository/auth QA fixture.
// The 48 filler slots are reservations, not additional WebSocket clients.
func TestNativeTownAdapterTwoAccountsSwitchReturn(t *testing.T) {
	q := farmWireStart(t, true)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	api, e := client.New(q.url)
	if e != nil {
		t.Fatal(e)
	}
	btoken := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32))
	q.auth.mu.Lock()
	q.auth.users[btoken] = q.other
	q.auth.mu.Unlock()
	q.repo.mu.Lock()
	bSnap := farmWireCloneSnapshot(q.repo.farms[q.other.FarmID])
	q.repo.mu.Unlock()
	gate, e := domain.CheckpointPose(ctx, domain.Farm{SchemaVersion: bSnap.SchemaVersion, LastSimulatedAt: bSnap.LastSimulatedAt, Data: bSnap.Data}, r.FarmTownGate().Center())
	if e != nil {
		t.Fatal(e)
	}
	q.repo.mu.Lock()
	bSnap.Data = gate.Data
	q.repo.farms[q.other.FarmID] = bSnap
	q.repo.mu.Unlock()
	af := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	farmReadPose(t, af, func(farmservice.FarmPose) bool { return true })
	bf := q.dial(t, protocol.RouteFarmWS, btoken, "", 101)
	farmReadPose(t, bf, func(farmservice.FarmPose) bool { return true })
	ja, e := api.Join(ctx, q.token, "town-001")
	if e != nil {
		t.Fatal(e)
	}
	jb, e := api.Join(ctx, btoken, "town-001")
	if e != nil {
		t.Fatal(e)
	}
	a, e := api.DialTown(ctx, q.token, ja)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	b, e := api.DialTown(ctx, btoken, jb)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	readUntil := func(c *client.TownConnection, p func(client.TownFrame) bool) client.TownFrame {
		t.Helper()
		for {
			f, e := c.Read(ctx)
			if e != nil {
				t.Fatal(e)
			}
			if p(f) {
				return f
			}
		}
	}
	has := func(f client.TownFrame, id string) bool {
		for _, p := range f.Snapshot.Peers {
			if p.PublicActorID == id {
				return true
			}
		}
		return false
	}
	aa := readUntil(a, func(f client.TownFrame) bool { return has(f, jb.PublicActorID) })
	readUntil(b, func(f client.TownFrame) bool { return has(f, ja.PublicActorID) })
	start := world.Vec{X: aa.Self.X, Y: aa.Self.Y}
	nav := town.RiverNavigator{}
	var dir protocol.Direction
	for _, d := range []protocol.Direction{protocol.DirectionDown, protocol.DirectionUp, protocol.DirectionLeft, protocol.DirectionRight} {
		if nav.Step(start, d) != start {
			dir = d
			break
		}
	}
	if dir == "" {
		t.Fatal("no valid movement step")
	}
	if e = a.SendDirection(ctx, dir); e != nil {
		t.Fatal(e)
	}
	readUntil(a, func(f client.TownFrame) bool { return f.Self.X != start.X || f.Self.Y != start.Y })
	if e = a.SendDirection(ctx, protocol.DirectionStop); e != nil {
		t.Fatal(e)
	}
	readUntil(b, func(f client.TownFrame) bool {
		for _, p := range f.Snapshot.Peers {
			if p.PublicActorID == ja.PublicActorID && (p.X != start.X || p.Y != start.Y) {
				return true
			}
		}
		return false
	})
	for i := 0; i < 48; i++ {
		id := town.Identity{AccountID: fmt.Sprintf("filler-%d", i), SessionID: fmt.Sprintf("filler-session-%d", i), DisplayName: fmt.Sprintf("filler-%d", i)}
		if _, e = q.h.service.Join(id, "town-001"); e != nil {
			t.Fatal(e)
		}
	}
	list, e := api.Channels(ctx, q.token)
	if e != nil || len(list.Channels) != 2 || list.Channels[0].Online != 50 || list.Channels[1].ID != "town-002" {
		t.Fatal(list, e)
	}
	switched, e := api.Join(ctx, q.token, "town-002")
	if e != nil {
		t.Fatal(e)
	}
	next, e := api.DialTown(ctx, q.token, switched)
	if e != nil {
		t.Fatal(e)
	}
	defer next.Close()
	if next.Generation() == a.Generation() || switched.PublicActorID != ja.PublicActorID {
		t.Fatal("wrong switch identity/generation")
	}
	fresh := readUntil(next, func(f client.TownFrame) bool { return true })
	if has(fresh, jb.PublicActorID) || fresh.Snapshot.ChannelID != "town-002" {
		t.Fatal("cross-channel peer")
	}
	readUntil(b, func(f client.TownFrame) bool { return !has(f, ja.PublicActorID) })
	if e = api.Leave(ctx, q.token); e == nil {
		t.Fatal("spawn isn't exit")
	}
	// Actual authored spawn and exit are on the same column; send down and
	// await the authoritative portal reach, never set coordinates.
	if e = next.SendDirection(ctx, protocol.DirectionDown); e != nil {
		t.Fatal(e)
	}
	reached := readUntil(next, func(f client.TownFrame) bool { return r.TownPortalReach(world.Vec{X: f.Self.X, Y: f.Self.Y}) })
	if reached.Generation != next.Generation() {
		t.Fatal("obsolete generation")
	}
	if e = next.SendDirection(ctx, protocol.DirectionStop); e != nil {
		t.Fatal(e)
	}
	if e = api.Leave(ctx, q.token); e != nil {
		t.Fatal(e)
	}
	back := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	farmReadPose(t, back, func(farmservice.FarmPose) bool { return true })
}
