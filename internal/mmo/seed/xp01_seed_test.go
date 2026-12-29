package seed

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestXP01SeedLegacyAndCurrentPreserveTotal(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	m, src, old := fixtureManifest(t)
	for _, current := range []bool{false, true} {
		want := int64(0)
		raw := old // V1 old save, without total_xp; source is checksum checked
		if current {
			f, err := domain.NewFarm(context.Background(), now)
			if err != nil {
				t.Fatal(err)
			}
			s, err := domain.Decode(f)
			if err != nil {
				t.Fatal(err)
			}
			want = 246
			s.TotalXP = want
			m.SourceVersion = r.UnitEconomySaveVersion
			raw, err = json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(src, raw, 0600); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		m.ExpectedSHA256 = hex.EncodeToString(sum[:])
		plan, err := Prepare(context.Background(), m, now)
		if err != nil {
			t.Fatal(err)
		}
		s, err := domain.Decode(domain.Farm{SchemaVersion: plan.Snapshot.SchemaVersion, LastSimulatedAt: plan.Snapshot.LastSimulatedAt, Data: plan.Snapshot.Data})
		if err != nil || s.TotalXP != want || plan.Snapshot.Revision != 0 || plan.Stats.SourceSHA256 != m.ExpectedSHA256 {
			t.Fatal("seed altered XP or fingerprint", err)
		}
		if got, _ := os.ReadFile(src); !bytes.Equal(got, raw) {
			t.Fatal("source save overwritten")
		}
	}
}
