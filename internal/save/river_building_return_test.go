package save

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverLegacyEmptyBuildingReturnKeepsBackupAndKnownPayload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river-v1.json")
	s := r.New()
	p := r.At(57, 90)
	s.Objects[1].Stored = 7
	beforeCoins := s.Coins
	s.Acquire(r.Stall, false)
	if why := s.Place(r.Object{Kind: r.Stall, Foot: p}, -1, true); why != "" {
		t.Fatal(why)
	}
	old, status := s.PreviewBuildingReturn(p)
	if status != r.BuildingReturnReady {
		t.Fatal(status)
	}
	s.Economy = nil
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	reopened, rev, err := OpenRiverObserved(path)
	if err != nil || !reopened.LegacyEconomyLoaded || reopened.CommitBuildingReturn(old) != r.BuildingReturnStale {
		t.Fatal("legacy reopening should not preserve a prior process quote", err)
	}
	q, status := reopened.PreviewBuildingReturn(p)
	if status != r.BuildingReturnReady || reopened.CommitBuildingReturn(q) != r.BuildingReturnDone {
		t.Fatal("fresh quote did not return the existing empty building", status)
	}
	if err := SaveRiverObserved(path, reopened, &rev); err != nil {
		t.Fatal(err)
	}
	archive, err := os.ReadFile(path + riverLegacySuffix)
	if err != nil || !bytes.Equal(archive, raw) {
		t.Fatal("old save backup must remain byte-identical", err)
	}
	z, err := OpenRiver(path)
	if err != nil || z.Index(p) >= 0 || z.Stock[r.Stall] != 1 || z.Coins != beforeCoins-r.Catalog[r.Stall].Cost ||
		z.Objects[1].Stored != 7 || z.Routes() != "" {
		t.Fatal("reopen lost unreturned payload, returned item, money or route", err)
	}
	if why := z.Place(r.Object{Kind: r.Stall, Foot: p}, -1, true); why != "" || z.Stock[r.Stall] != 0 || z.Coins != beforeCoins-r.Catalog[r.Stall].Cost {
		t.Fatal("legacy returned item unexpectedly required repurchase", why)
	}
}
