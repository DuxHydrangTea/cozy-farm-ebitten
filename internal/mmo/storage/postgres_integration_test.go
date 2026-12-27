package storage

// Optional integration witness: set COZYFARM_MMO_TEST_DSN to a disposable
// PostgreSQL database with CREATE SCHEMA permission. The test creates a
// random, dedicated schema and only drops that schema. It does not access
// the default/public schema, user snapshots, or a production database.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

const integrationOwner = "00000000-0000-4000-8000-000000000001"
const integrationFarm = "00000000-0000-4000-8000-000000000101"
const integrationOtherOwner = "00000000-0000-4000-8000-000000000002"
const integrationOtherFarm = "00000000-0000-4000-8000-000000000102"

func integrationID(n int) string        { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }
func integrationHash(s string) [32]byte { return sha256.Sum256([]byte(s)) }

func postgresIntegrationDB(t *testing.T) (context.Context, *sql.DB, *pgx.ConnConfig) {
	t.Helper()
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Skip("set COZYFARM_MMO_TEST_DSN to a disposable PostgreSQL database")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("cannot parse integration DSN")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	admin := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = admin.Close() })
	var suffix [12]byte
	if _, err = rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	// This identifier is generated entirely locally from fixed ASCII and hex.
	schema := "cozyfarm_mmo_it_" + hex.EncodeToString(suffix[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal("cannot create isolated integration-test PostgreSQL schema:", err)
	}
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if _, err := admin.ExecContext(clean, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Errorf("could not clean owned integration schema %s: %v", schema, err)
		}
	})
	cfg = cfg.Copy()
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	cfg.RuntimeParams["search_path"] = schema
	scoped := stdlib.OpenDB(*cfg)
	scoped.SetMaxOpenConns(8)
	scoped.SetMaxIdleConns(4)
	t.Cleanup(func() { _ = scoped.Close() })
	var active string
	if err = scoped.QueryRowContext(ctx, "SELECT current_schema()").Scan(&active); err != nil || active != schema {
		t.Fatalf("refusing integration writes without active owned schema: %q %v", active, err)
	}
	return ctx, scoped, cfg
}

func integrationAccount(id, username string, now time.Time) Account {
	return Account{ID: id, Username: username, UsernameNorm: username, PasswordHash: "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy", CreatedAt: now}
}
func integrationSnapshot(owner, farm string, now time.Time, raw []byte) Snapshot {
	return Snapshot{FarmID: farm, OwnerID: owner, SchemaVersion: 12, Revision: 0, LastSimulatedAt: now, Data: bytes.Clone(raw)}
}
func requireIntegrationSnapshot(t *testing.T, ctx context.Context, p *Postgres, owner, farm string, want Snapshot) Snapshot {
	t.Helper()
	got, err := p.GetFarm(ctx, owner, farm)
	if err != nil {
		t.Fatal("GetFarm:", err)
	}
	if got.FarmID != want.FarmID || got.OwnerID != want.OwnerID || got.SchemaVersion != want.SchemaVersion || got.Revision != want.Revision || !got.LastSimulatedAt.Equal(want.LastSimulatedAt) || !bytes.Equal(got.Data, want.Data) {
		t.Fatalf("stored snapshot differs: got ID=%s owner=%s schema=%d rev=%d time=%v bytes=%q; want %+v", got.FarmID, got.OwnerID, got.SchemaVersion, got.Revision, got.LastSimulatedAt, got.Data, want)
	}
	return got
}
func integrationNoAccess(err error) bool {
	return errors.Is(err, ErrForbidden)
}

