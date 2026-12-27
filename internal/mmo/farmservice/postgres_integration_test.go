package farmservice

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	river "cozyfarm.local/golang/internal/world/river"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// parseDisposablePGConfig fails before connecting or creating schemas.
// Literal loopback only (including every fallback), explicitly designated
// disposable database, never print input/parse errors containing a DSN.
func parseDisposablePGConfig(dsn string) (*pgx.ConnConfig, error) {
	cfg, err := pgx.ParseConfig(dsn)
	hostOK := func(host string) bool { ip := net.ParseIP(host); return ip != nil && ip.IsLoopback() }
	if err != nil || cfg == nil || !hostOK(cfg.Host) || !(cfg.Database == "cozyfarm_mmo_dev" || strings.HasSuffix(cfg.Database, "_test")) {
		return nil, errors.New("refusing non-local/non-dev integration DB")
	}
	for _, fb := range cfg.Fallbacks {
		if fb == nil || !hostOK(fb.Host) {
			return nil, errors.New("refusing non-local DB fallback")
		}
	}
	return cfg, nil
}

func TestDisposablePGConfigGuard(t *testing.T) {
	for _, dsn := range []string{
		"host=127.0.0.1 dbname=cozyfarm_mmo_dev sslmode=disable",
		"host=::1 dbname=cozyfarm_cloud_test sslmode=disable",
		"host=127.0.0.1,::1 dbname=cozyfarm_mmo_dev sslmode=disable",
	} {
		if _, err := parseDisposablePGConfig(dsn); err != nil {
			t.Fatal("valid local disposable rejected", err)
		}
	}
	for _, dsn := range []string{
		"host=localhost dbname=cozyfarm_mmo_dev",
		"host=192.0.2.1 dbname=cozyfarm_mmo_dev",
		"host=127.0.0.1,192.0.2.1 dbname=cozyfarm_mmo_dev sslmode=disable",
		"host=/tmp dbname=cozyfarm_mmo_dev",
		"host=127.0.0.1 dbname=postgres",
		"host=127.0.0.1 dbname=cozyfarm_prod",
		"host=127.0.0.1 port=bad dbname=cozyfarm_mmo_dev",
		"postgres://bad:password-placeholder@[broken",
	} {
		if cfg, err := parseDisposablePGConfig(dsn); err == nil || cfg != nil || strings.Contains(err.Error(), "password-placeholder") {
			t.Fatal("unsafe config accepted or echoed")
		}
	}
}

