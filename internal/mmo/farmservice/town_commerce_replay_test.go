package farmservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/storage"
)

func TestM2TownCommerceLocalOrderReplay(t *testing.T) {
	s, repo, clock := testService(t)
	ctx := context.Background()
	snap, st := stateAt(t, repo, owner, farmID)
	o := st.LocalOrder()
	for _, line := range o.Lines {
		st.Economy.Bag[line.Item] = line.Quantity
	}
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	snap.Data = data
	repo.farms[farmID] = snap
	const id = "123e4567-e89b-42d3-a456-426614174010"
	cmd := domain.Command{Type: "local_order", Payload: json.RawMessage(`{"sequence":0}`)}
	first, err := s.Command(ctx, owner, farmID, id, 0, cmd)
	if err != nil || first.Revision != 1 {
		t.Fatal(first, err)
	}
	_, err = s.Command(ctx, owner, farmID, "123e4567-e89b-42d3-a456-426614174011", 1, domain.Command{Type: "cut_fodder", Payload: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Minute)
	replay, err := s.Command(ctx, owner, farmID, id, 0, cmd)
	if err != nil || !replay.Replayed || !bytes.Equal(first.Response, replay.Response) || repo.commits != 2 {
		t.Fatal(replay, err)
	}
	if _, err = s.Command(ctx, owner, farmID, id, 0, domain.Command{Type: "local_order", Payload: json.RawMessage(`{"sequence":1}`)}); !errors.Is(err, storage.ErrRequestConflict) {
		t.Fatal(err)
	}
	if _, err = s.Command(ctx, stranger, farmID, id, 0, cmd); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal(err)
	}
	before, _ := stateAt(t, repo, owner, farmID)
	if _, err = s.Command(ctx, owner, farmID, "123e4567-e89b-42d3-a456-426614174012", 2, cmd); !errors.Is(err, domain.ErrInvalidAction) {
		t.Fatal(err)
	}
	after, _ := stateAt(t, repo, owner, farmID)
	if !bytes.Equal(before.Data, after.Data) || before.Revision != after.Revision || repo.commits != 2 {
		t.Fatal("failed duplicate changed snapshot")
	}
}
