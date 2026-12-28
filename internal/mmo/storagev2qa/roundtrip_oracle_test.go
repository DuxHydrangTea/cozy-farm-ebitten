package storagev2qa

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	r "cozyfarm.local/golang/internal/world/river"
)

// equalV12 is independent of any V2 codec. Pass the reconstructed farm with
// its original snapshot identity, schema and cursor validated by the storage
// test separately. No normalization beyond the existing domain loader.
func equalV12(want, got domain.Farm) error {
	if want.SchemaVersion != got.SchemaVersion || !want.LastSimulatedAt.Equal(got.LastSimulatedAt) {
		return errors.New("schema or clock cursor changed")
	}
	a, err := domain.Decode(want)
	if err != nil {
		return fmt.Errorf("baseline invalid: %w", err)
	}
	b, err := domain.Decode(got)
	if err != nil {
		return fmt.Errorf("reconstructed invalid: %w", err)
	}
	left, err := canonicalJSON(a)
	if err != nil {
		return err
	}
	right, err := canonicalJSON(b)
	if err != nil {
		return err
	}
	if !bytes.Equal(left, right) {
		return errors.New("canonical V12 state differs")
	}
	return nil
}

func TestCanonicalV12OracleNegativeControls(t *testing.T) {
	ctx := context.Background()
	epoch := time.Date(2026, 12, 28, 0, 0, 18, 0, time.UTC)
	base, err := domain.NewFarm(ctx, epoch)
	if err != nil {
		t.Fatal(err)
	}
	// A legal seed, water and harvest fixture gives a nonzero produce count
	// and collection/cursor changes; no arbitrary player save is used.
	for _, step := range []struct {
		at            time.Time
		kind, payload string
	}{
		{epoch, "sow", `{"row":59,"col":94,"crop_id":0}`},
		{epoch, "water", `{"row":59,"col":94}`},
		{epoch.Add(301 * time.Minute), "harvest", `{"row":59,"col":94}`},
	} {
		base, _, err = domain.Execute(ctx, base, step.at, domain.Command{Type: step.kind, Payload: json.RawMessage(step.payload)})
		if err != nil {
			t.Fatalf("synthetic %s: %v", step.kind, err)
		}
	}
	state, err := domain.Decode(base)
	if err != nil {
		t.Fatal(err)
	}
	wheat := r.ProduceItem(r.CropWheat)
	if state.BagQty(wheat) != 100 {
		t.Fatal("fixture harvest not authoritative")
	}
	// Exact same view serialized a second time is the positive control.
	got := base
	got.Data, err = canonicalJSON(state)
	if err != nil || equalV12(base, got) != nil {
		t.Fatal("roundtrip positive control", err)
	}

	for _, tc := range []struct {
		name   string
		mutate func(*r.State)
	}{
		{"coins", func(s *r.State) { s.Coins++ }},
		{"bag", func(s *r.State) { s.Economy.Bag[wheat]-- }},
		{"object-order", func(s *r.State) { s.Objects[3], s.Objects[4] = s.Objects[4], s.Objects[3] }},
		{"clock", func(s *r.State) { s.Realtime.AppliedUnix++ }},
		{"collection", func(s *r.State) { s.Collection = nil }},
		{"growth-rules", func(s *r.State) { s.RealtimeRules.CropMinutes[r.CropWheat]++ }},
		{"weather", func(s *r.State) { s.Remaining++ }},
		{"world-rng-seed", func(s *r.State) { s.Seed++ }},
		{"legacy-wood-counter", func(s *r.State) { s.Wood++ }},
		{"transaction-seq", func(s *r.State) { s.Economy.TransactionSeq++ }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, e := domain.Decode(base)
			if e != nil {
				t.Fatal(e)
			}
			tc.mutate(s)
			candidate := base
			candidate.Data, e = canonicalJSON(s)
			if e != nil {
				t.Fatal(e)
			}
			if bytes.Equal(candidate.Data, base.Data) {
				t.Fatal("negative control did not change encoded state")
			}
			if equalV12(base, candidate) == nil {
				t.Fatal("oracle silently accepted lost/changed field")
			}
		})
	}
}
