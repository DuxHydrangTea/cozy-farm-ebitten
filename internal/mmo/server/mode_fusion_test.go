package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// Both features use the same real TCP admission gate. Auth/repository are
// synthetic in-memory fixtures; this is not a native or PostgreSQL witness.
func TestFishingIndoorMutualModeExclusionActualTCP(t *testing.T) {
	indoorRegistry(t)
	t.Run("active fishing blocks new indoor entry", func(t *testing.T) {
		q, _ := newFishingWire(t, false)
		c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
		initial := farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
		farmSend(t, c, `{"type":"move","seq":1,"direction":"up"}`)
		farmReadPose(t, c, func(v farmservice.FarmPose) bool { return v.AckSeq >= 1 && v.Facing == protocol.DirectionUp })
		farmSend(t, c, `{"type":"move","seq":2,"direction":"stop"}`)
		p := farmReadPose(t, c, func(v farmservice.FarmPose) bool {
			return v.AckSeq >= 2 && !v.Moving && v.Facing == protocol.DirectionUp
		})
		var ack fishingAck
		raw := callFishing(t, q, protocol.RouteFishingStart, q.token, protocol.FarmGenerationHeader, p.Generation, fishStartBody(fishingRID(71), 0), 200)
		if json.Unmarshal(raw, &ack) != nil || ack.Handle == nil {
			t.Fatal(string(raw))
		}
		before, err := q.repo.GetFarm(context.Background(), q.p.AccountID, q.p.FarmID)
		if err != nil {
			t.Fatal(err)
		}
		blocked := callFishing(t, q, protocol.RouteIndoorEnter, q.token, protocol.FarmGenerationHeader, initial.Generation, indoorRev(before.Revision), 409)
		if !bytes.Contains(blocked, []byte(protocol.CodeActionBusy)) {
			t.Fatalf("wrong indoor denial %s", blocked)
		}
		callFishing(t, q, protocol.RouteFishingStatus, q.token, protocol.FarmGenerationHeader, p.Generation, fishHandleBody(ack.Handle), 200)
		after, err := q.repo.GetFarm(context.Background(), q.p.AccountID, q.p.FarmID)
		if err != nil || after.Revision != before.Revision || !bytes.Equal(after.Data, before.Data) {
			t.Fatal("blocked entry mutated save", err)
		}
		callFishing(t, q, protocol.RouteFishingClose, q.token, protocol.FarmGenerationHeader, p.Generation, fishHandleBody(ack.Handle), 200)
	})
	t.Run("indoor lease excludes fishing and tools", func(t *testing.T) {
		q, _ := newFishingWire(t, false)
		f, st, _ := indoorStateFarm(t, q)
		cp, err := domain.CheckpointPose(context.Background(), f, st.Objects[0].Door().Center())
		if err != nil {
			t.Fatal(err)
		}
		check, err := domain.Decode(cp)
		if err != nil || !check.NearInteriorEntrance() {
			t.Fatal("invalid fixture entry", err)
		}
		q.repo.mu.Lock()
		snap := q.repo.farms[q.p.FarmID]
		snap.Data = cp.Data
		q.repo.farms[q.p.FarmID] = snap
		q.repo.mu.Unlock()
		farm := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
		p := farmReadPose(t, farm, func(farmservice.FarmPose) bool { return true })
		indoorCall(t, q, "POST", protocol.RouteIndoorEnter, q.token, protocol.FarmGenerationHeader, indoorGen(p.Generation), indoorRev(0), 200)
		farmWaitClosed(t, farm)
		room := q.dial(t, protocol.RouteIndoorWS, q.token, "", 101)
		inside := indoorRead(t, room, func(protocol.IndoorPose) bool { return true })
		before, err := q.repo.GetFarm(context.Background(), q.p.AccountID, q.p.FarmID)
		if err != nil {
			t.Fatal(err)
		}
		callFishing(t, q, protocol.RouteFishingStart, q.token, protocol.FarmGenerationHeader, p.Generation, fishStartBody(fishingRID(72), before.Revision), 403)
		callFishing(t, q, protocol.RouteFishingAction, q.token, protocol.FarmGenerationHeader, p.Generation, fishActionBody(fishingRID(73), before.Revision, "introduce", 0, true), 403)
		tool := fmt.Sprintf(`{"request_id":%q,"expected_revision":%d,"type":"sow","payload":{"row":59,"col":94,"crop_id":0}}`, fishingRID(74), before.Revision)
		callFishing(t, q, protocol.RouteFarmActionArm, q.token, protocol.FarmGenerationHeader, p.Generation, tool, 403)
		after, err := q.repo.GetFarm(context.Background(), q.p.AccountID, q.p.FarmID)
		if err != nil || after.Revision != before.Revision || !bytes.Equal(after.Data, before.Data) {
			t.Fatal("indoor fishing mutated save", err)
		}
		pose := indoorRead(t, room, func(v protocol.IndoorPose) bool { return v.ServerTick > inside.ServerTick })
		if pose.Generation != inside.Generation || pose.Revision != inside.Revision {
			t.Fatal("indoor mode lost", pose)
		}
	})
}
