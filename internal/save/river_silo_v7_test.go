package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func siloSaveJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSiloAcquireSaveV7AndCAS(t *testing.T) {
	s := r.New()
	if r.Silo != 26 || r.Hive != 27 || len(s.Stock) != 28 {
		t.Fatal("Silo must append SKU 26 without moving old slots")
	}
	s.Coins = 119
	path := filepath.Join(t.TempDir(), "river.json")
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	// Model the real V1–V6 fixed-width 26-slot wire array, not a save
	// which has already been rewritten by the new application.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(siloSaveJSON(t, s), &raw); err != nil {
		t.Fatal(err)
	}
	raw["Stock"] = siloSaveJSON(t, s.Stock[:26])
	old := siloSaveJSON(t, raw)
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	a, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	stale, staleRev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	desk := &memoryRiverRecord{primary: bytes.Clone(old)}
	web, writeWeb, err := OpenRiverRecord(desk)
	if err != nil {
		t.Fatal(err)
	}
	for _, live := range []*r.State{a, web} {
		before := siloSaveJSON(t, live)
		_ = live.SiloView(-1)
		if live.Place(r.Object{Kind: r.Silo, Foot: r.At(42, 81)}, -1, false) == "" ||
			live.Acquire(r.Silo, false) == "Đã thêm vào kho xây dựng" ||
			live.Acquire(r.Silo, true) == "Đã thêm vào kho xây dựng" ||
			!bytes.Equal(before, siloSaveJSON(t, live)) || live.Version != 1 || live.Silo != nil {
			t.Fatal("preview or failed purchase changed legacy save")
		}
		live.Coins = 120
		if live.Acquire(r.Silo, false) != "Đã thêm vào kho xây dựng" ||
			live.Version != r.BuildExpandSaveVersion || live.Silo == nil || live.Silo.Auto ||
			live.Silo.Rations != 0 || live.Stock[r.Silo] != 1 || live.Coins != 0 || live.SiloCapacity() != 0 {
			t.Fatal("successful unplaced acquire did not atomically migrate")
		}
	}
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(old, b) || !bytes.Equal(old, desk.primary) {
		t.Fatal("open/preview wrote outside explicit save", err)
	}
	if err := SaveRiverObserved(path, a, &rev); err != nil {
		t.Fatal(err)
	}
	if err := writeWeb(web); err != nil {
		t.Fatal(err)
	}
	if err := SaveRiverObserved(path, stale, &staleRev); !errors.Is(err, ErrRiverSaveConflict) {
		t.Fatal("stale writer accepted", err)
	}
	reloaded, _, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	reloadedWeb, _, err := OpenRiverRecord(desk)
	if err != nil {
		t.Fatal(err)
	}
	for _, live := range []*r.State{reloaded, reloadedWeb} {
		if live.Version != r.BuildExpandSaveVersion || live.Silo == nil || live.Stock[r.Silo] != 1 ||
			live.Coins != 0 || live.SiloCapacity() != 0 {
			t.Fatal("unplaced silo stock/coins failed to persist")
		}
	}
}

func TestSiloIntegratedPlacementMoveAndReturn(t *testing.T) {
	s := r.New()
	s.Wood = 60
	if s.Acquire(r.Silo, true) != "Đã thêm vào kho xây dựng" || s.Wood != 0 {
		t.Fatal("60-wood craft")
	}
	o := r.Object{Kind: r.Silo, Foot: r.At(42, 81)}
	before := siloSaveJSON(t, s)
	if why := s.Place(o, -1, false); why != "" || !bytes.Equal(before, siloSaveJSON(t, s)) {
		t.Fatalf("real placement preview failed or mutated: %q", why)
	}
	if why := s.Place(o, -1, true); why != "" || s.Stock[r.Silo] != 0 || s.SiloCapacity() != 120 {
		t.Fatalf("real silo did not place: %q", why)
	}
	if !s.Fits(o.Door().Center()) || s.Fits(o.Anchor()) || s.Routes() != "" {
		t.Fatal("collider or door route disagrees with registry")
	}
	i := s.Index(o.Foot)
	s.Player = o.Door().Center()
	s.Economy.Bag[r.RationItem] = 5
	ticket, err := s.BeginSiloAction(i, r.SiloDeposit, 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CommitSiloAction(ticket); err != nil {
		t.Fatal(err)
	}
	if _, status := s.PreviewBuildingReturn(o.Foot); status != r.BuildingReturnHasPayload {
		t.Fatal("last occupied silo was reclaimable")
	}
	moved := o
	moved.Foot = r.At(42, 82)
	if why := s.Place(moved, i, true); why != "" || s.Silo.Rations != 5 || s.SiloCapacity() != 120 {
		t.Fatalf("move did not preserve shared reserve: %q", why)
	}
	m := &memoryRiverRecord{}
	_, write, err := OpenRiverRecord(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := write(s); err != nil {
		t.Fatal(err)
	}
	s, _, err = OpenRiverRecord(m)
	if err != nil {
		t.Fatal(err)
	}
	if s.Silo == nil || s.Silo.Rations != 5 || s.SiloCapacity() != 120 || s.Index(moved.Foot) < 0 {
		t.Fatal("placed silo/reserve lost after reload")
	}
	i = s.Index(moved.Foot)
	s.Player = moved.Door().Center()
	ticket, err = s.BeginSiloAction(i, r.SiloWithdraw, 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CommitSiloAction(ticket); err != nil {
		t.Fatal(err)
	}
	q, status := s.PreviewBuildingReturn(moved.Foot)
	if status != r.BuildingReturnReady || s.CommitBuildingReturn(q) != r.BuildingReturnDone ||
		s.Stock[r.Silo] != 1 || s.Silo == nil || s.Silo.Rations != 0 || s.SiloCapacity() != 0 ||
		s.Version != r.BuildExpandSaveVersion || s.BagQty(r.RationItem) != 5 {
		t.Fatal("reclaim lost resources or downgraded save")
	}
}

func TestSiloV7RejectsDowngradeAndFakedMarkers(t *testing.T) {
	s := r.New()
	s.Coins = 120
	if s.Acquire(r.Silo, false) != "Đã thêm vào kho xây dựng" {
		t.Fatal("acquire setup")
	}
	s.Version = r.PenSaveVersion
	if _, err := decodeRiver(siloSaveJSON(t, s)); err == nil {
		t.Fatal("V6 accepted a silo marker")
	}
	s.Silo = nil
	s.Version = 1
	if _, err := decodeRiver(siloSaveJSON(t, s)); err == nil {
		t.Fatal("legacy version accepted new silo stock without a marker")
	}
	s.Stock[r.Silo] = 0
	s.Version = r.BuildExpandSaveVersion
	if _, err := decodeRiver(siloSaveJSON(t, s)); err == nil {
		t.Fatal("V7 accepted no durable feature")
	}
}
