//go:build s1s2_integration

package storage

import (
	"bytes"
	"context"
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

// Each subtest owns a disposable PostgreSQL schema. Drift is deliberate
// administrative corruption/maintenance, not a supported gameplay write.
func TestPostgresIntegrationRepresentationRowsParityAndDrift(t *testing.T) {
	for _, size := range []int{0, 16, 32} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			ctx, db, _ := postgresIntegrationDB(t)
			plain := New(db)
			if err := plain.Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			var codec persistv2.Codec = persistv2.EconomyCodec{}
			if size != 0 {
				h, err := storagecodec.NewHybrid(size, codec, persistv2.ValidateUniqueJSON)
				if err != nil {
					t.Fatal(err)
				}
				codec = h
			}
			validations := 0
			p, err := NewWithProjection(db, codec, func(s Snapshot) error { validations++; _, err := projectionDomainState(s); return err })
			if err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
			f, err := domain.NewFarm(ctx, now)
			if err != nil {
				t.Fatal(err)
			}
			// Real plot mutation ensures at least one actual spatial override.
			f, _, err = domain.Execute(ctx, f, now, domain.Command{Type: "sow", Payload: json.RawMessage(`{"row":59,"col":94,"crop_id":0}`)})
			if err != nil {
				t.Fatal(err)
			}
			initial := Snapshot{OwnerID: integrationOwner, FarmID: integrationFarm, SchemaVersion: f.SchemaVersion, LastSimulatedAt: f.LastSimulatedAt, Data: bytes.Clone(f.Data)}
			if err = plain.CreateAccountAndFarm(ctx, integrationAccount(initial.OwnerID, "qa_rep_owner", now), initial); err != nil {
				t.Fatal(err)
			}
			other := initial
			other.OwnerID = integrationOtherOwner
			other.FarmID = integrationOtherFarm
			if err = plain.CreateAccountAndFarm(ctx, integrationAccount(other.OwnerID, "qa_rep_other", now), other); err != nil {
				t.Fatal(err)
			}

			legacy, err := p.GetOwnedFarmFingerprint(ctx, initial.OwnerID, initial.FarmID)
			if err != nil || legacy.Representation != (RepresentationFingerprint{}) || legacy.Digest != sha256.Sum256(initial.Data) || legacy.Size != len(initial.Data) {
				t.Fatal("legacy fingerprint", legacy, err)
			}
			legacySnap, err := p.GetFarm(ctx, initial.OwnerID, initial.FarmID)
			if err != nil || legacySnap.Representation != (RepresentationFingerprint{}) || !bytes.Equal(legacySnap.Data, initial.Data) {
				t.Fatal("legacy full read", err)
			}
			// Prove exact bytes, not only semantic content, are the L1 proof.
			projectionExec(t, ctx, db, "UPDATE farms SET snapshot=$1 WHERE farm_id=$2", append(bytes.Clone(initial.Data), ' '), initial.FarmID)
			drifted, err := p.GetOwnedFarmFingerprint(ctx, initial.OwnerID, initial.FarmID)
			if err != nil || drifted.Revision != legacy.Revision || drifted.Digest == legacy.Digest {
				t.Fatal("legacy drift", err)
			}
			projectionExec(t, ctx, db, "UPDATE farms SET snapshot=$1 WHERE farm_id=$2", initial.Data, initial.FarmID)

			if _, err = p.MigrateFarmV2(ctx, initial.OwnerID, initial.FarmID, initial.Revision, legacy.Digest); err != nil {
				t.Fatal("cutover", err)
			}
			base := requireRepresentationParity(t, ctx, p, initial)
			if !persistv2.EqualJSON(base.Data, initial.Data) || base.Representation.Digest == legacy.Digest {
				t.Fatal("cutover proof/canonical")
			}
			wantCodec := uint16(persistv2.EconomyCodecVersion)
			if size != 0 {
				wantCodec = uint16(persistv2.HybridCodecVersion)
			}
			if base.Representation.Codec != wantCodec {
				t.Fatal("wrong codec proof", base.Representation)
			}
			if _, err = plain.GetOwnedFarmFingerprint(ctx, initial.OwnerID, initial.FarmID); !errors.Is(err, ErrUnavailable) {
				t.Fatal("unconfigured reader used archive", err)
			}
			if _, err = p.GetOwnedFarmFingerprint(ctx, other.OwnerID, initial.FarmID); !errors.Is(err, ErrForbidden) {
				t.Fatal("foreign fingerprint", err)
			}
			if _, err = p.GetFarm(ctx, other.OwnerID, initial.FarmID); !errors.Is(err, ErrForbidden) {
				t.Fatal("foreign full read", err)
			}

			// An owned RC callback receives a proof of its exact authoritative
			// before-image, not a caller-supplied value. Abort deliberately so
			// the proof observation itself creates no receipt or revision.
			stop := errors.New("qa read-only callback stop")
			calls := 0
			_, err = p.Apply(ctx, base.OwnerID, base.FarmID, "qa_rep_probe", base.Revision, integrationHash("qa_rep_probe"), func(v Snapshot) (Snapshot, []byte, error) {
				calls++
				if v.Representation != base.Representation || !bytes.Equal(v.Data, base.Data) {
					t.Error("RC before-image proof differs")
				}
				return Snapshot{}, nil, stop
			})
			if !errors.Is(err, stop) || calls != 1 {
				t.Fatal("RC callback", err, calls)
			}

			pendingProof := FarmFingerprint{OwnerID: base.OwnerID, FarmID: base.FarmID, SchemaVersion: base.SchemaVersion, Revision: base.Revision, LastSimulatedAt: base.LastSimulatedAt, Representation: base.Representation}
			probeID := "qa_pending_proof"
			probeHash := integrationHash(probeID)
			probe := func() (Receipt, bool, error) {
				return p.ProbePendingReceipt(ctx, base.OwnerID, base.FarmID, probeID, base.Revision, probeHash, pendingProof)
			}
			checkDrift := func(t *testing.T) {
				t.Helper()
				prior := validations
				rec, absent, err := probe()
				if !errors.Is(err, ErrRepresentationDrift) || absent || rec.Replayed || validations != prior {
					t.Fatal("pending drift absence/reconstruction", err, absent, validations-prior)
				}
			}
			beforeProbe := validations
			for range 3 {
				rec, absent, e := probe()
				if e != nil || !absent || rec.Replayed || validations != beforeProbe {
					t.Fatal("proof probe joined or missed", e, absent, validations-beforeProbe)
				}
			}
			if _, absent, e := p.ProbePendingReceipt(ctx, other.OwnerID, base.FarmID, probeID, base.Revision, probeHash, pendingProof); !errors.Is(e, ErrForbidden) || absent {
				t.Fatal("foreign probe", e)
			}
			if _, absent, e := p.ProbePendingReceipt(ctx, base.OwnerID, base.FarmID, probeID, base.Revision+1, probeHash, pendingProof); !errors.Is(e, ErrStaleRevision) || absent {
				t.Fatal("stale CAS probe", e)
			}
			badProof := pendingProof
			badProof.Representation = RepresentationFingerprint{}
			if _, absent, e := p.ProbePendingReceipt(ctx, base.OwnerID, base.FarmID, probeID, base.Revision, probeHash, badProof); !errors.Is(e, ErrInvalid) || absent {
				t.Fatal("weak probe proof", e)
			}
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			if _, absent, e := p.ProbePendingReceipt(cancelled, base.OwnerID, base.FarmID, probeID, base.Revision, probeHash, pendingProof); e == nil || errors.Is(e, ErrRepresentationDrift) || absent {
				t.Fatal("transient cancellation became absence/drift", e)
			}

			projected, err := codec.Split(initial.Data)
			if err != nil {
				t.Fatal(err)
			}
			bagID := containerID(initial.FarmID, persistv2.Bag)
			shippingID := containerID(initial.FarmID, persistv2.Shipping)
			warehouseID := containerID(initial.FarmID, persistv2.Warehouse)
			if len(projected.Containers[0].Items) == 0 || len(projected.Containers[1].Items) != 0 {
				t.Fatal("unexpected starter inventory")
			}
			it := projected.Containers[0].Items[0]
			drift := func(name string, mutate, restore func(), wantBad bool, sameCanonical bool) {
				t.Helper()
				t.Run(name, func(t *testing.T) {
					mutate()
					defer restore()
					checkDrift(t)
					fp, e := p.GetOwnedFarmFingerprint(ctx, base.OwnerID, base.FarmID)
					if e == nil {
						if !fp.Representation.Valid() || fp.Representation.Digest == base.Representation.Digest || fp.Revision != base.Revision || !fp.LastSimulatedAt.Equal(base.LastSimulatedAt) {
							t.Fatal("same-revision drift hidden", fp)
						}
					} else if !wantBad || !errors.Is(e, ErrUnavailable) {
						t.Fatal("fingerprint drift", e)
					}
					if wantBad {
						if _, e = p.GetFarm(ctx, base.OwnerID, base.FarmID); !errors.Is(e, ErrUnavailable) {
							t.Fatal("invalid row reconstructed/backup fallback", e)
						}
						return
					}
					got := requireRepresentationParity(t, ctx, p, base)
					if got.Representation != fp.Representation {
						t.Fatal("new proof mismatch")
					}
					if persistv2.EqualJSON(got.Data, base.Data) != sameCanonical {
						t.Fatal("unexpected canonical change")
					}
				})
				got := requireRepresentationParity(t, ctx, p, base)
				if got.Representation != base.Representation || !bytes.Equal(got.Data, base.Data) {
					t.Fatal("fixture restore changed proof", name)
				}
			}
			drift("wallet", func() {
				projectionExec(t, ctx, db, "UPDATE player_wallets SET balance=balance+1 WHERE account_id=$1", base.OwnerID)
			}, func() {
				projectionExec(t, ctx, db, "UPDATE player_wallets SET balance=$1 WHERE account_id=$2", projected.Wallet, base.OwnerID)
			}, false, false)
			drift("item-quantity", func() {
				projectionExec(t, ctx, db, "UPDATE inventory_items SET quantity=quantity+1 WHERE container_id=$1 AND item_id=$2", bagID, it.ID)
			}, func() {
				projectionExec(t, ctx, db, "UPDATE inventory_items SET quantity=$1 WHERE container_id=$2 AND item_id=$3", it.Quantity, bagID, it.ID)
			}, false, false)
			drift("item-deletion", func() {
				projectionExec(t, ctx, db, "DELETE FROM inventory_items WHERE container_id=$1 AND item_id=$2", bagID, it.ID)
			}, func() {
				projectionExec(t, ctx, db, "INSERT INTO inventory_items(container_id,item_id,quantity) VALUES($1,$2,$3)", bagID, it.ID, it.Quantity)
			}, false, false)
			drift("shipping-insert", func() {
				projectionExec(t, ctx, db, "INSERT INTO inventory_items(container_id,item_id,quantity) VALUES($1,32,1)", shippingID)
			}, func() {
				projectionExec(t, ctx, db, "DELETE FROM inventory_items WHERE container_id=$1 AND item_id=32", shippingID)
			}, false, false)
			drift("explicit-zero", func() {
				projectionExec(t, ctx, db, "UPDATE inventory_containers SET zero_ids='[32]'::jsonb WHERE container_id=$1", shippingID)
			}, func() {
				projectionExec(t, ctx, db, "UPDATE inventory_containers SET zero_ids=$1::jsonb WHERE container_id=$2", zeroJSON(projected.Containers[1].ZeroIDs), shippingID)
			}, false, false)
			// Honey requires durable hive history even for explicit zero keys.
			drift("explicit-zero-honey-without-hive", func() {
				projectionExec(t, ctx, db, "UPDATE inventory_containers SET zero_ids='[82]'::jsonb WHERE container_id=$1", shippingID)
			}, func() {
				projectionExec(t, ctx, db, "UPDATE inventory_containers SET zero_ids=$1::jsonb WHERE container_id=$2", zeroJSON(projected.Containers[1].ZeroIDs), shippingID)
			}, true, false)
			drift("warehouse-presence-corrupt", func() {
				projectionExec(t, ctx, db, "UPDATE inventory_containers SET presence=2 WHERE container_id=$1", warehouseID)
			}, func() {
				projectionExec(t, ctx, db, "UPDATE inventory_containers SET presence=$1 WHERE container_id=$2", int(projected.Containers[2].Presence), warehouseID)
			}, true, false)
			drift("warehouse-null-presence-corrupt", func() {
				projectionExec(t, ctx, db, "UPDATE inventory_containers SET presence=1 WHERE container_id=$1", warehouseID)
			}, func() {
				projectionExec(t, ctx, db, "UPDATE inventory_containers SET presence=$1 WHERE container_id=$2", int(projected.Containers[2].Presence), warehouseID)
			}, true, false)
			drift("missing-wallet", func() { projectionExec(t, ctx, db, "DELETE FROM player_wallets WHERE account_id=$1", base.OwnerID) }, func() {
				projectionExec(t, ctx, db, "INSERT INTO player_wallets(account_id,currency_id,balance) VALUES($1,1,$2)", base.OwnerID, projected.Wallet)
			}, true, false)
			drift("aux-whitespace", func() {
				projectionExec(t, ctx, db, "UPDATE farm_projections SET aux=$1 WHERE farm_id=$2", append(bytes.Clone(projected.Aux), ' '), base.FarmID)
			}, func() {
				projectionExec(t, ctx, db, "UPDATE farm_projections SET aux=$1 WHERE farm_id=$2", projected.Aux, base.FarmID)
			}, false, true)
			badAux := append([]byte(`{"qa_unknown":{"x":0,"x":1},`), projected.Aux[1:]...)
			drift("aux-nested-duplicate", func() {
				projectionExec(t, ctx, db, "UPDATE farm_projections SET aux=$1 WHERE farm_id=$2", badAux, base.FarmID)
			}, func() {
				projectionExec(t, ctx, db, "UPDATE farm_projections SET aux=$1 WHERE farm_id=$2", projected.Aux, base.FarmID)
			}, true, false)
			drift("cooldown-null-to-value", func() {
				projectionExec(t, ctx, db, "UPDATE farms SET next_action_not_before=$1 WHERE farm_id=$2", now.Add(200*time.Millisecond), base.FarmID)
			}, func() {
				projectionExec(t, ctx, db, "UPDATE farms SET next_action_not_before=NULL WHERE farm_id=$1", base.FarmID)
			}, false, true)
			if size != 0 {
				if len(projected.Chunks) == 0 || len(projected.Entities) == 0 {
					t.Fatal("expected spatial override fixture", len(projected.Chunks), len(projected.Entities))
				}
				ch := projected.Chunks[0]
				ent := projected.Entities[0]
				// Sparse row deletion can reconstruct the implicit base or be invalid,
				// depending on other overrides; in either case unchanged is unsafe.
				for _, row := range []struct {
					name            string
					remove, restore func()
				}{
					{"chunk-delete", func() {
						projectionExec(t, ctx, db, "DELETE FROM farm_chunks WHERE farm_id=$1 AND chunk_y=$2 AND chunk_x=$3", base.FarmID, ch.Y, ch.X)
					}, func() {
						projectionExec(t, ctx, db, "INSERT INTO farm_chunks(farm_id,chunk_y,chunk_x,data) VALUES($1,$2,$3,$4)", base.FarmID, ch.Y, ch.X, ch.Data)
					}},
					{"entity-delete", func() {
						projectionExec(t, ctx, db, "DELETE FROM farm_entities WHERE farm_id=$1 AND entity_order=$2", base.FarmID, ent.Order)
					}, func() {
						projectionExec(t, ctx, db, "INSERT INTO farm_entities(farm_id,entity_order,kind,entity_id,data) VALUES($1,$2,$3,$4,$5)", base.FarmID, ent.Order, ent.Kind, ent.ID, ent.Data)
					}},
				} {
					t.Run(row.name, func(t *testing.T) {
						row.remove()
						defer row.restore()
						checkDrift(t)
						fp, e := p.GetOwnedFarmFingerprint(ctx, base.OwnerID, base.FarmID)
						if e != nil || !fp.Representation.Valid() || fp.Representation.Digest == base.Representation.Digest || fp.Representation.Rows+1 != base.Representation.Rows {
							t.Fatal("deleted row hidden", e)
						}
						got, e := p.GetFarm(ctx, base.OwnerID, base.FarmID)
						if e == nil && got.Representation != fp.Representation || e != nil && !errors.Is(e, ErrUnavailable) {
							t.Fatal("delete full read", e)
						}
					})
					if restored := requireRepresentationParity(t, ctx, p, base); restored.Representation != base.Representation {
						t.Fatal("deleted row restore", row.name)
					}
				}
				drift("chunk-payload-corrupt", func() {
					projectionExec(t, ctx, db, "UPDATE farm_chunks SET data=$1 WHERE farm_id=$2 AND chunk_y=$3 AND chunk_x=$4", []byte("{"), base.FarmID, ch.Y, ch.X)
				}, func() {
					projectionExec(t, ctx, db, "UPDATE farm_chunks SET data=$1 WHERE farm_id=$2 AND chunk_y=$3 AND chunk_x=$4", ch.Data, base.FarmID, ch.Y, ch.X)
				}, true, false)
				drift("entity-payload-corrupt", func() {
					projectionExec(t, ctx, db, "UPDATE farm_entities SET data=$1 WHERE farm_id=$2 AND entity_order=$3", []byte("{"), base.FarmID, ent.Order)
				}, func() {
					projectionExec(t, ctx, db, "UPDATE farm_entities SET data=$1 WHERE farm_id=$2 AND entity_order=$3", ent.Data, base.FarmID, ent.Order)
				}, true, false)
				drift("map-pin-mismatch", func() {
					projectionExec(t, ctx, db, "UPDATE farm_projections SET map_digest=$1 WHERE farm_id=$2", stringsOfZeroDigest, base.FarmID)
				}, func() {
					projectionExec(t, ctx, db, "UPDATE farm_projections SET map_digest=$1 WHERE farm_id=$2", projected.MapDigest, base.FarmID)
				}, true, false)
			}
			// An isolated CHECK bypass simulates an impossible active BYTEA on a
			// projected anchor. Neither the header nor the actual row CTE may
			// certify unchanged. Restore and re-install the constraint.
			t.Run("active-snapshot-corrupt", func(t *testing.T) {
				projectionExec(t, ctx, db, "ALTER TABLE farms DROP CONSTRAINT farms_storage_snapshot_mode")
				defer projectionExec(t, ctx, db, "ALTER TABLE farms ADD CONSTRAINT farms_storage_snapshot_mode CHECK ((storage_schema_version=1 AND snapshot IS NOT NULL) OR (storage_schema_version=2 AND snapshot IS NULL))")
				defer projectionExec(t, ctx, db, "UPDATE farms SET snapshot=NULL WHERE farm_id=$1", base.FarmID)
				projectionExec(t, ctx, db, "UPDATE farms SET snapshot=$1 WHERE farm_id=$2", initial.Data, base.FarmID)
				if _, e := p.GetOwnedFarmFingerprint(ctx, base.OwnerID, base.FarmID); !errors.Is(e, ErrUnavailable) {
					t.Fatal("corrupt active BYTEA proof", e)
				}
				// Exercise the actual representation-only CTE too, avoiding the
				// initial header guard that may have run before the drift.
				if _, e := p.getRepresentationFingerprint(ctx, base.OwnerID, base.FarmID); !errors.Is(e, ErrUnavailable) {
					t.Fatal("corrupt active BYTEA CTE proof", e)
				}
				if _, e := p.GetFarm(ctx, base.OwnerID, base.FarmID); !errors.Is(e, ErrUnavailable) {
					t.Fatal("corrupt active BYTEA read", e)
				}
			})
			if got := requireRepresentationParity(t, ctx, p, base); got.Representation != base.Representation {
				t.Fatal("active BYTEA restore")
			}
			// Isolated test-only corruption witness: an administrator who bypasses
			// the immutable trigger and changes archived source bytes/digest must
			// NOT affect active proof. Restore archive, then re-enable guard.
			t.Run("archive-not-authoritative", func(t *testing.T) {
				projectionExec(t, ctx, db, "ALTER TABLE farm_storage_migrations DISABLE TRIGGER farm_storage_migrations_immutable")
				defer projectionExec(t, ctx, db, "ALTER TABLE farm_storage_migrations ENABLE TRIGGER farm_storage_migrations_immutable")
				defer projectionExec(t, ctx, db, "UPDATE farm_storage_migrations SET source_snapshot=$1,source_sha256=pg_catalog.sha256($1) WHERE farm_id=$2", initial.Data, base.FarmID)
				projectionExec(t, ctx, db, "UPDATE farm_storage_migrations SET source_snapshot=$1,source_sha256=pg_catalog.sha256($1) WHERE farm_id=$2", append(bytes.Clone(initial.Data), ' '), base.FarmID)
				if got := requireRepresentationParity(t, ctx, p, base); got.Representation != base.Representation || !bytes.Equal(got.Data, base.Data) {
					t.Fatal("archive altered active proof")
				}
			})
			// A writer waiting on the owned anchor must observe the actual
			// committed rows after acquiring it, not a pre-lock hash.
			t.Run("pending-lock-fresh-after-wait", func(t *testing.T) {
				tx, e := db.BeginTx(ctx, nil)
				if e != nil {
					t.Fatal(e)
				}
				defer tx.Rollback()
				if _, e = tx.ExecContext(ctx, "SELECT farm_id FROM farms WHERE farm_id=$1 FOR UPDATE", base.FarmID); e != nil {
					t.Fatal(e)
				}
				if _, e = tx.ExecContext(ctx, "UPDATE player_wallets SET balance=balance+1 WHERE account_id=$1", base.OwnerID); e != nil {
					t.Fatal(e)
				}
				type result struct {
					rec    Receipt
					absent bool
					err    error
				}
				done := make(chan result, 1)
				go func() { rec, absent, err := probe(); done <- result{rec, absent, err} }()
				select {
				case got := <-done:
					t.Fatal("probe bypassed owner row lock", got.err)
				case <-time.After(60 * time.Millisecond):
				}
				if e = tx.Commit(); e != nil {
					t.Fatal(e)
				}
				defer projectionExec(t, ctx, db, "UPDATE player_wallets SET balance=$1 WHERE account_id=$2", projected.Wallet, base.OwnerID)
				select {
				case got := <-done:
					if !errors.Is(got.err, ErrRepresentationDrift) || got.absent || got.rec.Replayed {
						t.Fatal("prelock proof accepted", got.err)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("probe lock wait")
				}
			})
			// Archive is untouched; active representation has no raw snapshot.
			var archived, active []byte
			if err = db.QueryRowContext(ctx, "SELECT m.source_snapshot,f.snapshot FROM farm_storage_migrations m JOIN farms f ON f.farm_id=m.farm_id WHERE f.farm_id=$1", base.FarmID).Scan(&archived, &active); err != nil || !bytes.Equal(archived, initial.Data) || active != nil {
				t.Fatal("archive/active snapshot", err)
			}
			for _, table := range []string{"farm_command_receipts", "economy_ledger"} {
				if n := projectionCount(t, ctx, db, "SELECT count(*) FROM "+table+" WHERE farm_id=$1", base.FarmID); n != 0 {
					t.Fatal("read created writes", table, n)
				}
			}
			if deadline, e := p.NextActionNotBefore(ctx, base.OwnerID, base.FarmID); e != nil || !deadline.IsZero() {
				t.Fatal("read changed cooldown", e)
			}
			// A real new command still reconstructs/validates; its exact
			// receipt wins before any old proof or revision check.
			rec, e := p.Apply(ctx, base.OwnerID, base.FarmID, probeID, base.Revision, probeHash, func(before Snapshot) (Snapshot, []byte, error) {
				next, _, err := domain.Execute(ctx, domain.Farm{SchemaVersion: before.SchemaVersion, LastSimulatedAt: before.LastSimulatedAt, Data: before.Data}, now, domain.Command{Type: "sow", Payload: json.RawMessage(`{"row":59,"col":95,"crop_id":0}`)})
				if err != nil {
					return Snapshot{}, nil, err
				}
				before.Data = next.Data
				before.LastSimulatedAt = next.LastSimulatedAt
				before.Representation = RepresentationFingerprint{}
				return before, []byte(`{"accepted":true}`), nil
			})
			if e != nil || rec.Replayed || rec.Revision != base.Revision+1 {
				t.Fatal("real commit", e)
			}
			count := validations
			replayed, absent, e := probe()
			if e != nil || absent || !replayed.Replayed || !bytes.Equal(replayed.Response, rec.Response) || validations != count {
				t.Fatal("receipt lost before proof/CAS", e)
			}
			if _, absent, e = p.ProbePendingReceipt(ctx, base.OwnerID, base.FarmID, probeID, base.Revision, integrationHash("different request"), pendingProof); !errors.Is(e, ErrRequestConflict) || absent {
				t.Fatal("wrong hash replay", e)
			}
			if _, absent, e = p.ProbePendingReceipt(ctx, base.OwnerID, base.FarmID, probeID, base.Revision+1, probeHash, pendingProof); !errors.Is(e, ErrRequestConflict) || absent {
				t.Fatal("wrong base replay", e)
			}
			if _, absent, e = p.ProbePendingReceipt(ctx, base.OwnerID, base.FarmID, "missing_stale", base.Revision, probeHash, pendingProof); !errors.Is(e, ErrStaleRevision) || absent {
				t.Fatal("missing stale probe", e)
			}
			if validations != count || projectionCount(t, ctx, db, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1", base.FarmID) != 1 {
				t.Fatal("probe validation/write regression")
			}
		})
	}
}

