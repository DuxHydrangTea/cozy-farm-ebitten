//go:build s1s2_integration

package farmservice

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/domain/storagecodec"
	"cozyfarm.local/golang/internal/mmo/persistv2"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Actual service + projected storage witness, not HTTP/physical play or a
// load benchmark. Guarded loopback-only dedicated random disposable schema.
func TestPostgresPendingProofCadence(t *testing.T) {
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Skip("set disposable PostgreSQL test DSN")
	}
	cfg, err := parseDisposablePGConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	admin := stdlib.OpenDB(*cfg)
	defer admin.Close()
	var nonce [12]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	schema := "cozyfarm_pending_it_" + hex.EncodeToString(nonce[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	defer func() {
		clean, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if _, err = admin.ExecContext(clean, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error("cleanup owned schema", err)
		}
	}()
	cfg = cfg.Copy()
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	cfg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	db.SetMaxOpenConns(4)
	var scope string
	if err = db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&scope); err != nil || scope != schema {
		t.Fatal("refusing writes outside isolated schema", err)
	}
	plain := storage.New(db)
	if err = plain.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	codec, err := storagecodec.NewHybrid(16, persistv2.EconomyCodec{}, persistv2.ValidateUniqueJSON)
	if err != nil {
		t.Fatal(err)
	}
	validations := 0
	repo, err := storage.NewWithProjection(db, codec, func(s storage.Snapshot) error { validations++; _, err := domain.Decode(fromSnapshot(s)); return err })
	if err != nil {
		t.Fatal(err)
	}
	clock := realtime.NewFakeClock(start)
	s, err := NewWithCadence(repo, clock, CadenceOptions{MonotonicNow: clock.Now, ImpactGate: func(_ context.Context, _, _, _ string, run func() error) error { return run() }})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range [][3]string{{owner, farmID, "qa_pending_a"}, {stranger, strangerFarm, "qa_pending_b"}} {
		snap, err := s.Starter(ctx, p[0], p[1])
		if err != nil {
			t.Fatal(err)
		}
		if err = plain.CreateAccountAndFarm(ctx, storage.Account{ID: p[0], Username: p[2], UsernameNorm: p[2], PasswordHash: "opaque-fixture-hash-not-for-login", CreatedAt: start}, snap); err != nil {
			t.Fatal(err)
		}
		if _, err = repo.MigrateFarmV2(ctx, p[0], p[1], snap.Revision, sha256.Sum256(snap.Data)); err != nil {
			t.Fatal(err)
		}
	}
	countWrites := func(farm string) (receipts, ledger int) {
		t.Helper()
		if err := db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1),(SELECT count(*) FROM economy_ledger WHERE farm_id=$1)", farm).Scan(&receipts, &ledger); err != nil {
			t.Fatal(err)
		}
		return
	}
	l, _ := openTest(t, s, owner, farmID, "a")
	other, _ := openTest(t, s, stranger, strangerFarm, "b")
	req := toolReq(301, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	base, err := repo.GetFarm(ctx, owner, farmID)
	if err != nil {
		t.Fatal(err)
	}
	n := validations
	armTest(t, s, l, req)
	if validations <= n || !pendingWitness(t, s, l).valid() {
		t.Fatal("ARM lacked actual full validation")
	}
	n = validations
	releaseTest(t, s, l, req)
	for range 3 {
		out, err := s.StatusAction(ctx, owner, farmID, "a", l, req)
		if err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionScheduled {
			t.Fatal("live status", err)
		}
	}
	if validations != n {
		t.Fatal("release/status performed full Join", validations-n)
	}
	if a, b := countWrites(farmID); a != 0 || b != 0 {
		t.Fatal("ephemeral action wrote", a, b)
	}
	if deadline, e := repo.NextActionNotBefore(ctx, owner, farmID); e != nil || !deadline.IsZero() {
		t.Fatal("ephemeral deadline", e)
	}
	// Wallet-only valid domain drift at the same revision after release.
	if _, err = db.ExecContext(ctx, "UPDATE player_wallets SET balance=balance+1 WHERE account_id=$1", owner); err != nil {
		t.Fatal(err)
	}
	i, _ := domain.PrepareToolIntent(req)
	clock.Advance(i.ImpactDelay())
	done := s.RunDueActions(ctx, 1)
	if len(done) != 1 || !errors.Is(done[0].Err, storage.ErrRepresentationDrift) || done[0].Receipt != nil {
		t.Fatal("same-rev drift committed at impact", done)
	}
	if validations <= n {
		t.Fatal("impact did not fully validate")
	}
	if _, err = s.MovementPose(l); !errors.Is(err, storage.ErrUnauthenticated) {
		t.Fatal("stale lease retained", err)
	}
	if _, err = s.MovementPose(other); err != nil {
		t.Fatal("other lease revoked", err)
	}
	if a, b := countWrites(farmID); a != 0 || b != 0 {
		t.Fatal("rejected impact wrote", a, b)
	}
	if deadline, e := repo.NextActionNotBefore(ctx, owner, farmID); e != nil || !deadline.IsZero() {
		t.Fatal("rejected impact consumed cooldown", e)
	}
	if _, err = db.ExecContext(ctx, "UPDATE player_wallets SET balance=balance-1 WHERE account_id=$1", owner); err != nil {
		t.Fatal(err)
	}
	restored, err := repo.GetFarm(ctx, owner, farmID)
	if err != nil || restored.Representation != base.Representation || !bytes.Equal(restored.Data, base.Data) {
		t.Fatal("fixture restore", err)
	}
	l, _ = openTest(t, s, owner, farmID, "new")
	req = toolReq(302, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armTest(t, s, l, req)
	n = validations
	releaseTest(t, s, l, req)
	if validations != n {
		t.Fatal("normal release joined")
	}
	i, _ = domain.PrepareToolIntent(req)
	clock.Advance(i.ImpactDelay())
	done = s.RunDueActions(ctx, 1)
	if len(done) != 1 || done[0].Err != nil || done[0].Receipt == nil || validations <= n {
		t.Fatal("valid impact failed full commit", done)
	}
	if a, _ := countWrites(farmID); a != 1 {
		t.Fatal("wrong receipt count", a)
	}
	n = validations
	out, err := s.StatusAction(ctx, owner, farmID, "old", MovementLease{}, req)
	if err != nil || out.Receipt == nil || !out.Receipt.Replayed || validations != n || !bytes.Equal(out.Receipt.Response, done[0].Receipt.Response) {
		t.Fatal("replay failed/loaded", err)
	}
	// PostgreSQL deliberately rounds the durable deadline upward to the
	// microsecond. Advance to the actual persisted value, never earlier.
	due, err := repo.NextActionNotBefore(ctx, owner, farmID)
	if err != nil || due.Before(clock.Now().Add(i.Recovery())) || due.After(clock.Now().Add(i.Recovery()+time.Microsecond)) {
		t.Fatal("unexpected durable recovery", err)
	}
	clock.Advance(due.Sub(clock.Now()))
	next := toolReq(303, 1, "water", `{"row":59,"col":94}`)
	armTest(t, s, l, next)
	if !pendingWitness(t, s, l).valid() {
		t.Fatal("weak postcommit proof not established")
	}
	n = validations
	out, err = s.CancelAction(ctx, owner, farmID, "new", l, next)
	if err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionCancelled || validations != n {
		t.Fatal("postcommit cancel rejoined", err)
	}
	if a, _ := countWrites(farmID); a != 1 {
		t.Fatal("postcommit cancel wrote", a)
	}
}
