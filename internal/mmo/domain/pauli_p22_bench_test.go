package domain

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func BenchmarkPauliP22ImpactAndPublish(b *testing.B) {
	p := os.Getenv("COZY_P22_FIXTURE")
	if p == "" {
		b.Skip("authorized fixture required")
	}
	raw, e := os.ReadFile(p)
	if e != nil {
		b.Fatal(e)
	}
	var state r.State
	if e = json.Unmarshal(raw, &state); e != nil {
		b.Fatal(e)
	}
	f := Farm{SchemaVersion: SchemaVersion, LastSimulatedAt: time.Unix(state.Realtime.AppliedUnix, 0).UTC(), Data: raw}
	s, e := Decode(f)
	if e != nil {
		b.Fatal(e)
	}
	var lock ToolLock
	found := false
	at := r.Locate(s.Player)
	for dy := -4; dy <= 4 && !found; dy++ {
		for dx := -4; dx <= 4 && !found; dx++ {
			q := at.Add(dy, dx)
			if !q.Valid() {
				continue
			}
			req := protocol.ToolActionRequest{RequestID: "00000000-0000-4000-8000-000000000013", ExpectedRevision: 0, Type: protocol.CommandHarvest, Payload: json.RawMessage(fmt.Sprintf(`{"row":%d,"col":%d}`, q.Row, q.Col))}
			i, err := PrepareToolIntent(req)
			if err != nil {
				continue
			}
			lock, err = LockTool(s, s.Player, i)
			found = err == nil
		}
	}
	if !found {
		b.Fatal("no ripe reachable harvest")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		next, _, w, e := ExecuteToolImpactWithRouteWitness(context.Background(), f, f.LastSimulatedAt, lock, 0, nil)
		if e != nil {
			b.Fatal(e)
		}
		if _, e = DecodeWithRouteWitness(next, w); e != nil {
			b.Fatal(e)
		}
	}
}
