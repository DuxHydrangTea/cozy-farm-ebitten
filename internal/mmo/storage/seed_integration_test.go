package storage

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func seedReceiptEqual(a, b SeedImportReceipt) bool {
	return a.ImportID == b.ImportID && a.UsernameNorm == b.UsernameNorm &&
		a.FarmName == b.FarmName && a.AccountID == b.AccountID && a.FarmID == b.FarmID &&
		a.SourceVersion == b.SourceVersion && a.SourceSHA256 == b.SourceSHA256 &&
		a.SnapshotSHA256 == b.SnapshotSHA256 && a.ImportedAt.Equal(b.ImportedAt)
}

// Run against the isolated schema created by postgresIntegrationDB. The
// witness begins with already-applied migration 001 and existing account
// data, then confirms forward-only migrations 002/003/004 and exact receipt replay.
func TestPostgresIntegrationSeedUpgradeAndReplay(t *testing.T) {
	ctx, db, _ := postgresIntegrationDB(t)
	p := New(db)
	now := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Minute)
	oldDigest := sha256.Sum256([]byte(initialMigration))
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `
CREATE TABLE schema_migrations (
 version INTEGER PRIMARY KEY CHECK (version > 0),
 checksum BYTEA NOT NULL CHECK (octet_length(checksum) = 32),
 applied_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
)`); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, initialMigration); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO schema_migrations (version,checksum) VALUES (1,$1)", oldDigest[:]); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}

	oldAccount := integrationAccount(integrationOwner, "existing_user", now)
	existing := integrationSnapshot(oldAccount.ID, integrationFarm, now, []byte("{\n  \"version\":12\n}\n"))
	if err = p.CreateAccountAndFarm(ctx, oldAccount, existing); err != nil {
		t.Fatal(err)
	}
	var oldTime time.Time
	if err = db.QueryRowContext(ctx, "SELECT applied_at FROM schema_migrations WHERE version=1").Scan(&oldTime); err != nil {
		t.Fatal(err)
	}
	if err = p.Migrate(ctx); err != nil {
		t.Fatal("forward migration:", err)
	}
	if err = p.Migrate(ctx); err != nil {
		t.Fatal("idempotent migration:", err)
	}
	var count int
	var retainedDigest []byte
	var retainedTime time.Time
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations").Scan(&count); err != nil || count != len(schemaMigrations) {
		t.Fatal("schema version count", count, err)
	}
	if err = db.QueryRowContext(ctx, "SELECT checksum,applied_at FROM schema_migrations WHERE version=1").Scan(&retainedDigest, &retainedTime); err != nil ||
		!bytes.Equal(retainedDigest, oldDigest[:]) || !oldTime.Equal(retainedTime) {
		t.Fatal("migration 001 metadata changed", err)
	}
	requireIntegrationSnapshot(t, ctx, p, oldAccount.ID, existing.FarmID, existing)

	a := integrationAccount(integrationOtherOwner, "seed_user", now)
	raw := []byte("{\n  \"version\":12, \"coins\":12300\n}\n")
	snap := integrationSnapshot(a.ID, integrationOtherFarm, now, raw)
	sourceHash := integrationHash("synthetic V9 source exact bytes")
	const importID = "qa-seed-001"
	const farmName = "Nông trại thử nghiệm"
	got, err := p.ImportSeed(ctx, importID, farmName, 9, sourceHash, a, snap)
	if err != nil || got.Replayed || got.ImportedAt.IsZero() ||
		got.ImportID != importID || got.UsernameNorm != a.UsernameNorm || got.FarmName != farmName ||
		got.AccountID != a.ID || got.FarmID != snap.FarmID || got.SourceVersion != 9 ||
		got.SourceSHA256 != sourceHash || got.SnapshotSHA256 != sha256.Sum256(raw) {
		t.Fatal("initial import receipt", err)
	}
	requireIntegrationSnapshot(t, ctx, p, a.ID, snap.FarmID, snap)

	// A retry can derive a different snapshot and generate a different hash
	// because elapsed real time and password hashing randomness changed.
	otherAccount := a
	otherAccount.PasswordHash = "opaque-different-synthetic-hash"
	otherAccount.CreatedAt = now.Add(time.Hour)
	otherSnapshot := snap
	otherSnapshot.Data = []byte("{\"version\":12,\"coins\":12400}")
	otherSnapshot.LastSimulatedAt = now.Add(time.Hour)
	replayed, err := p.ImportSeed(ctx, importID, farmName, 9, sourceHash, otherAccount, otherSnapshot)
	if err != nil || !replayed.Replayed || !seedReceiptEqual(got, replayed) {
		t.Fatal("receipt changed on replay", err)
	}
	originalAccount, err := p.AccountByID(ctx, a.ID)
	if err != nil || originalAccount.PasswordHash != a.PasswordHash || !originalAccount.CreatedAt.Equal(a.CreatedAt) {
		t.Fatal("replay overwrote the account", err)
	}
	requireIntegrationSnapshot(t, ctx, p, a.ID, snap.FarmID, snap)

	// Every immutable request identity must match. A mismatched retry is a
	// request conflict, not an attempt to register a new account or farm.
	for _, tc := range []struct {
		name, farm string
		version    int
		hash       [32]byte
		a          Account
		snap       Snapshot
	}{
		{"hash", farmName, 9, integrationHash("another-source"), a, snap},
		{"farm-name", "Other farm", 9, sourceHash, a, snap},
		{"source-version", farmName, 10, sourceHash, a, snap},
		{"username", farmName, 9, sourceHash, integrationAccount(a.ID, "seed_changed", now), snap},
		{"account-id", farmName, 9, sourceHash, integrationAccount(integrationID(8), "seed_user", now), integrationSnapshot(integrationID(8), snap.FarmID, now, raw)},
		{"farm-id", farmName, 9, sourceHash, a, integrationSnapshot(a.ID, integrationID(108), now, raw)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := p.ImportSeed(ctx, importID, tc.farm, tc.version, tc.hash, tc.a, tc.snap); !errors.Is(err, ErrRequestConflict) {
				t.Fatal("mismatch accepted", err)
			}
		})
	}
	// Registration already exists even with a previously unseen import ID.
	if _, err = p.ImportSeed(ctx, "other-import", farmName, 9, sourceHash, oldAccount, existing); !errors.Is(err, ErrConflict) {
		t.Fatal("existing account overwritten", err)
	}
	// If account insert succeeds but the farm ID conflicts, rollback must
	// remove the new account and leave no import receipt.
	collisionAccount := integrationAccount(integrationID(9), "collision_seed", now)
	collisionSnapshot := integrationSnapshot(collisionAccount.ID, existing.FarmID, now, raw)
	if _, err = p.ImportSeed(ctx, "farm-collision", farmName, 9, sourceHash, collisionAccount, collisionSnapshot); !errors.Is(err, ErrConflict) {
		t.Fatal("duplicate farm accepted", err)
	}
	if _, err = p.AccountByID(ctx, collisionAccount.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("partial imported account remained", err)
	}
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM seed_imports").Scan(&count); err != nil || count != 1 {
		t.Fatal("receipt created on conflict", count, err)
	}

	// The durable receipt is not a live state reference. A later legitimate
	// farm mutation must not be undone or change the historical receipt.
	changed := []byte("{\"version\":12,\"coins\":12500}")
	if _, err = p.Apply(ctx, a.ID, snap.FarmID, "seed-followup", 0, integrationHash("seed-followup"), func(s Snapshot) (Snapshot, []byte, error) {
		s.Data = bytes.Clone(changed)
		return s, []byte("{\"ok\":true}"), nil
	}); err != nil {
		t.Fatal("legitimate later mutation", err)
	}
	again, err := p.ImportSeed(ctx, importID, farmName, 9, sourceHash, a, snap)
	if err != nil || !again.Replayed || !seedReceiptEqual(got, again) {
		t.Fatal("receipt changed after play", err)
	}
	played := snap
	played.Data, played.Revision = changed, 1
	requireIntegrationSnapshot(t, ctx, p, a.ID, snap.FarmID, played)
}

