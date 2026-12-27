package farmservice

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Set a disposable dev PostgreSQL DSN, never production. Create/drop only
// our cryptographically random isolated schema; no user data is read.
func TestPostgresServiceAuthoritativeTransaction(t *testing.T) {
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Skip("set COZYFARM_MMO_TEST_DSN to disposable PostgreSQL")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test DSN")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	admin := stdlib.OpenDB(*cfg)
	defer admin.Close()
	var nonce [12]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	schema := "cozyfarm_service_it_" + hex.EncodeToString(nonce[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal("create isolated test schema", err)
	}
	defer func() {
		clean, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if _, err := admin.ExecContext(clean, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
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
	db.SetMaxOpenConns(8)
	var scope string
	if err = db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&scope); err != nil || scope != schema {
		t.Fatal("refuse writes outside owned schema", err)
	}
	repo := storage.New(db)
	if err = repo.Migrate(ctx); err != nil {
		t.Fatal("migration", err)
	}
	clock := realtime.NewFakeClock(start)
	s, err := New(repo, clock)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range [][3]string{{owner, farmID, "qa_service_a"}, {stranger, strangerFarm, "qa_service_b"}} {
		snap, err := s.Starter(ctx, p[0], p[1])
		if err != nil {
			t.Fatal(err)
		}
		// Opaque test hash is not a real person's password; auth is separately tested.
		account := storage.Account{ID: p[0], Username: p[2], UsernameNorm: p[2], PasswordHash: "opaque-fixture-hash-not-for-login", CreatedAt: start}
		if err = repo.CreateAccountAndFarm(ctx, account, snap); err != nil {
			t.Fatal("seed synthetic farm", err)
		}
	}
	exerciseLifecycle(t, s, repo, clock)
	// Force physical connection recreation and verify durable state/receipt.
	db.Close()
	reopened := stdlib.OpenDB(*cfg)
	defer reopened.Close()
	restored := storage.New(reopened)
	snap, st := stateAt(t, restored, owner, farmID)
	if snap.Revision != 3 || st.Harvest == 0 {
		t.Fatal("reopen lost progress")
	}
	s2, err := New(restored, clock)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := s2.Command(ctx, owner, farmID, "reap-1", 2, harvest())
	if err != nil || !replay.Replayed || replay.Revision != 3 {
		t.Fatal("reopened receipt lost", err)
	}
}
