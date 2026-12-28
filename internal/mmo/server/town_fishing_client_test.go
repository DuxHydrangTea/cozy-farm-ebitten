package server

import (
	"context"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// Actual integrated fishing-enabled HTTP/WebSocket server with the existing
// isolated in-memory QA repository/auth, not PostgreSQL or native GUI.
func TestTownFishingClientNegotiatesAndReplacesLease(t *testing.T) {
	q, _ := newFishingWire(t, true)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	api, e := client.New(q.url)
	if e != nil {
		t.Fatal(e)
	}
	farm := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	farmReadPose(t, farm, func(farmservice.FarmPose) bool { return true })
	joined, e := api.Join(ctx, q.token, "town-001")
	if e != nil {
		t.Fatal(e)
	}
	legacy, e := api.DialTown(ctx, q.token, joined)
	if e != nil {
		t.Fatal(e)
	}
	defer legacy.Close()
	if _, e = legacy.Read(ctx); e != nil {
		t.Fatalf("legacy got lease frame: %v", e)
	}
	if _, ok := legacy.FishingModeLease(); ok {
		t.Fatal("legacy fishing enabled")
	}
	fishing, e := api.DialTownFishing(ctx, q.token, joined)
	if e != nil {
		t.Fatal(e)
	}
	defer fishing.Close()
	if _, e = fishing.Read(ctx); e != nil {
		t.Fatal(e)
	}
	lease, ok := fishing.FishingModeLease()
	if !ok || lease.TownGeneration == 0 || lease.FarmGeneration != 0 {
		t.Fatal(lease, ok)
	}
	q.h.mu.Lock()
	serverGen := q.h.sockets[q.p.AccountID].lease.Generation()
	q.h.mu.Unlock()
	if lease.TownGeneration != serverGen {
		t.Fatal("local generation substituted for server", lease, serverGen)
	}
	next, e := api.DialTownFishing(ctx, q.token, joined)
	if e != nil {
		t.Fatal(e)
	}
	defer next.Close()
	if _, e = next.Read(ctx); e != nil {
		t.Fatal(e)
	}
	nl, ok := next.FishingModeLease()
	if !ok || nl.TownGeneration == lease.TownGeneration || next.Generation() == fishing.Generation() {
		t.Fatal("stale generation reused")
	}
	deadline, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	for {
		if _, e = fishing.Read(deadline); e != nil {
			break
		}
	}
	if _, ok = fishing.FishingModeLease(); ok {
		t.Fatal("replaced socket kept lease after closure")
	}
}
