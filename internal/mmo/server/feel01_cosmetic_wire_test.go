package server

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestFEEL01CosmeticWireIdle(t *testing.T) {
	q := farmWireStart(t, false)
	c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	first := farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
	q.repo.mu.Lock()
	before := farmWireCloneSnapshot(q.repo.farms[q.p.FarmID])
	commits := q.repo.commits
	q.repo.mu.Unlock()
	// Separate client-side pure presentation view of the same actual herd.
	s, err := domain.Decode(domain.Farm{SchemaVersion: before.SchemaVersion, LastSimulatedAt: before.LastSimulatedAt, Data: before.Data})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	frames := 0
	for frames < 12 {
		for i, o := range s.Objects {
			if !o.Kind.Pen() {
				continue
			}
			for slot := range o.Herd {
				if _, ok := s.LivestockPoseAtRealtime(i, slot, float64(frames)/10); !ok {
					t.Fatal("missing livestock pose")
				}
			}
		}
		raw := farmReadRaw(t, c, ctx)
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		// V1 live pose is closed: player only, never herd/bee/butterfly.
		for _, key := range []string{"type", "generation", "ack_seq", "revision", "server_tick", "x", "y", "facing", "moving"} {
			if _, ok := fields[key]; !ok {
				t.Fatalf("missing %s", key)
			}
			delete(fields, key)
		}
		if len(fields) != 0 {
			t.Fatalf("unexpected fields: %v", fields)
		}
		var p farmservice.FarmPose
		if err := json.Unmarshal(raw, &p); err != nil || p.Type != "farm_pose" || p.Generation != first.Generation || p.AckSeq != first.AckSeq || p.X != first.X || p.Y != first.Y || p.Revision != first.Revision || p.Moving {
			t.Fatalf("idle pose changed: %+v, err=%v", p, err)
		}
		frames++
	}
	q.repo.mu.Lock()
	after := farmWireCloneSnapshot(q.repo.farms[q.p.FarmID])
	finalCommits := q.repo.commits
	q.repo.mu.Unlock()
	if finalCommits != commits || after.Revision != before.Revision || !bytes.Equal(before.Data, after.Data) {
		t.Fatal("visual frames wrote farm data")
	}
	t.Logf("%d idle WS frames, only player pose, no storage mutation", frames)
	// Malformed fake cosmetic coordinates cannot enter the direction protocol.
	for _, payload := range []string{
		`{"type":"move","seq":1,"direction":"stop","animal_id":1}`,
		`{"type":"move","seq":1,"direction":"stop","x":10,"y":10}`,
		`{"type":"move","seq":1,"direction":"stop","bee":{"x":10,"y":20}}`,
	} {
		if _, err := protocol.DecodeMove([]byte(payload)); err == nil {
			t.Fatalf("accepted cosmetic input %s", payload)
		}
	}
}