func TestPostgresIntegrationSeedConcurrentAndValidation(t *testing.T) {
	ctx, db, _ := postgresIntegrationDB(t)
	p := New(db)
	if err := p.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Minute)
	a := integrationAccount(integrationOwner, "seed_race", now)
	snap := integrationSnapshot(a.ID, integrationFarm, now, []byte("{\"version\":12}"))
	h := integrationHash("same source")
	for _, tc := range []struct {
		name, id, farm string
		version        int
		hash           [32]byte
		a              Account
		s              Snapshot
	}{
		{"blank-id", "", "farm", 1, h, a, snap},
		{"long-id", strings.Repeat("a", 129), "farm", 1, h, a, snap},
		{"blank-farm", "seed", " ", 1, h, a, snap},
		{"bad-version", "seed", "farm", 13, h, a, snap},
		{"zero-digest", "seed", "farm", 1, [32]byte{}, a, snap},
		{"bad-schema", "seed", "farm", 1, h, a, Snapshot{FarmID: snap.FarmID, OwnerID: a.ID, SchemaVersion: 11, LastSimulatedAt: now, Data: snap.Data}},
		{"bad-revision", "seed", "farm", 1, h, a, Snapshot{FarmID: snap.FarmID, OwnerID: a.ID, SchemaVersion: 12, Revision: 1, LastSimulatedAt: now, Data: snap.Data}},
		{"wrong-owner", "seed", "farm", 1, h, a, integrationSnapshot(integrationOtherOwner, snap.FarmID, now, snap.Data)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := p.ImportSeed(ctx, tc.id, tc.farm, tc.version, tc.hash, tc.a, tc.s); !errors.Is(err, ErrInvalid) {
				t.Fatal("invalid request accepted", err)
			}
		})
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM accounts").Scan(&count); err != nil || count != 0 {
		t.Fatal("invalid request wrote account", count, err)
	}

	// Distinct goroutines must yield exactly one insertion and one replay,
	// not two accounts, a unique conflict, or a hash based on the loser.
	type result struct {
		receipt SeedImportReceipt
		err     error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, candidate := range [][]byte{[]byte("{\"version\":12,\"coins\":100}"), []byte("{\"version\":12,\"coins\":200}")} {
		wg.Add(1)
		go func(raw []byte) {
			defer wg.Done()
			<-start
			r, err := p.ImportSeed(ctx, "race", "farm", 12, h, a, integrationSnapshot(a.ID, snap.FarmID, now, raw))
			results <- result{r, err}
		}(candidate)
	}
	close(start)
	wg.Wait()
	close(results)
	var winner, replay SeedImportReceipt
	inserted, reused := 0, 0
	for r := range results {
		if r.err != nil {
			t.Fatal("concurrent import", r.err)
		}
		if r.receipt.Replayed {
			reused++
			replay = r.receipt
		} else {
			inserted++
			winner = r.receipt
		}
	}
	if inserted != 1 || reused != 1 || !seedReceiptEqual(winner, replay) {
		t.Fatal("not exactly one import + one receipt replay", inserted, reused)
	}
	stored, err := p.GetFarm(ctx, a.ID, snap.FarmID)
	if err != nil || stored.Revision != 0 || sha256.Sum256(stored.Data) != winner.SnapshotSHA256 {
		t.Fatal("winner receipt does not describe exact farm bytes", err)
	}
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM seed_imports").Scan(&count); err != nil || count != 1 {
		t.Fatal("concurrent duplicate receipts", count, err)
	}
}
