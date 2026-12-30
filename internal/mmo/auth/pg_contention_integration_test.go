package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// A/B witness shares precisely the same harness before and after the change.
// Each run owns a fresh random schema, and only loopback disposable test DBs
// are accepted. The synthetic accounts never use actual user saves.
func authPG(t *testing.T) (*storage.Postgres, *storage.Postgres) {
	t.Helper()
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Skip("set COZYFARM_MMO_TEST_DSN to disposable loopback database")
	}
	cfg, err := pgx.ParseConfig(dsn)
	local := func(host string) bool { ip := net.ParseIP(host); return ip != nil && ip.IsLoopback() }
	if err != nil || !local(cfg.Host) || !strings.HasSuffix(cfg.Database, "_test") {
		t.Fatal("refuse non-local or non-test DB")
	}
	for _, fb := range cfg.Fallbacks {
		if fb == nil || !local(fb.Host) {
			t.Fatal("refuse non-local fallback")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	admin := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { admin.Close() })
	var nonce [12]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	schema := "cozy_auth_opt_" + hex.EncodeToString(nonce[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal("create isolated schema", err)
	}
	t.Cleanup(func() {
		ctx, c := context.WithTimeout(context.Background(), 15*time.Second)
		defer c()
		if _, e := admin.ExecContext(ctx, "DROP SCHEMA "+quoted+" CASCADE"); e != nil {
			t.Error("owned schema cleanup", e)
		}
	})
	cfg = cfg.Copy()
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	cfg.RuntimeParams["search_path"] = schema
	open := func() *storage.Postgres {
		db := stdlib.OpenDB(*cfg)
		db.SetMaxOpenConns(16)
		db.SetMaxIdleConns(16)
		t.Cleanup(func() { db.Close() })
		var actual string
		if err := db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&actual); err != nil || actual != schema {
			t.Fatal("refuse foreign schema", err)
		}
		return storage.New(db)
	}
	a, b := open(), open()
	if err := a.Migrate(ctx); err != nil {
		t.Fatal("migration", err)
	}
	return a, b
}
func seedAuthSession(t testing.TB, s *Service, repo Repository, n int) AuthResult {
	t.Helper()
	id, err := GenerateUUID()
	if err != nil {
		t.Fatal(err)
	}
	farm, err := GenerateUUID()
	if err != nil {
		t.Fatal(err)
	}
	now := s.now()
	name := fmt.Sprintf("qa_%d", n)
	a := storage.Account{ID: id, Username: name, UsernameNorm: name, PasswordHash: s.dummyHash, CreatedAt: now}
	f := storage.Snapshot{FarmID: farm, OwnerID: id, SchemaVersion: 12, Data: []byte(`{"fixture":true}`), LastSimulatedAt: now.Truncate(time.Second)}
	if err = repo.CreateAccountAndFarm(context.Background(), a, f); err != nil {
		t.Fatal(err)
	}
	grant, err := s.issue(context.Background(), Profile{AccountID: id, Username: name, FarmID: farm})
	if err != nil {
		t.Fatal(err)
	}
	return grant
}

func TestPostgresAuthContention(t *testing.T) {
	repo, _ := authPG(t)
	service, err := NewService(repo, fixtureFarm, ServiceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	records := make([]AuthResult, 100)
	for i := range records {
		records[i] = seedAuthSession(t, service, repo, i)
	}
	for _, n := range []int{2, 100} {
		t.Run(fmt.Sprintf("accounts-%d", n), func(t *testing.T) {
			records := records[:n]
			// Warm the same repeated query and connection pool.
			for _, r := range records {
				if _, e := service.Authenticate(context.Background(), r.AccessToken); e != nil {
					t.Fatal(e)
				}
			}
			const rounds = 20
			times := make([]time.Duration, n*rounds)
			startAll := time.Now()
			for j := 0; j < rounds; j++ {
				var wg sync.WaitGroup
				start := make(chan struct{})
				for i, r := range records {
					wg.Add(1)
					go func(i int, r AuthResult) {
						defer wg.Done()
						<-start
						before := time.Now()
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						id, e := service.Authenticate(ctx, r.AccessToken)
						times[j*n+i] = time.Since(before)
						if e != nil || id.AccountID != r.AccountID || id.SessionID != r.SessionID {
							t.Error("auth failed", e)
						}
					}(i, r)
				}
				close(start)
				wg.Wait()
			}
			total := time.Since(startAll)
			sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
			t.Logf("accounts=%d requests=%d total=%v p50=%v p95=%v p99=%v max=%v", n, len(times), total, times[len(times)*50/100], times[len(times)*95/100], times[len(times)*99/100], times[len(times)-1])
		})
	}
}

func TestPostgresAuthCrossProcess(t *testing.T) {
	repoA, repoB := authPG(t)
	a, err := NewService(repoA, fixtureFarm, ServiceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewService(repoB, fixtureFarm, ServiceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first := seedAuthSession(t, a, repoA, 1)
	other := seedAuthSession(t, a, repoA, 2)
	rotated, err := b.Refresh(ctx, testPeer, first.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Authenticate(ctx, first.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("stale token", err)
	}
	if err := a.Logout(ctx, first.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("stale logout", err)
	}
	if _, err := b.Authenticate(ctx, rotated.AccessToken); err != nil {
		t.Fatal(err)
	}
	if err := repoA.RevokeSession(ctx, rotated.AccountID, rotated.SessionID, a.now()); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Authenticate(ctx, rotated.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("remote revoke missed", err)
	}
	if _, err := b.Refresh(ctx, testPeer, rotated.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("resurrection", err)
	}
	if id, err := a.Authenticate(ctx, other.AccessToken); err != nil || id.AccountID != other.AccountID {
		t.Fatal("foreign session impacted", err)
	}
}
