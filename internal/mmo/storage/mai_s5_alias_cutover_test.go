//go:build s1s2_integration

package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/domain/storagecodec"
	"cozyfarm.local/golang/internal/mmo/persistv2"
)

// A JSON object with case-alias struct members is not an exact duplicate,
// but encoding/json assigns the last matching member. Sorting keys in
// a projection may silently change the meaning. Exercise the real cutover
// gate, not just Codec.Split. Either fail closed with no writes, or preserve
// both typed native semantics and lossless raw JSON plus the exact archive.
func TestMaiS5AliasCutoverSemanticParity(t *testing.T) {
	for _, size := range []int{0, 16, 32} {
		t.Run(fmt.Sprintf("codec-%d", size), func(t *testing.T) {
			for _, tc := range []struct {
				name, from, to string
				wood, forage   int
			}{
				{"clean", "", "", 12, -2},
				{"wood-alias-first", `"Wood":12`, `"wood":999,"Wood":12`, 12, -2},
				{"wood-alias-last", `"Wood":12`, `"Wood":12,"wood":999`, 999, -2},
				{"nested-alias-first", `"LastForageDay":-2`, `"lastForageDay":-1,"LastForageDay":-2`, 12, -2},
				{"nested-alias-last", `"LastForageDay":-2`, `"LastForageDay":-2,"lastForageDay":-1`, 12, -1},
			} {
				t.Run(tc.name, func(t *testing.T) {
					ctx, db, _ := postgresIntegrationDB(t)
					plain := New(db)
					if err := plain.Migrate(ctx); err != nil {
						t.Fatal(err)
					}
					now := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
					f, err := domain.NewFarm(ctx, now)
					if err != nil {
						t.Fatal(err)
					}
					var codec persistv2.Codec = persistv2.EconomyCodec{}
					if size != 0 {
						codec, err = storagecodec.NewHybrid(size, persistv2.EconomyCodec{}, persistv2.ValidateUniqueJSON)
						if err != nil {
							t.Fatal(err)
						}
					}
					p, err := NewWithProjection(db, codec, func(s Snapshot) error { _, e := projectionDomainState(s); return e })
					if err != nil {
						t.Fatal(err)
					}
					if tc.from != "" {
						if bytes.Count(f.Data, []byte(tc.from)) != 1 {
							t.Fatal("fixture token missing/ambiguous", tc.from)
						}
						f.Data = bytes.Replace(f.Data, []byte(tc.from), []byte(tc.to), 1)
					}
					if !persistv2.ValidateUniqueJSON(f.Data) {
						t.Fatal("fixture not exact-unique JSON")
					}
					before := Snapshot{FarmID: integrationFarm, OwnerID: integrationOwner, SchemaVersion: f.SchemaVersion, Revision: 0, LastSimulatedAt: f.LastSimulatedAt, Data: bytes.Clone(f.Data)}
					original, err := projectionDomainState(before)
					if err != nil || original.Wood != tc.wood || original.Economy.LastForageDay != tc.forage {
						t.Fatalf("fixture decoded incorrectly: state=%v err=%v", original != nil, err)
					}
					wantTyped, err := json.Marshal(original)
					if err != nil {
						t.Fatal(err)
					}
					if err = plain.CreateAccountAndFarm(ctx, integrationAccount(before.OwnerID, "qa_alias_owner", now), before); err != nil {
						t.Fatal(err)
					}
					projectionNoRows(t, ctx, db, before.OwnerID, before.FarmID)
					digest := sha256.Sum256(before.Data)
					_, err = p.MigrateFarmV2(ctx, before.OwnerID, before.FarmID, before.Revision, digest)
					if err != nil {
						if tc.from == "" || !(errors.Is(err, ErrInvalid) || errors.Is(err, ErrUnavailable)) {
							t.Fatal("unexpected migration error", err)
						}
						requireIntegrationSnapshot(t, ctx, plain, before.OwnerID, before.FarmID, before)
						projectionNoRows(t, ctx, db, before.OwnerID, before.FarmID)
						var layout int
						if err = db.QueryRowContext(ctx, "SELECT storage_schema_version FROM farms WHERE farm_id=$1", before.FarmID).Scan(&layout); err != nil || layout != 1 {
							t.Fatal("failed migration flipped layout", layout, err)
						}
						for _, table := range []string{"farm_chunks", "farm_entities"} {
							if n := projectionCount(t, ctx, db, "SELECT count(*) FROM "+table+" WHERE farm_id=$1", before.FarmID); n != 0 {
								t.Fatal("failed migration left spatial rows", table, n)
							}
						}
						t.Log("alias rejected; V1 bytes, marker and row census unchanged")
						return
					}
					got := projectionRequireCanonical(t, ctx, p, before)
					after, err := projectionDomainState(got)
					if err != nil {
						t.Fatal(err)
					}
					actualTyped, err := json.Marshal(after)
					if err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(wantTyped, actualTyped) || !persistv2.EqualJSON(before.Data, got.Data) {
						t.Fatalf("cutover silently changed typed state: Wood %d→%d LastForageDay %d→%d EqualJSON=%t", original.Wood, after.Wood, original.Economy.LastForageDay, after.Economy.LastForageDay, persistv2.EqualJSON(before.Data, got.Data))
					}
					var archive []byte
					if err = db.QueryRowContext(ctx, "SELECT source_snapshot FROM farm_storage_migrations WHERE farm_id=$1", before.FarmID).Scan(&archive); err != nil || !bytes.Equal(archive, before.Data) {
						t.Fatal("archive differs from exact source", err)
					}
					t.Log("cutover preserved complete typed state, raw JSON and exact archive")
				})
			}
		})
	}
}
