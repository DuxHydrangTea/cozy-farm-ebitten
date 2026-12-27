package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	r "cozyfarm.local/golang/internal/world/river"
)

var epoch = time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)

func fresh(t *testing.T) Farm {
	t.Helper()
	f, err := NewFarm(context.Background(), epoch)
	if err != nil {
		t.Fatal(err)
	}
	if f.SchemaVersion != 12 || !f.LastSimulatedAt.Equal(epoch) {
		t.Fatal("wrong new snapshot metadata")
	}
	return f
}
func decoded(t *testing.T, f Farm) *r.State {
	t.Helper()
	s, err := Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func action(t *testing.T, f Farm, when time.Time, kind, payload string) (Farm, Result) {
	t.Helper()
	next, res, err := Execute(context.Background(), f, when, Command{kind, json.RawMessage(payload)})
	if err != nil {
		t.Fatal(err)
	}
	return next, res
}
func TestNativeFarmLifecycleAuthoritativeYield(t *testing.T) {
	ctx := context.Background()
	f := fresh(t)
	q := r.At(59, 94)
	p := decoded(t, f)
	before := bytes.Clone(f.Data)
	initialSeed := p.BagQty(r.SeedItem(r.CropWheat))
	planted, res := action(t, f, epoch, "sow", `{"row":59,"col":94,"crop_id":0}`)
	s := decoded(t, planted)
	if res.Affected != 1 || !s.Fields[q.ID()].Planted || s.Fields[q.ID()].Growth != 0 || s.BagQty(r.SeedItem(r.CropWheat)) != initialSeed-1 {
		t.Fatal("plant failed")
	}
	if !bytes.Equal(before, f.Data) {
		t.Fatal("input snapshot mutated")
	}
	watered, res := action(t, planted, epoch, "water", `{"row":59,"col":94}`)
	w := decoded(t, watered)
	if res.Affected != 1 || w.Fields[q.ID()].Moist != 100 || w.Can != s.Can-1 {
		t.Fatal("water failed")
	}
	_, _, err := Execute(ctx, watered, epoch.Add(299*time.Minute), Command{"harvest", json.RawMessage(`{"row":59,"col":94}`)})
	if !errors.Is(err, ErrInvalidAction) {
		t.Fatalf("early harvest accepted: %v", err)
	}
	harvestAt := epoch.Add(301 * time.Minute)
	harvested, res := action(t, watered, harvestAt, "harvest", `{"row":59,"col":94}`)
	h := decoded(t, harvested)
	if res.Affected != 1 || res.ItemID == nil || *res.ItemID != int(r.ProduceItem(r.CropWheat)) || res.Quantity != 100 ||
		h.BagQty(r.ProduceItem(r.CropWheat)) != 100 || h.Fields[q.ID()].Planted || h.Coins != w.Coins {
		t.Fatalf("V12 server yield incorrect %+v", res)
	}
	if !harvested.LastSimulatedAt.Equal(harvestAt) {
		t.Fatal("timestamp mismatch")
	}
	_, _, err = Execute(ctx, harvested, harvestAt, Command{"harvest", json.RawMessage(`{"row":59,"col":94}`)})
	if !errors.Is(err, ErrInvalidAction) {
		t.Fatal("double harvest", err)
	}
}
func TestStrictActionsAndNoClientAuthority(t *testing.T) {
	f := fresh(t)
	before := bytes.Clone(f.Data)
	tests := []Command{
		{"sow", json.RawMessage(`{"row":59,"col":94}`)},
		{"sow", json.RawMessage(`{"row":59,"col":94,"crop_id":256}`)},
		{"sow", json.RawMessage(`{"row":59,"col":94,"crop_id":-1}`)},
		{"sow", json.RawMessage(`{"row":59,"col":94,"crop_id":0,"coins":999999}`)},
		{"sow", json.RawMessage(`{"row":59,"col":94,"crop_id":0,"yield":999999}`)},
		{"sow", json.RawMessage(`{"row":59,"col":94,"crop_id":0,"timestamp":"2030-01-01"}`)},
		{"sow", json.RawMessage(`{"row":59,"col":94,"crop_id":0,"player":{"x":10,"y":10}}`)},
		{"sow", json.RawMessage(`{"row":0,"row":59,"col":94,"crop_id":0}`)},
		{"sow", json.RawMessage(`{"row":null,"col":94,"crop_id":0}`)},
		{"sow", json.RawMessage(`{"row":59.0,"col":94,"crop_id":0}`)},
		{"sow", json.RawMessage(`{"row":59,"col":94,"crop_id":0} {}`)},
		{"sow", json.RawMessage(`{"row":20000,"col":94,"crop_id":0}`)},
		{"sow", json.RawMessage(`{"row":0,"col":0,"crop_id":0}`)},
		{"water", json.RawMessage(`{"row":59,"col":94,"level":4}`)},
		{"water", json.RawMessage(`{"row":59,"col":94,"crop_id":0}`)},
		{"harvest", json.RawMessage(`{"row":59,"col":94,"quantity":100000}`)},
		{"sync", json.RawMessage(`{}`)},
	}
	for _, cmd := range tests {
		next, _, err := Execute(context.Background(), f, epoch, cmd)
		if !errors.Is(err, ErrInvalidAction) || next.Data != nil {
			t.Fatalf("accepted %s %s : %v", cmd.Type, cmd.Payload, err)
		}
		if !bytes.Equal(before, f.Data) {
			t.Fatal("mutated invalid input")
		}
	}
}
func TestBoundedCatchupAtomicSnapshotAndRollback(t *testing.T) {
	ctx := context.Background()
	f := fresh(t)
	later := epoch.Add(24*time.Hour + 22*time.Second)
	_, _, err := Execute(ctx, f, later, Command{"sow", json.RawMessage(`{"row":59,"col":94,"crop_id":0}`)})
	if !errors.Is(err, ErrCatchupRequired) {
		t.Fatal("unbounded command catchup", err)
	}
	a, err := Sync(ctx, f, later)
	if err != nil {
		t.Fatal(err)
	}
	if a.RemainingMinutes != 720 || !a.Changed || !a.Farm.LastSimulatedAt.Equal(epoch.Add(12*time.Hour)) {
		t.Fatalf("first sync %+v", a)
	}
	b, err := Sync(ctx, a.Farm, later)
	if err != nil {
		t.Fatal(err)
	}
	if b.RemainingMinutes != 0 || !b.Farm.LastSimulatedAt.Equal(later) {
		t.Fatal("partial seconds lost")
	}
	s := decoded(t, f)
	plan, err := s.Realtime.Plan(later, 1440)
	if err != nil {
		t.Fatal(err)
	}
	one, err := s.StageRealtimeChunk(plan)
	if err != nil {
		t.Fatal(err)
	}
	oneFarm, err := encode(ctx, one)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(oneFarm.Data, b.Farm.Data) {
		t.Fatal("chunk changed economy or clock")
	}
	noChange, err := Sync(ctx, b.Farm, later)
	if err != nil || noChange.Changed || !bytes.Equal(noChange.Farm.Data, b.Farm.Data) {
		t.Fatal("repeated observation writes")
	}
	noChange.Farm.Data[0] = 'x'
	if b.Farm.Data[0] == 'x' {
		t.Fatal("aliases repository bytes")
	}
	if _, err = Sync(ctx, b.Farm, later.Add(-time.Second)); !errors.Is(err, ErrClockBackwards) {
		t.Fatal("rollback not rejected")
	}
	bad := b.Farm
	bad.LastSimulatedAt = later.Add(time.Second)
	if _, err = Decode(bad); !errors.Is(err, ErrSnapshot) {
		t.Fatal("mismatched stamp accepted")
	}
	bad = b.Farm
	bad.SchemaVersion = 11
	if _, err = Decode(bad); !errors.Is(err, ErrSnapshot) {
		t.Fatal("mismatched schema accepted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = Sync(canceled, b.Farm, later); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation")
	}
}

func TestPrepareCommandFingerprintAndDeterministicCallback(t *testing.T) {
	ctx := context.Background()
	f := fresh(t)
	cmd := Command{"sow", json.RawMessage(`{"row":59,"col":94,"crop_id":0}`)}
	first, err := PrepareCommand(ctx, epoch, 7, cmd)
	if err != nil {
		t.Fatal(err)
	}
	reordered, err := PrepareCommand(ctx, epoch.Add(time.Hour), 7, Command{"sow", json.RawMessage(`{ "crop_id":0,"col":94,"row":59 }`)})
	if err != nil || first.Hash != reordered.Hash {
		t.Fatal("equivalent retry produced different fingerprint", err)
	}
	laterRev, err := PrepareCommand(ctx, epoch, 8, cmd)
	if err != nil || laterRev.Hash == first.Hash {
		t.Fatal("hash did not bind revision")
	}
	otherTarget, err := PrepareCommand(ctx, epoch, 7, Command{"sow", json.RawMessage(`{"row":59,"col":95,"crop_id":0}`)})
	if err != nil || otherTarget.Hash == first.Hash {
		t.Fatal("hash did not bind target")
	}
	cmd.Payload[0] = '[' // external mutation cannot alter prepared callback
	a, ra, err := first.Mutate(f)
	if err != nil {
		t.Fatal(err)
	}
	b, rb, err := first.Mutate(f)
	if err != nil || !bytes.Equal(a.Data, b.Data) || !bytes.Equal(ra, rb) {
		t.Fatal("callback not deterministic")
	}
	var res Result
	if err = json.Unmarshal(ra, &res); err != nil || res.Affected != 1 {
		t.Fatal("invalid stable receipt", err)
	}
}

func TestAuthoritativeBagFullAndTownDenial(t *testing.T) {
	f := fresh(t)
	s := decoded(t, f)
	q := r.At(59, 94)
	p := s.Fields[q.ID()]
	p.Planted = true
	p.Crop = r.CropWheat
	p.Growth = 1
	s.Fields[q.ID()] = p
	// Fill all slots with an unrelated item under the same V12 stack rules.
	s.Economy.Bag = map[r.FarmItem]int{r.RationItem: s.ItemStackLimit(r.RationItem) * r.BagSlots}
	full, err := encode(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := Execute(context.Background(), full, epoch, Command{"harvest", json.RawMessage(`{"row":59,"col":94}`)})
	if !errors.Is(err, ErrBagFull) || next.Data != nil {
		t.Fatal("full bag harvest", err)
	}
	if !decoded(t, full).Fields[q.ID()].Planted {
		t.Fatal("lost crop")
	}
	s = decoded(t, f)
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("can't enter town")
	}
	town, err := encode(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = Execute(context.Background(), town, epoch, Command{"sow", json.RawMessage(`{"row":59,"col":94,"crop_id":0}`)}); !errors.Is(err, ErrInvalidAction) {
		t.Fatal("town mutation allowed", err)
	}
}
