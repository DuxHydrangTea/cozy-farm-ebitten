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
	r "cozyfarm.local/golang/internal/world/river"
)

func TestM2InventoryReplayAndRevision(t *testing.T) {
	s, repo, clock := testService(t)
	ctx := context.Background()
	snap, st := stateAt(t, repo, owner, farmID)
	st.Economy.Bag[r.ProduceItem(r.CropWheat)] = 250
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	snap.Data = data
	repo.farms[farmID] = snap
	const id = "123e4567-e89b-42d3-a456-426614174000"
	command := domain.Command{Type: "ship", Payload: json.RawMessage(`{"item_id":32,"quantity":100}`)}
	first, err := s.Command(ctx, owner, farmID, id, 0, command)
	if err != nil || first.Revision != 1 {
		t.Fatal(first, err)
	}
	const secondID = "123e4567-e89b-42d3-a456-426614174001"
	_, err = s.Command(ctx, owner, farmID, secondID, 1, domain.Command{Type: "withdraw_ship", Payload: json.RawMessage(`{"item_id":32,"quantity":10}`)})
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Minute)
	reordered := domain.Command{Type: "ship", Payload: json.RawMessage(`{"quantity":100,"item_id":32}`)}
	replay, err := s.Command(ctx, owner, farmID, id, 0, reordered)
	if err != nil || !replay.Replayed || !bytes.Equal(first.Response, replay.Response) || repo.commits != 2 {
		t.Fatal(replay, err)
	}
	for _, tc := range []struct {
		rev int64
		cmd domain.Command
	}{
		{0, domain.Command{Type: "ship", Payload: json.RawMessage(`{"item_id":32,"quantity":101}`)}},
		{1, command},
	} {
		if _, err = s.Command(ctx, owner, farmID, id, tc.rev, tc.cmd); !errors.Is(err, storage.ErrRequestConflict) {
			t.Fatal(err)
		}
	}
	before, st := stateAt(t, repo, owner, farmID)
	if st.BagQty(r.ProduceItem(r.CropWheat)) != 160 || st.ShipQty(r.ProduceItem(r.CropWheat)) != 90 || before.Revision != 2 {
		t.Fatal(st.BagQty(r.ProduceItem(r.CropWheat)), before.Revision)
	}
	if _, err = s.Command(ctx, owner, farmID, "123e4567-e89b-42d3-a456-426614174002", 2, domain.Command{Type: "ship", Payload: json.RawMessage(`{"item_id":32,"quantity":99999}`)}); !errors.Is(err, domain.ErrInvalidAction) {
		t.Fatal(err)
	}
	after, _ := stateAt(t, repo, owner, farmID)
	if !bytes.Equal(before.Data, after.Data) || before.Revision != after.Revision || repo.commits != 2 {
		t.Fatal("rejected mutation committed")
	}
}
