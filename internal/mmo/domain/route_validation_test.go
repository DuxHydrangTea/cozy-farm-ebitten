package domain

import (
	"bytes"
	"context"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"
)

// Compare candidate receipt/snapshot and loaded view with and without a
// geometry witness. The optional dense fixture is never shipped in Git.
func TestToolImpactRouteWitnessExactBytes(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 30, 1, 0, 11, 0, time.UTC)
	f, err := NewFarm(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("COZY_P22_FIXTURE"); path != "" {
		raw, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		var state r.State
		if e = json.Unmarshal(raw, &state); e != nil {
			t.Fatal(e)
		}
		f = Farm{SchemaVersion: SchemaVersion, LastSimulatedAt: time.Unix(state.Realtime.AppliedUnix, 0).UTC(), Data: raw}
	}
	s, err := DecodeWithRouteWitness(f, nil)
	if err != nil {
		t.Fatal(err)
	}
	pos := r.Locate(s.Player)
	var lock ToolLock
	found := false
	for _, kind := range []protocol.CommandType{protocol.CommandHarvest, protocol.CommandHoe, protocol.CommandWater} {
		for dy := -4; dy <= 4 && !found; dy++ {
			for dx := -4; dx <= 4 && !found; dx++ {
				q := pos.Add(dy, dx)
				i, e := PrepareToolIntent(protocol.ToolActionRequest{RequestID: "00000000-0000-4000-8000-000000000013", ExpectedRevision: 0, Type: kind, Payload: json.RawMessage(fmt.Sprintf(`{"row":%d,"col":%d}`, q.Row, q.Col))})
				if e == nil {
					lock, e = LockTool(s, s.Player, i)
					found = e == nil
				}
			}
		}
		if found {
			break
		}
	}
	if !found {
		t.Fatal("no eligible tool in fixture")
	}
	for _, observed := range []time.Time{f.LastSimulatedAt, f.LastSimulatedAt.Add(time.Minute)} {
		cold, cr, _, e := ExecuteToolImpactWithRouteWitness(ctx, f, observed, lock, 0, nil)
		if e != nil {
			t.Fatal(e)
		}
		warm, wr, w, e := ExecuteToolImpactWithRouteWitness(ctx, f, observed, lock, 0, s.RouteWitness())
		if e != nil {
			t.Fatal(e)
		}
		a, _ := json.Marshal(cr)
		b, _ := json.Marshal(wr)
		if !bytes.Equal(cold.Data, warm.Data) || !bytes.Equal(a, b) || !cold.LastSimulatedAt.Equal(warm.LastSimulatedAt) {
			t.Fatal("witness changed durable bytes")
		}
		v, e := DecodeWithRouteWitness(warm, w)
		if e != nil {
			t.Fatal(e)
		}
		legacy, e := Decode(cold)
		if e != nil {
			t.Fatal(e)
		}
		a, _ = json.Marshal(v)
		b, _ = json.Marshal(legacy)
		if !bytes.Equal(a, b) {
			t.Fatal("witness changed loaded view")
		}
	}
}