func TestPostgresIntegrationAccountFarmReceipts(t *testing.T) {
	ctx, db, cfg := postgresIntegrationDB(t)
	p := New(db)
	if err := p.Migrate(ctx); err != nil {
		t.Fatal("migrate:", err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Minute)
	raw := []byte("{\n  \"version\":12, \"coins\":100\n}\n")
	initial := integrationSnapshot(integrationOwner, integrationFarm, now, raw)
	if err := p.CreateAccountAndFarm(ctx, integrationAccount(integrationOwner, "qa_owner", now), initial); err != nil {
		t.Fatal("register:", err)
	}
	// Caller-held and returned byte slices never become aliases of durable data.
	initial.Data[0] = '!'
	initial.Data = bytes.Clone(raw)
	got := requireIntegrationSnapshot(t, ctx, p, integrationOwner, integrationFarm, initial)
	got.Data[0] = '!'
	requireIntegrationSnapshot(t, ctx, p, integrationOwner, integrationFarm, initial)
	if got, err := p.FarmByOwner(ctx, integrationOwner); err != nil || got.FarmID != integrationFarm || !bytes.Equal(got.Data, raw) {
		t.Fatal("FarmByOwner:", got, err)
	}
	var lookup FarmIdentityRepository = p
	if id, err := lookup.FarmIDByOwner(ctx, integrationOwner); err != nil || id != integrationFarm {
		t.Fatal("FarmIDByOwner:", id, err)
	}
	if id, err := lookup.FarmIDByOwner(ctx, integrationID(999)); id != "" || !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown owner metadata:", id, err)
	}
	if id, err := lookup.FarmIDByOwner(ctx, "invalid"); id != "" || !errors.Is(err, ErrInvalid) {
		t.Fatal("invalid owner metadata:", id, err)
	}
	if a, err := p.AccountByUsername(ctx, "qa_owner"); err != nil || a.ID != integrationOwner || a.PasswordHash == "" || a.UsernameNorm != "qa_owner" {
		t.Fatal("AccountByUsername:", a.ID, err)
	}
	if a, err := p.AccountByID(ctx, integrationOwner); err != nil || a.UsernameNorm != "qa_owner" {
		t.Fatal("AccountByID:", a.ID, err)
	}

	// Registration is a single transaction: collisions by normalized user
	// and farm ID must not leave a partial new account/farm behind.
	dupUser := integrationAccount(integrationID(3), "qa_owner", now)
	dupUser.Username = "QA_OWNER" // same canonical normalized username
	dupFarm := integrationSnapshot(dupUser.ID, integrationID(103), now, raw)
	if err := p.CreateAccountAndFarm(ctx, dupUser, dupFarm); !errors.Is(err, ErrConflict) {
		t.Fatal("duplicate username:", err)
	}
	if _, err := p.AccountByID(ctx, dupUser.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("duplicate username created account:", err)
	}
	if _, err := p.FarmByOwner(ctx, dupUser.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("duplicate username created farm:", err)
	}

	dupOwner := integrationAccount(integrationID(4), "qa_collision", now)
	conflictingFarm := integrationSnapshot(dupOwner.ID, integrationFarm, now, raw)
	if err := p.CreateAccountAndFarm(ctx, dupOwner, conflictingFarm); !errors.Is(err, ErrConflict) {
		t.Fatal("duplicate farm ID:", err)
	}
	if _, err := p.AccountByID(ctx, dupOwner.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("farm collision left partial account:", err)
	}
	if _, err := p.AccountByUsername(ctx, dupOwner.UsernameNorm); !errors.Is(err, ErrNotFound) {
		t.Fatal("farm collision left username:", err)
	}
	requireIntegrationSnapshot(t, ctx, p, integrationOwner, integrationFarm, initial)

	other := integrationSnapshot(integrationOtherOwner, integrationOtherFarm, now, raw)
	if err := p.CreateAccountAndFarm(ctx, integrationAccount(integrationOtherOwner, "qa_other", now), other); err != nil {
		t.Fatal("second registration:", err)
	}

	// Two connections contend for the same request. Exactly one mutator runs
	// even if both transactions start before the receipt exists.
	requestID := integrationID(201)
	hash := integrationHash("same-command-body")
	nextRaw := []byte("{\n \"version\":12, \"coins\":101\n}\n")
	response := []byte("{\"done\":true,\"coins\":101}")
	var calls atomic.Int32
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	mutate := func(s Snapshot) (Snapshot, []byte, error) {
		calls.Add(1)
		entered <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return Snapshot{}, nil, ctx.Err()
		}
		if s.Revision != initial.Revision || !bytes.Equal(s.Data, raw) {
			return Snapshot{}, nil, errors.New("mutator saw unexpected base snapshot")
		}
		s.Data = bytes.Clone(nextRaw)
		s.LastSimulatedAt = s.LastSimulatedAt.Add(time.Second)
		return s, bytes.Clone(response), nil
	}
	type applyResult struct {
		receipt Receipt
		err     error
	}
	results := make(chan applyResult, 2)
	start := make(chan struct{})
	var ready sync.WaitGroup
	ready.Add(2)
	for range 2 {
		go func() {
			ready.Done()
			<-start
			r, e := p.Apply(ctx, integrationOwner, integrationFarm, requestID, initial.Revision, hash, mutate)
			results <- applyResult{r, e}
		}()
	}
	ready.Wait()
	close(start)
	select {
	case <-entered:
	case r := <-results:
		close(release)
		t.Fatalf("Apply returned without mutator: %v", r.err)
	case <-ctx.Done():
		close(release)
		t.Fatal("concurrent Apply never reached mutator:", ctx.Err())
	}
	close(release)
	var first, second applyResult
	select {
	case first = <-results:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case second = <-results:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if first.err != nil || second.err != nil || calls.Load() != 1 || first.receipt.Replayed == second.receipt.Replayed {
		t.Fatalf("same-request concurrency: calls=%d first=%+v/%v second=%+v/%v", calls.Load(), first.receipt, first.err, second.receipt, second.err)
	}
	for _, r := range []Receipt{first.receipt, second.receipt} {
		if r.RequestID != requestID || r.BaseRevision != initial.Revision || r.Revision != initial.Revision+1 || !bytes.Equal(r.Response, response) {
			t.Fatalf("bad durable receipt %+v", r)
		}
	}
	// Do not expose the durable response through a returned byte slice.
	first.receipt.Response[0] = '!'
	second.receipt.Response[0] = '!'
	current := initial
	current.Revision++
	current.LastSimulatedAt = current.LastSimulatedAt.Add(time.Second)
	current.Data = nextRaw
	requireIntegrationSnapshot(t, ctx, p, integrationOwner, integrationFarm, current)
	never := func(Snapshot) (Snapshot, []byte, error) {
		calls.Add(1)
		return Snapshot{}, nil, errors.New("unexpected mutator invocation")
	}

	// Replay must precede revision CAS; old expectedRevision is intentional.
	replay, err := p.Apply(ctx, integrationOwner, integrationFarm, requestID, initial.Revision, hash, never)
	if err != nil || !replay.Replayed || replay.BaseRevision != initial.Revision || replay.Revision != current.Revision || !bytes.Equal(replay.Response, response) || calls.Load() != 1 {
		t.Fatal("replay before CAS:", replay, err)
	}
	if _, err = p.Apply(ctx, integrationOwner, integrationFarm, requestID, initial.Revision, integrationHash("different-body"), never); !errors.Is(err, ErrRequestConflict) {
		t.Fatal("same ID different hash:", err)
	}
	if _, err = p.Apply(ctx, integrationOwner, integrationFarm, integrationID(202), initial.Revision, hash, never); !errors.Is(err, ErrStaleRevision) {
		t.Fatal("stale different ID:", err)
	}
	if _, err = p.GetFarm(ctx, integrationOtherOwner, integrationFarm); !integrationNoAccess(err) {
		t.Fatal("foreign GetFarm:", err)
	}
	foreign, err := p.Apply(ctx, integrationOtherOwner, integrationFarm, requestID, initial.Revision, hash, never)
	if !integrationNoAccess(err) || len(foreign.Response) != 0 || foreign.Replayed || calls.Load() != 1 {
		t.Fatal("foreign receipt leakage:", foreign, err)
	}
	requireIntegrationSnapshot(t, ctx, p, integrationOtherOwner, integrationOtherFarm, other)

	// A failed mutator must neither persist modified bytes nor consume ID.
	failedID := integrationID(203)
	rejected := errors.New("synthetic mutate rejection")
	badMutate := func(s Snapshot) (Snapshot, []byte, error) {
		s.Data[0] = '!'
		return s, []byte("must-not-commit"), rejected
	}
	if _, err = p.Apply(ctx, integrationOwner, integrationFarm, failedID, current.Revision, hash, badMutate); !errors.Is(err, rejected) {
		t.Fatal("mutator error:", err)
	}
	requireIntegrationSnapshot(t, ctx, p, integrationOwner, integrationFarm, current)

	// A cancellation after the callback starts must roll back the transaction
	// (both farm update and receipt). Retrying same ID is evidence of no receipt.
	cancelledID := integrationID(204)
	cancelled, cancel := context.WithCancel(ctx)
	var cancelledCalls atomic.Int32
	cancelledMutate := func(s Snapshot) (Snapshot, []byte, error) {
		cancelledCalls.Add(1)
		s.Data = []byte("{\"cancelled\":true}")
		cancel()
		return s, []byte("cancelled"), nil
	}
	_, err = p.Apply(cancelled, integrationOwner, integrationFarm, cancelledID, current.Revision, hash, cancelledMutate)
	cancel()
	if err == nil || cancelledCalls.Load() != 1 {
		t.Fatal("cancelled transaction did not roll back:", err, cancelledCalls.Load())
	}
	requireIntegrationSnapshot(t, ctx, p, integrationOwner, integrationFarm, current)

	commitRetry := func(id string) {
		t.Helper()
		expected := current.Revision
		var retryCalls atomic.Int32
		result, e := p.Apply(ctx, integrationOwner, integrationFarm, id, expected, hash, func(s Snapshot) (Snapshot, []byte, error) {
			retryCalls.Add(1)
			s.Data = bytes.Clone(nextRaw)
			return s, []byte("retry-ok"), nil
		})
		if e != nil || result.Replayed || result.Revision != expected+1 || retryCalls.Load() != 1 || !bytes.Equal(result.Response, []byte("retry-ok")) {
			t.Fatal("retry after rollback:", result, e)
		}
		current.Revision++
		requireIntegrationSnapshot(t, ctx, p, integrationOwner, integrationFarm, current)
	}
	commitRetry(failedID)
	commitRetry(cancelledID)

	// Close the original connection pool and reopen a fresh handle, as a
	// process restart would. Migrations and receipt replay remain durable.
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	restartedDB := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = restartedDB.Close() })
	restarted := New(restartedDB)
	if err = restarted.Migrate(ctx); err != nil {
		t.Fatal("restart migrate:", err)
	}
	requireIntegrationSnapshot(t, ctx, restarted, integrationOwner, integrationFarm, current)
	replay, err = restarted.Apply(ctx, integrationOwner, integrationFarm, requestID, initial.Revision, hash, never)
	if err != nil || !replay.Replayed || replay.Revision != initial.Revision+1 || !bytes.Equal(replay.Response, response) || calls.Load() != 1 {
		t.Fatal("restart replay:", replay, err)
	}
}

