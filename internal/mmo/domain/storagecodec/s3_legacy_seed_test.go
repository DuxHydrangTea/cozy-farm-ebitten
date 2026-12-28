//go:build storagev2_integrated

package storagecodec_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/domain/storagecodec"
	"cozyfarm.local/golang/internal/mmo/persistcatalog"
	p "cozyfarm.local/golang/internal/mmo/persistv2"
	"cozyfarm.local/golang/internal/mmo/seed"
	r "cozyfarm.local/golang/internal/world/river"
)

// Exercise the official legacy importer, rather than building V12 by merely
// changing a version flag. The fixture is generated, not a real player's save.
func TestS3LegacySeedCatalogParity(t *testing.T) {
	ctx := context.Background()
	s := r.New()
	crops := r.Crops()
	plots := map[int]r.Crop{}
	for i := 0; i < r.Size && len(plots) < len(crops); i++ {
		cell := r.From(i)
		if _, ok := s.Fields[i]; ok || !s.CanCultivate(cell) {
			continue
		}
		crop := crops[len(plots)]
		s.Fields[i] = r.Plot{Crop: crop, Planted: true, Moist: 80, Growth: .4}
		plots[i] = crop
	}
	if len(plots) != 28 {
		t.Fatal("fixture missing all crop IDs")
	}
	delete(s.Fields, r.At(60, 95).ID())
	s.Economy.Bag[r.SeedItem(r.CropOrangePepper)] = 3
	s.Economy.Bag[r.ProduceItem(r.CropGreenSquash)] = 2
	s.Economy.Bag[r.LegacyItem] = 2
	s.Economy.Bag[r.SeedItem(r.CropWheat)] = 0
	s.SeedPocket = r.SeedPocket(r.CropWhiteOnion)
	s.Hotbar[0] = r.QuickSeed(r.CropRadish)
	if e := s.Validate(); e != nil {
		t.Fatal(e)
	}
	raw := canonicalS3(t, s)
	src := filepath.Join(t.TempDir(), "generated-v1.json")
	if e := os.WriteFile(src, raw, 0600); e != nil {
		t.Fatal(e)
	}
	h := sha256.Sum256(raw)
	m := seed.Manifest{Username: "qa_s3_catalog", FarmName: "Synthetic legacy catalog", SavePath: src, SourceVersion: s.Version, ExpectedSHA256: hex.EncodeToString(h[:]), ImportID: "qa-s3-catalog-001"}
	at := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	result, e := seed.Prepare(ctx, m, at)
	if e != nil {
		t.Fatal(e)
	}
	f := domain.Farm{SchemaVersion: 12, LastSimulatedAt: result.Snapshot.LastSimulatedAt, Data: result.Snapshot.Data}
	want, e := domain.Decode(f)
	if e != nil {
		t.Fatal(e)
	}
	for id, c := range plots {
		if p, ok := want.Fields[id]; !ok || !p.Planted || p.Crop != c {
			t.Fatalf("legacy crop identity changed at %d", id)
		}
	}
	if want.PrimarySeed() != r.CropGarlic || want.Hotbar[0] != r.QuickSeed(r.CropBeetroot) || want.BagQty(r.SeedItem(r.CropYellowPepper)) != 3 || want.BagQty(r.ProduceItem(r.CropWatermelon)) != 20 {
		t.Fatalf("legacy IDs: seed=%d quick=%d yellow=%d watermelon=%d", want.PrimarySeed(), want.Hotbar[0], want.BagQty(r.SeedItem(r.CropYellowPepper)), want.BagQty(r.ProduceItem(r.CropWatermelon)))
	}
	if _, ok := want.Fields[r.At(60, 95).ID()]; ok {
		t.Fatal("legacy removed starter plot revived")
	}
	for _, size := range []int{16, 32} {
		codec, e := storagecodec.NewHybrid(size, p.EconomyCodec{}, p.ValidateUniqueJSON)
		if e != nil {
			t.Fatal(e)
		}
		proj, e := codec.Split(f.Data)
		if e != nil {
			t.Fatal(e)
		}
		identity, e := persistcatalog.Capture()
		if e != nil || proj.MapDigest != identity.PersistenceDigest {
			t.Fatal("legacy map digest", e)
		}
		got, e := codec.Join(proj)
		if e != nil {
			t.Fatal(e)
		}
		next, e := domain.Decode(domain.Farm{SchemaVersion: 12, LastSimulatedAt: f.LastSimulatedAt, Data: got})
		if e != nil {
			t.Fatal(e)
		}
		if !bytes.Equal(canonicalS3(t, want), canonicalS3(t, next)) {
			t.Fatal("legacy V12 canonical parity", size)
		}
	}
	b, e := os.ReadFile(src)
	if e != nil || !bytes.Equal(raw, b) {
		t.Fatal("legacy source modified", e)
	}
}
