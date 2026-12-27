package farmservice

import (
	"context"
	"fmt"
	"testing"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
)

// CPU-only benchmark of collision/projection/pose routing, not WS/HTTP/DB.
func BenchmarkMovement100Actors(b *testing.B) {
	ctx := context.Background()
	repo := &fakeRepo{farms: map[string]storage.Snapshot{}, receipts: map[string]savedReceipt{}}
	s, err := New(repo, realtime.NewFakeClock(start))
	if err != nil {
		b.Fatal(err)
	}
	f, err := domain.NewFarm(ctx, start)
	if err != nil {
		b.Fatal(err)
	}
	leases := make([]MovementLease, 100)
	for i := range leases {
		id := fmt.Sprintf("farm-%d", i)
		who := fmt.Sprintf("owner-%d", i)
		repo.farms[id] = storage.Snapshot{FarmID: id, OwnerID: who, SchemaVersion: f.SchemaVersion, LastSimulatedAt: f.LastSimulatedAt, Data: f.Data}
		l, _, err := s.OpenMovement(ctx, who, id, "session")
		if err != nil {
			b.Fatal(err)
		}
		leases[i] = l
	}
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		// Refresh bounded input every 20 ticks, direction alternates
		// across the starter field so the actors continue moving.
		if i%20 == 0 {
			d := protocol.DirectionRight
			if i%40 == 20 {
				d = protocol.DirectionLeft
			}
			for _, l := range leases {
				if err = s.MoveInput(l, uint64(i+1), d); err != nil {
					b.Fatal(err)
				}
			}
		}
		s.TickMovement()
	}
	b.StopTimer()
	if repo.commits != 0 {
		b.Fatal("tick benchmark wrote DB")
	}
}