func TestPostgresIntegrationRefreshRevokeExpiry(t *testing.T) {
	ctx, db, _ := postgresIntegrationDB(t)
	p := New(db)
	if err := p.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	for _, row := range []struct{ owner, farm, user string }{
		{integrationOwner, integrationFarm, "qa_session_owner"},
		{integrationOtherOwner, integrationOtherFarm, "qa_session_other"},
	} {
		if err := p.CreateAccountAndFarm(ctx, integrationAccount(row.owner, row.user, now), integrationSnapshot(row.owner, row.farm, now, []byte("{\"version\":12}"))); err != nil {
			t.Fatal(err)
		}
	}
	oldDigest, newDigest := integrationHash("refresh-original"), integrationHash("refresh-rotated")
	session := Session{ID: integrationID(301), AccountID: integrationOwner, RefreshDigest: oldDigest, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	if err := p.CreateSession(ctx, session); err != nil {
		t.Fatal("create session:", err)
	}
	got, err := p.SessionByID(ctx, session.ID)
	if err != nil || got.AccountID != session.AccountID || got.RefreshDigest != oldDigest || !got.CreatedAt.Equal(now) || !got.ExpiresAt.Equal(session.ExpiresAt) || got.RevokedAt != nil {
		t.Fatal("read session:", got, err)
	}

	preflight, e := p.SessionByRefreshDigest(ctx, oldDigest)
	if e != nil || preflight.ID != session.ID || preflight.RefreshDigest != oldDigest {
		t.Fatal("refresh digest read-only lookup", e)
	}
	// Rotate one digest atomically, then ensure old tokens cannot be reused.
	rotationAt := now.Add(time.Minute)
	expiration := now.Add(2 * time.Hour)
	rotated, err := p.RotateRefresh(ctx, oldDigest, newDigest, rotationAt, expiration)
	if err != nil || rotated.ID != session.ID || rotated.AccountID != integrationOwner || rotated.RefreshDigest != newDigest || !rotated.ExpiresAt.Equal(expiration) || rotated.RevokedAt != nil {
		t.Fatal("rotate refresh:", rotated, err)
	}
	if _, e := p.SessionByRefreshDigest(ctx, oldDigest); !errors.Is(e, ErrUnauthenticated) {
		t.Fatal("consumed read lookup", e)
	}
	if current, e := p.SessionByRefreshDigest(ctx, newDigest); e != nil || current.ID != session.ID || current.RefreshDigest != newDigest {
		t.Fatal("rotated read lookup", e)
	}
	if _, err = p.RotateRefresh(ctx, oldDigest, integrationHash("replay"), rotationAt, expiration); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("old digest replay:", err)
	}
	if err = p.RevokeSession(ctx, integrationOtherOwner, session.ID, rotationAt); !integrationNoAccess(err) {
		t.Fatal("foreign revoke:", err)
	}
	got, err = p.SessionByID(ctx, session.ID)
	if err != nil || got.RevokedAt != nil || got.RefreshDigest != newDigest {
		t.Fatal("foreign revoke changed session:", got, err)
	}
	revokedAt := rotationAt.Add(time.Minute)
	if err = p.RevokeSession(ctx, integrationOwner, session.ID, revokedAt); err != nil {
		t.Fatal("revoke:", err)
	}
	got, err = p.SessionByID(ctx, session.ID)
	if err != nil || got.RevokedAt == nil || !got.RevokedAt.Equal(revokedAt) {
		t.Fatal("missing revocation timestamp:", got, err)
	}
	if _, err = p.RotateRefresh(ctx, newDigest, integrationHash("after-revoke"), revokedAt, expiration); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("revoked refresh reused:", err)
	}

	// Clock is injected by the caller; simulate expiration, no sleeps required.
	expiring := Session{ID: integrationID(302), AccountID: integrationOwner, RefreshDigest: integrationHash("expires"), CreatedAt: now, ExpiresAt: now.Add(time.Minute)}
	if err = p.CreateSession(ctx, expiring); err != nil {
		t.Fatal("create expiring:", err)
	}
	later := now.Add(time.Minute)
	if _, err = p.RotateRefresh(ctx, expiring.RefreshDigest, integrationHash("expired"), later, later.Add(time.Hour)); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("expired refresh reused at boundary:", err)
	}
	got, err = p.SessionByID(ctx, expiring.ID)
	if err != nil || got.RefreshDigest != expiring.RefreshDigest || !got.ExpiresAt.Equal(expiring.ExpiresAt) {
		t.Fatal("expiry modified digest:", got, err)
	}
}
