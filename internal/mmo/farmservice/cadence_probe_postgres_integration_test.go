package farmservice

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Hiding the optional interface preserves the old no-op Apply route using
// the very same composed PostgreSQL implementation, state and clock.
type p21LegacyCadenceRepo struct {
	storage.FarmRepository
	storage.CadenceRepository
}

type p21ProbeTracer struct{ snapshotSelects atomic.Int64 }

func (p *p21ProbeTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	q := strings.ToLower(d.SQL)
	if strings.HasPrefix(q, "select ") && strings.Contains(q, " from farms ") && strings.Contains(q, "snapshot") {
		p.snapshotSelects.Add(1)
	}
	return ctx
}
func (*p21ProbeTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func p21ProbePG(t *testing.T) (context.Context, *storage.Postgres, *sql.DB, *p21ProbeTracer) {
	t.Helper()
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Skip("set COZYFARM_MMO_TEST_DSN to an isolated loopback dev/test database")
	}
	cfg, err := parseDisposablePGConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	admin := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = admin.Close() })
	var nonce [12]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	schema := "cozyfarm_p21_probe_" + hex.EncodeToString(nonce[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if _, err := admin.ExecContext(c, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg = cfg.Copy()
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	cfg.RuntimeParams["search_path"] = schema
	tracer := &p21ProbeTracer{}
	cfg.Tracer = tracer
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(2)
	t.Cleanup(func() { _ = db.Close() })
	var active string
	if err = db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&active); err != nil || active != schema {
		t.Fatal("wrong scope", err)
	}
	repo := storage.New(db)
	if err = repo.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return ctx, repo, db, tracer
}

func p21ProbeSeed(t *testing.T, ctx context.Context, repo *storage.Postgres, dense bool) (storage.Snapshot, *realtime.FakeClock) {
	t.Helper()
	at := start
	var raw []byte
	if dense {
		// The private authorized QA export stays outside Git. Refuse a
		// different fixture; log only aggregate counts and byte length.
		dir := os.Getenv("COZYFARM_MMO_P21_QA_FIXTURE")
		if dir == "" {
			t.Skip("optional sanitized fixture required for dense A/B")
		}
		var err error
		raw, err = os.ReadFile(filepath.Join(dir, "farm-snapshot.json"))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != "c80a20037c2ef494961e5cbfee6adaffd5838a6cc763e9aef685bfd7ae7848be" {
			t.Fatal("fixture digest mismatch")
		}
		meta, err := os.ReadFile(filepath.Join(dir, "metadata.json"))
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			At time.Time `json:"last_simulated_at"`
		}
		if json.Unmarshal(meta, &m) != nil || m.At.IsZero() {
			t.Fatal("fixture metadata")
		}
		at = m.At
	} else {
		f, err := domain.NewFarm(ctx, at)
		if err != nil {
			t.Fatal(err)
		}
		raw = f.Data
		at = f.LastSimulatedAt
	}
	loaded, err := domain.Decode(domain.Farm{SchemaVersion: domain.SchemaVersion, LastSimulatedAt: at, Data: raw})
	if err != nil {
		t.Fatal("invalid test fixture", err)
	}
	if dense && (len(loaded.Fields) != 5624 || len(loaded.Objects) != 1185) {
		t.Fatal("unexpected fixture counts")
	}
	t.Logf("probe fixture: fields=%d objects=%d bytes=%d", len(loaded.Fields), len(loaded.Objects), len(raw))
	snap := storage.Snapshot{OwnerID: owner, FarmID: farmID, SchemaVersion: domain.SchemaVersion, LastSimulatedAt: at, Data: raw}
	a := storage.Account{ID: owner, Username: "qa_p21_probe", UsernameNorm: "qa_p21_probe", PasswordHash: "opaque-qa-only", CreatedAt: at}
	if err = repo.CreateAccountAndFarm(ctx, a, snap); err != nil {
		t.Fatal(err)
	}
	return snap, realtime.NewFakeClock(at)
}