// Set a disposable dev PostgreSQL DSN, never production. Create/drop only
// our cryptographically random isolated schema; no user data is read.
func TestPostgresServiceAuthoritativeTransaction(t *testing.T) {
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Skip("set COZYFARM_MMO_TEST_DSN to disposable PostgreSQL")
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
	t.Run("MovementAtomicPoseAndReconnect", func(t *testing.T) {
		lease, initial := openTest(t, s2, stranger, strangerFarm, "session-pg")
		moved := move(t, s2, lease, 1, protocol.DirectionRight, 2)
		if moved.X != initial.X+2*MovementStepPixels {
			t.Fatal("wrong native movement", initial, moved)
		}
		before, st := stateAt(t, restored, stranger, strangerFarm)
		if before.Revision != initial.Revision || st.Player.X != initial.X {
			t.Fatal("tick wrote PG")
		}
		rec, err := s2.CommandForSession(ctx, stranger, strangerFarm, "session-pg", "pg-move-sow", initial.Revision, sow())
		if err != nil {
			t.Fatal(err)
		}
		after, st := stateAt(t, restored, stranger, strangerFarm)
		if after.Revision != rec.Revision || st.Player.X != moved.X {
			t.Fatal("pose not atomically persisted")
		}
		pos2 := move(t, s2, lease, 2, protocol.DirectionRight, 1)
		dup, err := s2.CommandForSession(ctx, stranger, strangerFarm, "session-pg", "pg-move-sow", initial.Revision, sow())
		if err != nil || !dup.Replayed || !bytes.Equal(rec.Response, dup.Response) || getPose(t, s2, lease).X != pos2.X {
			t.Fatal("runtime replay", err)
		}
		successor, _ := openTest(t, s2, stranger, strangerFarm, "session-pg-successor")
		pos3 := move(t, s2, successor, 1, protocol.DirectionRight, 1)
		durable, _ := stateAt(t, restored, stranger, strangerFarm)
		for _, session := range []string{"session-pg", "session-pg-successor"} {
			replay, err := s2.CommandForSession(ctx, stranger, strangerFarm, session, "pg-move-sow", initial.Revision, sow())
			if err != nil || !replay.Replayed || !bytes.Equal(rec.Response, replay.Response) {
				t.Fatal("account-scoped cross-session replay", err)
			}
		}
		if _, err := s2.CommandForSession(ctx, stranger, strangerFarm, "session-pg", "pg-wrong-session", durable.Revision, water()); !errors.Is(err, storage.ErrForbidden) {
			t.Fatal("old session consumed successor pose", err)
		}
		unchanged, _ := stateAt(t, restored, stranger, strangerFarm)
		if unchanged.Revision != durable.Revision || !bytes.Equal(unchanged.Data, durable.Data) || getPose(t, s2, successor) != pos3 {
			t.Fatal("cross-session replay/denial modified state")
		}
		if err = s2.CloseMovement(ctx, successor); err != nil {
			t.Fatal(err)
		}
		reopened.Close()
		freshPool := stdlib.OpenDB(*cfg)
		defer freshPool.Close()
		again := storage.New(freshPool)
		s3, err := New(again, clock)
		if err != nil {
			t.Fatal(err)
		}
		_, last := openTest(t, s3, stranger, strangerFarm, "session-pg-new")
		if last.X != pos3.X || last.Revision != rec.Revision+2 {
			t.Fatal("PG reconnect lost checkpoint", last)
		}
	})
	t.Run("ToolCadenceAtomicRecoveryAndRestart", func(t *testing.T) {
		pool := stdlib.OpenDB(*cfg)
		defer pool.Close()
		dbRepo := storage.New(pool)
		f := &rejectingCadencePostgres{Postgres: dbRepo}
		opts := CadenceOptions{MonotonicNow: clock.Now, ImpactGate: func(ctx context.Context, owner, farm, session string, run func() error) error { return run() }}
		svc, err := NewWithCadence(f, clock, opts)
		if err != nil {
			t.Fatal(err)
		}
		lease, initial := openTest(t, svc, owner, farmID, "pg-cadence-a")
		// A real durable lookup must precede a generation tombstone even
		// when ARM has not arrived yet; cancel cannot change DB state.
		cancelled := toolReq(900, initial.Revision, "sow", `{"row":59,"col":94,"crop_id":0}`)
		beforeCancel, _ := stateAt(t, dbRepo, owner, farmID)
		if out, err := svc.CancelAction(ctx, owner, farmID, "pg-cadence-a", lease, cancelled); err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionCancelled || out.Ack.Generation != lease.generation {
			t.Fatal("PG absent cancel tombstone", out, err)
		}
		if out, err := svc.ArmAction(ctx, owner, farmID, "pg-cadence-a", lease, cancelled); err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionCancelled || out.Receipt != nil {
			t.Fatal("PG late arm", out, err)
		}
		if out, err := svc.ReleaseAction(ctx, owner, farmID, "pg-cadence-a", lease, cancelled); err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionCancelled {
			t.Fatal("PG late release", out, err)
		}
		afterCancel, _ := stateAt(t, dbRepo, owner, farmID)
		if afterCancel.Revision != beforeCancel.Revision || !bytes.Equal(afterCancel.Data, beforeCancel.Data) {
			t.Fatal("PG cancel changed snapshot")
		}
		req := toolReq(901, initial.Revision, "sow", `{"row":59,"col":94,"crop_id":0}`)
		armTest(t, svc, lease, req)
		releaseTest(t, svc, lease, req)
		intent, _ := domain.PrepareToolIntent(req)
		clock.Advance(intent.ImpactDelay() - time.Nanosecond)
		if len(svc.RunDueActions(ctx, 1)) != 0 {
			t.Fatal("early PG impact")
		}
		clock.Advance(time.Nanosecond)
		done := svc.RunDueActions(ctx, 1)
		if len(done) != 1 || done[0].Err != nil || done[0].Receipt == nil {
			t.Fatal("PG impact", done)
		}
		receipt := done[0].Receipt
		after, st := stateAt(t, dbRepo, owner, farmID)
		if after.Revision != initial.Revision+1 || !st.Fields[river.At(59, 94).ID()].Planted {
			t.Fatal("PG action not persisted")
		}
		deadline, err := dbRepo.NextActionNotBefore(ctx, owner, farmID)
		if err != nil || deadline.Before(clock.Now().Add(intent.Recovery())) || deadline.Sub(clock.Now().Add(intent.Recovery())) >= time.Microsecond {
			t.Fatal("durable deadline", deadline, err)
		}
		pool.Close()
		newPool := stdlib.OpenDB(*cfg)
		defer newPool.Close()
		restoredRepo := storage.New(newPool)
		f = &rejectingCadencePostgres{Postgres: restoredRepo}
		svc2, err := NewWithCadence(f, clock, opts)
		if err != nil {
			t.Fatal(err)
		}
		newLease, _ := openTest(t, svc2, owner, farmID, "pg-cadence-b")
		next := toolReq(902, after.Revision, "sow", `{"row":59,"col":95,"crop_id":0}`)
		if _, err = svc2.ArmAction(ctx, owner, farmID, "pg-cadence-b", newLease, next); !errors.Is(err, storage.ErrActionCooldown) {
			t.Fatal("restart skipped cooldown", err)
		}
		for _, session := range []string{"pg-cadence-a", "pg-cadence-b"} {
			out, err := svc2.StatusAction(ctx, owner, farmID, session, MovementLease{}, req)
			if err != nil || out.Receipt == nil || !out.Receipt.Replayed || !bytes.Equal(out.Receipt.Response, receipt.Response) {
				t.Fatal("PG replay", err)
			}
		}
		if d, err := restoredRepo.NextActionNotBefore(ctx, owner, farmID); err != nil || !d.Equal(deadline) {
			t.Fatal("replay changed cooldown", d, err)
		}
		clock.Advance(deadline.Sub(clock.Now()))
		armTest(t, svc2, newLease, next)
		releaseTest(t, svc2, newLease, next)
		f.failID = next.RequestID
		clock.Advance(intent.ImpactDelay())
		done = svc2.RunDueActions(ctx, 1)
		if len(done) != 1 || !errors.Is(done[0].Err, storage.ErrUnavailable) {
			t.Fatal("expected actual PG rollback", done)
		}
		final, _ := stateAt(t, restoredRepo, owner, farmID)
		if final.Revision != after.Revision || !bytes.Equal(final.Data, after.Data) {
			t.Fatal("rollback changed snapshot")
		}
		if d, err := restoredRepo.NextActionNotBefore(ctx, owner, farmID); err != nil || !d.Equal(deadline) {
			t.Fatal("rollback changed cooldown", d, err)
		}
		status, err := svc2.StatusAction(ctx, owner, farmID, "pg-cadence-b", newLease, next)
		if err != nil || status.Receipt != nil || status.Ack == nil || status.Ack.Phase != protocol.ActionCancelled {
			t.Fatal("rollback receipt lookup", status, err)
		}
	})

}

// Inject a failure after real detached execution but before the PostgreSQL
// transaction can update snapshot, receipt or cooldown; the arm probe still
// returns its sentinel unchanged. Uses the actual storage implementation.
type rejectingCadencePostgres struct {
	*storage.Postgres
	failID string
}

func (f *rejectingCadencePostgres) ApplyWithCooldown(ctx context.Context, who, id, req string, rev int64, hash [32]byte, p storage.CooldownPolicy, m storage.Mutator) (storage.Receipt, error) {
	return f.Postgres.ApplyWithCooldown(ctx, who, id, req, rev, hash, p, func(s storage.Snapshot) (storage.Snapshot, []byte, error) {
		next, result, err := m(s)
		if err == nil && req == f.failID {
			return storage.Snapshot{}, nil, storage.ErrUnavailable
		}
		return next, result, err
	})
}