const stringsOfZeroDigest = "0000000000000000000000000000000000000000000000000000000000000000"

func requireRepresentationParity(t *testing.T, ctx context.Context, p *Postgres, want Snapshot) Snapshot {
	t.Helper()
	got, e := p.GetFarm(ctx, want.OwnerID, want.FarmID)
	if e != nil || !got.Representation.Valid() || got.OwnerID != want.OwnerID || got.FarmID != want.FarmID || got.SchemaVersion != want.SchemaVersion || got.Revision != want.Revision || !got.LastSimulatedAt.Equal(want.LastSimulatedAt) {
		t.Fatal("GetFarm", e)
	}
	if _, e = projectionDomainState(got); e != nil {
		t.Fatal("invalid canonical read", e)
	}
	byOwner, e := p.FarmByOwner(ctx, want.OwnerID)
	if e != nil || byOwner.Representation != got.Representation || !bytes.Equal(byOwner.Data, got.Data) {
		t.Fatal("FarmByOwner proof", e)
	}
	fp, e := p.GetOwnedFarmFingerprint(ctx, want.OwnerID, want.FarmID)
	if e != nil || fp.Representation != got.Representation || fp.OwnerID != got.OwnerID || fp.FarmID != got.FarmID || fp.SchemaVersion != got.SchemaVersion || fp.Revision != got.Revision || !fp.LastSimulatedAt.Equal(got.LastSimulatedAt) || fp.Size != 0 || fp.Digest != ([32]byte{}) {
		t.Fatal("fingerprint parity", e, fp.Representation, got.Representation)
	}
	return got
}

// Independent pure domain witness: a zero wheat key is legitimate history;
// a zero honey key with no HiveState is not. No PostgreSQL is consulted.
func TestRepresentationZeroShippingDomainPrerequisite(t *testing.T) {
	f, err := domain.NewFarm(context.Background(), time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	state, err := domain.Decode(f)
	if err != nil || state.Hives != nil {
		t.Fatal("expected valid farm with no hive history", err)
	}
	codec := persistv2.EconomyCodec{}
	base, err := codec.Split(f.Data)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id      int
		wantBad bool
	}{{32, false}, {82, true}} {
		p := base
		p.Containers = append([]persistv2.Container(nil), base.Containers...)
		p.Containers[1].ZeroIDs = []int{tc.id}
		raw, err := codec.Join(p)
		if err != nil {
			t.Fatal("structurally valid projection", err)
		}
		next := f
		next.Data = raw
		_, err = domain.Decode(next)
		if (err != nil) != tc.wantBad {
			t.Fatalf("item ID %d: expected invalid=%v got error %v", tc.id, tc.wantBad, err)
		}
	}
}