func p21ProbeService(t *testing.T, repo storage.FarmRepository, clock *realtime.FakeClock) *Service {
	t.Helper()
	s, err := NewWithCadence(repo, clock, CadenceOptions{MonotonicNow: clock.Now, ImpactGate: func(_ context.Context, _, _, _ string, run func() error) error { return run() }})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func p21ProbeNoWrites(t *testing.T, ctx context.Context, repo *storage.Postgres, db *sql.DB, before storage.Snapshot) {
	t.Helper()
	after, err := repo.GetFarm(ctx, owner, farmID)
	if err != nil || after.Revision != before.Revision || !bytes.Equal(after.Data, before.Data) {
		t.Fatal("probe mutated farm", err)
	}
	deadline, err := repo.NextActionNotBefore(ctx, owner, farmID)
	if err != nil || !deadline.IsZero() {
		t.Fatal("probe consumed recovery", err)
	}
	var n int
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts").Scan(&n); err != nil || n != 0 {
		t.Fatal("probe wrote receipt", n, err)
	}
}

func p21ProbeValidTarget(t *testing.T, s *Service, l MovementLease, rev int64) protocol.ToolActionRequest {
	t.Helper()
	e, err := s.movement.acquire(l.farm, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.movement.release(l.farm, e)
	a := e.actor
	at := r.Locate(a.pos)
	for drow := -4; drow <= 4; drow++ {
		for dcol := -4; dcol <= 4; dcol++ {
			q := at.Add(drow, dcol)
			if !q.Valid() {
				continue
			}
			for _, kind := range []string{"harvest", "water", "hoe", "sow"} {
				payload := fmt.Sprintf(`{"row":%d,"col":%d}`, q.Row, q.Col)
				if kind == "sow" {
					payload = fmt.Sprintf(`{"row":%d,"col":%d,"crop_id":0}`, q.Row, q.Col)
				}
				req := toolReq(9000, rev, kind, payload)
				i, err := domain.PrepareToolIntent(req)
				if err == nil {
					if _, err = domain.LockTool(a.view, a.pos, i); err == nil {
						return req
					}
				}
			}
		}
	}
	t.Fatal("fixture has no legal nearby tool target")
	return protocol.ToolActionRequest{}
}

func p21ProbeP95(d []time.Duration) time.Duration {
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	return d[(len(d)*95-1)/100]
}

// PG A/B, service entry point (not direct SQL). Use the optional same
// authorized large fixture if available; default starter exercises path
// selection on regular disposable PG without any private data.
func TestPostgresP21CadenceProbeAB(t *testing.T) {
	for _, dense := range []bool{false, true} {
		name := "starter"
		if dense {
			name = "dense"
		}
		t.Run(name, func(t *testing.T) {
			if dense && os.Getenv("COZYFARM_MMO_P21_QA_FIXTURE") == "" {
				t.Skip("optional fixture")
			}
			ctx, repo, db, tracer := p21ProbePG(t)
			before, clock := p21ProbeSeed(t, ctx, repo, dense)
			for _, fast := range []bool{false, true} {
				mode := "legacy"
				var adapter storage.FarmRepository = p21LegacyCadenceRepo{repo, repo}
				if fast {
					mode = "metadata"
					adapter = repo
				}
				t.Run(mode, func(t *testing.T) {
					s := p21ProbeService(t, adapter, clock)
					l, p := openTest(t, s, owner, farmID, "qa-probe")
					if p.Revision != before.Revision {
						t.Fatal("fixture revision changed")
					}
					target := p21ProbeValidTarget(t, s, l, p.Revision)
					invalid := toolReq(5000, p.Revision, "harvest", `{"row":0,"col":0}`)
					// warm SQL/statement cache
					if out, err := s.ArmAction(ctx, owner, farmID, l.session, l, invalid); !errors.Is(err, domain.ErrInvalidAction) || out.ArmRejectedGeneration != l.generation {
						t.Fatal("warm reject", out, err)
					}
					const n = 300
					measure := func(label string, count int, run func(int)) {
						startSelect := tracer.snapshotSelects.Load()
						d := make([]time.Duration, count)
						for i := range d {
							at := time.Now()
							run(i)
							d[i] = time.Since(at)
						}
						selects := tracer.snapshotSelects.Load() - startSelect
						want := int64(count)
						if fast {
							want = 0
						}
						if selects != want {
							t.Fatalf("%s read %d snapshots want %d", label, selects, want)
						}
						t.Logf("P21 ARM/status %s %s n=%d p95=%s snapshot_selects=%d", mode, label, count, p21ProbeP95(d), selects)
					}
					measure("reject_arm", n, func(i int) {
						req := toolReq(10000+i, p.Revision, "harvest", `{"row":0,"col":0}`)
						out, err := s.ArmAction(ctx, owner, farmID, l.session, l, req)
						if !errors.Is(err, domain.ErrInvalidAction) || out.ArmRejectedGeneration != l.generation || out.Ack != nil || out.Receipt != nil {
							t.Fatal("reject", i, out, err)
						}
					})
					measure("missing_status", n, func(i int) {
						req := toolReq(11000+i, p.Revision, "harvest", `{"row":0,"col":0}`)
						out, err := s.StatusAction(ctx, owner, farmID, l.session, l, req)
						if err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionNotPending || out.Receipt != nil {
							t.Fatal("status", i, out, err)
						}
					})
					// Same pending intent must remain armed on exact replay, not restart
					// or award. Measure normal initial ARM separately from pending repeat.
					arm := armTest(t, s, l, target)
					measure("valid_arm_repeat", 100, func(i int) {
						out, err := s.ArmAction(ctx, owner, farmID, l.session, l, target)
						if err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionArmed || !out.Ack.ExpiresAt.Equal(*arm.ExpiresAt) {
							t.Fatal("arm replay", out, err)
						}
					})
					measure("pending_status", 100, func(i int) {
						out, err := s.StatusAction(ctx, owner, farmID, l.session, l, target)
						if err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionArmed || out.Receipt != nil {
							t.Fatal("pending status", out, err)
						}
					})
					if out, err := s.CancelAction(ctx, owner, farmID, l.session, l, target); err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionCancelled {
						t.Fatal("cancel", out, err)
					}
					// New valid ARM requests (not only repeated pending UUIDs).
					// Cancel each outside the timed window. Stay below the
					// lease's deliberately finite tombstone budget.
					fresh := make([]time.Duration, 100)
					var freshReads int64
					for i := range fresh {
						req := target
						req.RequestID = toolReq(12000+i, p.Revision, "harvest", `{"row":0,"col":0}`).RequestID
						q0 := tracer.snapshotSelects.Load()
						at := time.Now()
						out, err := s.ArmAction(ctx, owner, farmID, l.session, l, req)
						fresh[i] = time.Since(at)
						freshReads += tracer.snapshotSelects.Load() - q0
						if err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionArmed || out.Receipt != nil {
							t.Fatal("fresh valid ARM", out, err)
						}
						if out, err = s.CancelAction(ctx, owner, farmID, l.session, l, req); err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionCancelled {
							t.Fatal("fresh cancel", out, err)
						}
					}
					wantFreshReads := int64(len(fresh))
					if fast {
						wantFreshReads = 0
					}
					if freshReads != wantFreshReads {
						t.Fatal("fresh ARM loaded unexpected snapshot", freshReads, wantFreshReads)
					}
					t.Logf("P21 ARM/status %s fresh_valid_arm n=%d p95=%s snapshot_selects=%d", mode, len(fresh), p21ProbeP95(fresh), freshReads)
					e, err := s.movement.acquire(farmID, false, false)
					if err != nil {
						t.Fatal(err)
					}
					retired := len(e.actor.retired)
					pending := e.actor.pending
					s.movement.release(farmID, e)
					if retired != 101 || pending != nil {
						t.Fatal("reject spent tombstones/pending", retired)
					}
					p21ProbeNoWrites(t, ctx, repo, db, before)
				})
			}
		})
	}
}

// A successful transaction may lose its response. The test adapter only
// hides that receipt once; durable PG receipt still precedes CAS/cooldown.
type p21LostReceiptRepo struct {
	*storage.Postgres
	lose atomic.Bool
}

func (p *p21LostReceiptRepo) ApplyWithCooldown(ctx context.Context, owner, farm, request string, rev int64, hash [32]byte, policy storage.CooldownPolicy, mutate storage.Mutator) (storage.Receipt, error) {
	rec, err := p.Postgres.ApplyWithCooldown(ctx, owner, farm, request, rev, hash, policy, mutate)
	if err == nil && !rec.Replayed && p.lose.Swap(false) {
		return storage.Receipt{}, storage.ErrUnavailable
	}
	return rec, err
}

func TestPostgresP21CadenceProbeImpactAmbiguityAndCorruption(t *testing.T) {
	ctx, repo, db, tracer := p21ProbePG(t)
	before, clock := p21ProbeSeed(t, ctx, repo, false)
	wrapped := &p21LostReceiptRepo{Postgres: repo}
	s := p21ProbeService(t, wrapped, clock)
	l, p := openTest(t, s, owner, farmID, "qa-probe")
	q := toolReq(7001, p.Revision, "sow", `{"row":59,"col":94,"crop_id":0}`)
	other := toolReq(7002, p.Revision, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armTest(t, s, l, q)
	if out, err := s.ArmAction(ctx, owner, farmID, l.session, l, other); !errors.Is(err, ErrActionBusy) || out.ArmRejectedGeneration != l.generation {
		t.Fatal("distinct pending proof", out, err)
	}
	changed := q
	changed.Payload = json.RawMessage(`{"row":59,"col":95,"crop_id":0}`)
	if out, err := s.ArmAction(ctx, owner, farmID, l.session, l, changed); !errors.Is(err, storage.ErrRequestConflict) || out.ArmRejectedGeneration != 0 {
		t.Fatal("same pending UUID proof", out, err)
	}
	if out, err := s.ArmAction(ctx, owner, farmID, l.session, MovementLease{}, other); !errors.Is(err, storage.ErrForbidden) || out.ArmRejectedGeneration != 0 {
		t.Fatal("wrong lease", out, err)
	}
	// A missing receipt is not a completed cancellation. Same-lease cancel
	// must reserve the tombstone before the delayed ARM arrives.
	if out, err := s.StatusAction(ctx, owner, farmID, l.session, l, other); err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionNotPending {
		t.Fatal("missing", out, err)
	}
	if out, err := s.CancelAction(ctx, owner, farmID, l.session, l, other); err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionCancelled {
		t.Fatal("cancel", out, err)
	}
	if out, err := s.ArmAction(ctx, owner, farmID, l.session, l, other); err != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionCancelled || out.ArmRejectedGeneration != 0 {
		t.Fatal("late ARM", out, err)
	}
	p21ProbeNoWrites(t, ctx, repo, db, before)
	releaseTest(t, s, l, q)
	wrapped.lose.Store(true)
	intent, _ := domain.PrepareToolIntent(q)
	clock.Advance(intent.ImpactDelay())
	selects := tracer.snapshotSelects.Load()
	done := s.RunDueActions(ctx, 1)
	if len(done) != 1 || !errors.Is(done[0].Err, storage.ErrUnavailable) || done[0].Receipt != nil || tracer.snapshotSelects.Load() != selects+1 {
		t.Fatal("ambiguous durable impact must full read", done)
	}
	durable, state := stateAt(t, repo, owner, farmID)
	if durable.Revision != 1 || !state.Fields[r.At(59, 94).ID()].Planted {
		t.Fatal("actual impact missing")
	}
	var rawReceipt []byte
	if err := db.QueryRowContext(ctx, "SELECT response FROM farm_command_receipts WHERE farm_id=$1 AND request_id=$2", farmID, q.RequestID).Scan(&rawReceipt); err != nil {
		t.Fatal(err)
	}
	selects = tracer.snapshotSelects.Load()
	out, err := s.StatusAction(ctx, owner, farmID, l.session, l, q)
	if err != nil || out.Receipt == nil || !out.Receipt.Replayed || !bytes.Equal(out.Receipt.Response, rawReceipt) || out.ArmRejectedGeneration != 0 || tracer.snapshotSelects.Load() != selects {
		t.Fatal("lost response replay", out, err)
	}
	if out, err = s.ArmAction(ctx, owner, farmID, l.session, MovementLease{}, q); err != nil || out.Receipt == nil || !bytes.Equal(out.Receipt.Response, rawReceipt) {
		t.Fatal("receipt wins over lease", out, err)
	}
	deadline, err := repo.NextActionNotBefore(ctx, owner, farmID)
	if err != nil || deadline.IsZero() {
		t.Fatal("durable recovery", err)
	}
	clock.Advance(time.Second)
	l, p = openTest(t, s, owner, farmID, "qa-probe-next")
	if p.Revision != 1 {
		t.Fatal("reconnect revision")
	}
	next := toolReq(7003, p.Revision, "water", `{"row":59,"col":94}`)
	armTest(t, s, l, next)
	releaseTest(t, s, l, next)
	// Out-of-band data corruption is not a supported writer. A cached actor
	// may already have armed, but only actual Apply reads/validates the raw
	// bytes and the impact must fail without receipt/currency/XP/revision.
	if _, err = db.ExecContext(ctx, "UPDATE farms SET snapshot=$1 WHERE farm_id=$2", []byte("!"), farmID); err != nil {
		t.Fatal(err)
	}
	iNext, _ := domain.PrepareToolIntent(next)
	clock.Advance(iNext.ImpactDelay())
	done = s.RunDueActions(ctx, 1)
	if len(done) != 1 || !errors.Is(done[0].Err, storage.ErrUnavailable) || done[0].Receipt != nil {
		t.Fatal("corrupt impact committed", done)
	}
	var rev int64
	var count int
	if err = db.QueryRowContext(ctx, "SELECT revision FROM farms WHERE farm_id=$1", farmID).Scan(&rev); err != nil || rev != 1 {
		t.Fatal("corrupt impact changed rev", rev, err)
	}
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts").Scan(&count); err != nil || count != 1 {
		t.Fatal("corrupt impact receipt", count, err)
	}
	if got, err := repo.NextActionNotBefore(ctx, owner, farmID); err != nil || !got.Equal(deadline) {
		t.Fatal("corrupt impact recovery", got, err)
	}
	if out, err = s.StatusAction(ctx, owner, farmID, l.session, l, next); err != nil || out.Receipt != nil || out.Ack == nil || out.Ack.Phase != protocol.ActionCancelled {
		t.Fatal("corrupt no-receipt status", out, err)
	}
	if out, err = s.StatusAction(ctx, owner, farmID, l.session, l, q); err != nil || out.Receipt == nil || !bytes.Equal(out.Receipt.Response, rawReceipt) {
		t.Fatal("immutable replay lost on corrupt bytes", out, err)
	}
	e, err := s.movement.acquire(farmID, false, false)
	if err != nil {
		t.Fatal(err)
	}
	suspended := e.actor != nil && e.actor.suspended
	s.movement.release(farmID, e)
	if !suspended {
		t.Fatal("corrupt impact did not suspend cached actor")
	}
}

func TestPostgresP21CadenceProbeMetadataMismatchIsAmbiguous(t *testing.T) {
	ctx, repo, db, tracer := p21ProbePG(t)
	_, clock := p21ProbeSeed(t, ctx, repo, false)
	s := p21ProbeService(t, repo, clock)
	l, p := openTest(t, s, owner, farmID, "qa-metadata")
	// No supported writer changes the cursor without advancing revision.
	// If it happens out-of-band, do not treat the prior geometry as proven
	// and do not issue a definitive ARM rejection proof.
	if _, err := db.ExecContext(ctx, "UPDATE farms SET last_simulated_at=last_simulated_at - INTERVAL '1 minute' WHERE farm_id=$1", farmID); err != nil {
		t.Fatal(err)
	}
	before := tracer.snapshotSelects.Load()
	q := toolReq(8000, p.Revision, "harvest", `{"row":0,"col":0}`)
	out, err := s.ArmAction(ctx, owner, farmID, l.session, l, q)
	if !errors.Is(err, storage.ErrUnavailable) || out.ArmRejectedGeneration != 0 || out.Receipt != nil || out.Ack != nil || tracer.snapshotSelects.Load() != before {
		t.Fatal("metadata mismatch incorrectly proved", out, err)
	}
	e, err := s.movement.acquire(farmID, false, false)
	if err != nil {
		t.Fatal(err)
	}
	suspended := e.actor != nil && e.actor.suspended && e.actor.pending == nil
	s.movement.release(farmID, e)
	if !suspended {
		t.Fatal("metadata mismatch left stale actor active")
	}
}
