package farmservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
)

func TestArmDefinitiveRejectionDoesNotSpendLeaseTombstones(t *testing.T) {
	ctx := context.Background()
	s, repo, clock := testCadence(t, nil)
	l, _ := openTest(t, s, owner, farmID, "a")
	original, err := repo.GetFarm(ctx, owner, farmID)
	if err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 300; n++ {
		q := toolReq(1000+n, 0, "harvest", `{"row":0,"col":0}`)
		out, err := s.ArmAction(ctx, owner, farmID, "a", l, q)
		if !errors.Is(err, domain.ErrInvalidAction) || out.ArmRejectedGeneration != l.generation || out.Ack != nil || out.Receipt != nil {
			t.Fatalf("reject %d: %#v %v", n, out, err)
		}
	}
	e, err := s.movement.acquire(farmID, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if e.actor.pending != nil || len(e.actor.retired) != 0 {
		t.Fatal("rejected ARM consumed pending/tombstone")
	}
	s.movement.release(farmID, e)
	after, err := repo.GetFarm(ctx, owner, farmID)
	if err != nil || after.Revision != original.Revision || !bytes.Equal(after.Data, original.Data) || repo.commits != 0 {
		t.Fatal("rejection changed durable state")
	}
	q := toolReq(2001, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armTest(t, s, l, q) // 300 rejects did not exhaust the original lease.
	other := toolReq(2002, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	out, err := s.ArmAction(ctx, owner, farmID, "a", l, other)
	if !errors.Is(err, ErrActionBusy) || out.ArmRejectedGeneration != l.generation {
		t.Fatal("distinct pending ID rejection", out, err)
	}
	changed := q
	changed.Payload = json.RawMessage(`{"row":59,"col":95,"crop_id":0}`)
	out, err = s.ArmAction(ctx, owner, farmID, "a", l, changed)
	if !errors.Is(err, storage.ErrRequestConflict) || out.ArmRejectedGeneration != 0 {
		t.Fatal("same pending UUID was treated as absent")
	}
	out, err = s.ArmAction(ctx, owner, farmID, "a", l, q)
	if err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionArmed || out.ArmRejectedGeneration != 0 {
		t.Fatal("same ARM replay lost reservation")
	}
	out, err = s.ArmAction(ctx, owner, farmID, "a", MovementLease{}, other)
	if !errors.Is(err, storage.ErrForbidden) || out.ArmRejectedGeneration != 0 {
		t.Fatal("wrong lease proof")
	}
	// The persisted cooldown can reject before the callback. Never prove
	// absence for a matching pending ID, even in this contrived overlap.
	repo.deadlines[farmID] = clock.Now().Add(time.Second)
	out, err = s.ArmAction(ctx, owner, farmID, "a", l, q)
	if !errors.Is(err, storage.ErrActionCooldown) || out.ArmRejectedGeneration != 0 {
		t.Fatal("same pending UUID cooldown unlocked")
	}
	out, err = s.ArmAction(ctx, owner, farmID, "a", l, other)
	if !errors.Is(err, storage.ErrActionCooldown) || out.ArmRejectedGeneration != l.generation {
		t.Fatal("distinct cooldown not proved")
	}
	delete(repo.deadlines, farmID)
	releaseTest(t, s, l, q)
	i, _ := domain.PrepareToolIntent(q)
	clock.Advance(i.ImpactDelay())
	done := s.RunDueActions(ctx, 1)
	if len(done) != 1 || done[0].Receipt == nil || done[0].Err != nil {
		t.Fatal("impact", done)
	}
	out, err = s.ArmAction(ctx, owner, farmID, "a", l, q)
	if err != nil || out.Receipt == nil || !out.Receipt.Replayed || out.ArmRejectedGeneration != 0 || !bytes.Equal(out.Receipt.Response, done[0].Receipt.Response) {
		t.Fatal("receipt replay lost")
	}
	out, err = s.ArmAction(ctx, owner, farmID, "a", l, other)
	if !errors.Is(err, storage.ErrStaleRevision) || out.ArmRejectedGeneration != 0 {
		t.Fatal("stale revision must reconcile")
	}
}
