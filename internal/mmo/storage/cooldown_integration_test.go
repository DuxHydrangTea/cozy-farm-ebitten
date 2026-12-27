package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
)

// The fake clock is supplied by the trusted repository caller, never by a
// request body. Nanosecond precision lets the test prove storage rounds up
// (not down) to PostgreSQL's microsecond timestamp precision.
type integrationCadenceClock struct {
	nanos atomic.Int64
	calls atomic.Int32
}

func (c *integrationCadenceClock) Set(t time.Time) { c.nanos.Store(t.UnixNano()) }
func (c *integrationCadenceClock) Now() time.Time {
	c.calls.Add(1)
	return time.Unix(0, c.nanos.Load()).UTC()
}

func cadenceDeadline(finish time.Time, recovery time.Duration) time.Time {
	due := finish.Add(recovery)
	if rounded := due.Truncate(time.Microsecond); rounded.Before(due) {
		return rounded.Add(time.Microsecond)
	}
	return due
}

func requireCadenceDeadline(t *testing.T, ctx context.Context, p *Postgres, owner, farm string, want time.Time) {
	t.Helper()
	got, err := p.NextActionNotBefore(ctx, owner, farm)
	if err != nil || !got.Equal(want) {
		t.Fatalf("deadline got=%v want=%v err=%v", got, want, err)
	}
}

func requireCadenceRejected(t *testing.T, err error, due time.Time) {
	t.Helper()
	var cooldown *ActionCooldownError
	if !errors.Is(err, ErrActionCooldown) || !errors.As(err, &cooldown) || !cooldown.RetryAt.Equal(due) {
		t.Fatalf("expected typed cooldown retryAt=%v; got %v", due, err)
	}
}

func cadenceReceiptCount(t *testing.T, ctx context.Context, p *Postgres, farm string, want int) {
	t.Helper()
	var got int
	if err := p.db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1", farm).Scan(&got); err != nil || got != want {
		t.Fatalf("receipt count got=%d want=%d err=%v", got, want, err)
	}
}

func TestPostgresIntegrationCooldownReplayCutoffRestart(t *testing.T) {
	ctx, db, cfg := postgresIntegrationDB(t)
	p := New(db)
	if err := p.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Minute)
	initial := integrationSnapshot(integrationOwner, integrationFarm, now, []byte("{\"version\":12,\"coins\":100}"))
	if err := p.CreateAccountAndFarm(ctx, integrationAccount(initial.OwnerID, "cooldown_owner", now), initial); err != nil {
		t.Fatal(err)
	}
	other := integrationSnapshot(integrationOtherOwner, integrationOtherFarm, now, []byte("{\"version\":12}"))
	if err := p.CreateAccountAndFarm(ctx, integrationAccount(other.OwnerID, "cooldown_foreign", now), other); err != nil {
		t.Fatal(err)
	}
	requireCadenceDeadline(t, ctx, p, initial.OwnerID, initial.FarmID, time.Time{})
	if _, err := p.NextActionNotBefore(ctx, other.OwnerID, initial.FarmID); !errors.Is(err, ErrForbidden) {
		t.Fatal("foreign cooldown metadata", err)
	}

	recovery := 400 * time.Millisecond
	start := now.Add(137 * time.Nanosecond)
	finish := start.Add(51*time.Millisecond + 149*time.Nanosecond)
	clock := &integrationCadenceClock{}
	clock.Set(start)
	policy := CooldownPolicy{Now: clock.Now, Recovery: recovery}
	wantDue := cadenceDeadline(finish, recovery)
	committedRaw := []byte("{\"version\":12,\"coins\":101}")
	committedResponse := []byte("{\"ok\":true,\"coins\":101}")
	id := integrationID(301)
	h := integrationHash("cooldown committed command")
	mutations := 0
	got, err := p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, id, 0, h, policy, func(s Snapshot) (Snapshot, []byte, error) {
		mutations++
		clock.Set(finish)
		s.Data = bytes.Clone(committedRaw)
		return s, bytes.Clone(committedResponse), nil
	})
	if err != nil || got.Replayed || got.Revision != 1 || mutations != 1 || !bytes.Equal(got.Response, committedResponse) {
		t.Fatal("first cadence command", got, err)
	}
	requireCadenceDeadline(t, ctx, p, initial.OwnerID, initial.FarmID, wantDue)
	if clock.calls.Load() != 2 {
		t.Fatalf("expected gate+completion observation, got %d", clock.calls.Load())
	}
	current := initial
	current.Revision, current.Data = 1, committedRaw
	requireIntegrationSnapshot(t, ctx, p, initial.OwnerID, initial.FarmID, current)

	never := func(Snapshot) (Snapshot, []byte, error) {
		mutations++
		return Snapshot{}, nil, errors.New("unexpected mutator")
	}
	clock.Set(wantDue.Add(-time.Nanosecond))
	observations := clock.calls.Load()
	retry, err := p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, id, 0, h, policy, never)
	if err != nil || !retry.Replayed || retry.Revision != 1 ||
		!bytes.Equal(retry.Response, committedResponse) || clock.calls.Load() != observations || mutations != 1 {
		t.Fatal("exact replay must precede revision and cooldown, with no clock or mutator", retry, err)
	}
	if _, err = p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, id, 0, integrationHash("different"), policy, never); !errors.Is(err, ErrRequestConflict) {
		t.Fatal("changed body", err)
	}
	if _, err = p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, id, 1, h, policy, never); !errors.Is(err, ErrRequestConflict) {
		t.Fatal("changed original base", err)
	}
	if _, err = p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, integrationID(302), 0, h, policy, never); !errors.Is(err, ErrStaleRevision) {
		t.Fatal("stale new request precedes cooldown", err)
	}
	if foreign, e := p.ApplyWithCooldown(ctx, other.OwnerID, initial.FarmID, id, 0, h, policy, never); !errors.Is(e, ErrForbidden) || foreign.Replayed || len(foreign.Response) != 0 {
		t.Fatal("foreign receipt/clock leakage", e)
	}
	if clock.calls.Load() != observations || mutations != 1 {
		t.Fatal("validation/replay touched trusted clock or mutator")
	}
	_, err = p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, integrationID(303), 1, h, policy, never)
	requireCadenceRejected(t, err, wantDue)
	requireCadenceDeadline(t, ctx, p, initial.OwnerID, initial.FarmID, wantDue)
	cadenceReceiptCount(t, ctx, p, initial.FarmID, 1)

	// A fresh repository/pool must observe the same committed UTC deadline.
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	reopenedDB := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = reopenedDB.Close() })
	reopened := New(reopenedDB)
	if err = reopened.Migrate(ctx); err != nil {
		t.Fatal("restart migrate", err)
	}
	requireCadenceDeadline(t, ctx, reopened, initial.OwnerID, initial.FarmID, wantDue)
	_, err = reopened.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, integrationID(303), 1, h, policy, never)
	requireCadenceRejected(t, err, wantDue)

	// Ordinary Apply is the trusted non-cadence operation; updating its
	// snapshot/revision must not clear or extend the cooldown.
	ordinaryRaw := []byte("{\"version\":12,\"coins\":102}")
	if _, err = reopened.Apply(ctx, initial.OwnerID, initial.FarmID, integrationID(304), 1, h, func(s Snapshot) (Snapshot, []byte, error) {
		s.Data = ordinaryRaw
		return s, []byte("{\"ok\":true}"), nil
	}); err != nil {
		t.Fatal("ordinary apply", err)
	}
	requireCadenceDeadline(t, ctx, reopened, initial.OwnerID, initial.FarmID, wantDue)
	_, err = reopened.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, integrationID(305), 2, h, policy, never)
	requireCadenceRejected(t, err, wantDue)

	// The exact same already-rejected new ID succeeds at equality. It has
	// not consumed a receipt, rescheduled the gate, or changed the snapshot.
	clock.Set(wantDue)
	result, err := reopened.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, integrationID(305), 2, h, policy, func(s Snapshot) (Snapshot, []byte, error) {
		mutations++
		return s, []byte("{\"ok\":true}"), nil
	})
	if err != nil || result.Replayed || result.Revision != 3 || mutations != 2 {
		t.Fatal("gate equality", result, err)
	}
	requireCadenceDeadline(t, ctx, reopened, initial.OwnerID, initial.FarmID, wantDue.Add(recovery))
	cadenceReceiptCount(t, ctx, reopened, initial.FarmID, 3)
}

func TestPostgresIntegrationCooldownRejectedMutationRollback(t *testing.T) {
	ctx, db, _ := postgresIntegrationDB(t)
	p := New(db)
	if err := p.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Minute)
	initial := integrationSnapshot(integrationOwner, integrationFarm, now, []byte("{\"version\":12,\"coins\":100}"))
	if err := p.CreateAccountAndFarm(ctx, integrationAccount(initial.OwnerID, "cooldown_rollback", now), initial); err != nil {
		t.Fatal(err)
	}
	clock := &integrationCadenceClock{}
	clock.Set(now)
	policy := CooldownPolicy{Now: clock.Now, Recovery: 100 * time.Millisecond}
	h := integrationHash("roll back command")
	id := integrationID(310)
	invalidMutations := 0
	invalidMutator := func(s Snapshot) (Snapshot, []byte, error) {
		invalidMutations++
		return s, []byte("{\"ok\":true}"), nil
	}
	for _, bad := range []CooldownPolicy{
		{Now: nil, Recovery: time.Millisecond},
		{Now: clock.Now, Recovery: 0},
		{Now: clock.Now, Recovery: -time.Nanosecond},
		{Now: clock.Now, Recovery: 400*time.Millisecond + time.Nanosecond},
	} {
		if _, err := p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, id, 0, h, bad, invalidMutator); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid policy", err)
		}
	}
	if invalidMutations != 0 || clock.calls.Load() != 0 {
		t.Fatal("invalid policy consulted clock/mutator")
	}
	clock.Set(now.Add(-time.Nanosecond))
	if _, err := p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, id, 0, h, policy, invalidMutator); !errors.Is(err, ErrClockBackwards) || invalidMutations != 0 {
		t.Fatal("gate before snapshot clock", err)
	}
	clock.Set(now)
	if _, err := p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, id, 0, h, policy, func(s Snapshot) (Snapshot, []byte, error) {
		s.LastSimulatedAt = now.Add(time.Second)
		return s, []byte("{\"ok\":true}"), nil
	}); !errors.Is(err, ErrClockBackwards) {
		t.Fatal("completion before returned snapshot clock", err)
	}
	requireIntegrationSnapshot(t, ctx, p, initial.OwnerID, initial.FarmID, initial)
	requireCadenceDeadline(t, ctx, p, initial.OwnerID, initial.FarmID, time.Time{})
	cadenceReceiptCount(t, ctx, p, initial.FarmID, 0)
	rejected := errors.New("synthetic rejection")
	if _, err := p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, id, 0, h, policy, func(s Snapshot) (Snapshot, []byte, error) {
		s.Data[0] = '!'
		return s, []byte("not committed"), rejected
	}); !errors.Is(err, rejected) {
		t.Fatal("mutator rejected", err)
	}
	requireIntegrationSnapshot(t, ctx, p, initial.OwnerID, initial.FarmID, initial)
	requireCadenceDeadline(t, ctx, p, initial.OwnerID, initial.FarmID, time.Time{})
	cadenceReceiptCount(t, ctx, p, initial.FarmID, 0)

	if _, err := p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, id, 0, h, policy, func(s Snapshot) (Snapshot, []byte, error) {
		clock.Set(now.Add(-time.Nanosecond))
		s.Data = []byte("{\"version\":12,\"coins\":999}")
		return s, []byte("{\"ok\":true}"), nil
	}); !errors.Is(err, ErrClockBackwards) {
		t.Fatal("backwards observation after successful mutator", err)
	}
	requireIntegrationSnapshot(t, ctx, p, initial.OwnerID, initial.FarmID, initial)
	requireCadenceDeadline(t, ctx, p, initial.OwnerID, initial.FarmID, time.Time{})
	cadenceReceiptCount(t, ctx, p, initial.FarmID, 0)

	// A cancelled transaction and an invalid callback output must both
	// rollback before publishing any deadline/receipt.
	clock.Set(now)
	cancelled, cancel := context.WithCancel(ctx)
	_, err := p.ApplyWithCooldown(cancelled, initial.OwnerID, initial.FarmID, integrationID(311), 0, h, policy, func(s Snapshot) (Snapshot, []byte, error) {
		cancel()
		return s, []byte("{\"ok\":true}"), nil
	})
	cancel()
	if err == nil {
		t.Fatal("cancelled mutation committed")
	}
	if _, err = p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, integrationID(312), 0, h, policy, func(s Snapshot) (Snapshot, []byte, error) {
		s.Revision++
		return s, []byte("{\"ok\":true}"), nil
	}); !errors.Is(err, ErrInvalid) {
		t.Fatal("invalid mutation committed", err)
	}
	requireIntegrationSnapshot(t, ctx, p, initial.OwnerID, initial.FarmID, initial)
	requireCadenceDeadline(t, ctx, p, initial.OwnerID, initial.FarmID, time.Time{})
	cadenceReceiptCount(t, ctx, p, initial.FarmID, 0)

	// Retrying the original failed ID is now a real first commit.
	r, err := p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, id, 0, h, policy, func(s Snapshot) (Snapshot, []byte, error) {
		return s, []byte("{\"ok\":true}"), nil
	})
	if err != nil || r.Replayed || r.Revision != 1 {
		t.Fatal("retry after rollback", r, err)
	}
	due := now.Add(policy.Recovery)
	requireCadenceDeadline(t, ctx, p, initial.OwnerID, initial.FarmID, due)
	// A failed command after an existing deadline expires must preserve that
	// exact past durable deadline, not replace it with zero or a fresh one.
	clock.Set(due.Add(time.Second))
	if _, err = p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, integrationID(313), 1, h, policy, func(s Snapshot) (Snapshot, []byte, error) {
		return s, nil, rejected
	}); !errors.Is(err, rejected) {
		t.Fatal(err)
	}
	requireCadenceDeadline(t, ctx, p, initial.OwnerID, initial.FarmID, due)
	cadenceReceiptCount(t, ctx, p, initial.FarmID, 1)
}

func TestPostgresIntegrationCooldownConcurrentSameAndDifferent(t *testing.T) {
	ctx, db, _ := postgresIntegrationDB(t)
	p := New(db)
	if err := p.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Minute)
	initial := integrationSnapshot(integrationOwner, integrationFarm, now, []byte("{\"version\":12}"))
	if err := p.CreateAccountAndFarm(ctx, integrationAccount(initial.OwnerID, "cooldown_race", now), initial); err != nil {
		t.Fatal(err)
	}
	clock := &integrationCadenceClock{}
	clock.Set(now)
	policy := CooldownPolicy{Now: clock.Now, Recovery: 400 * time.Millisecond}
	h := integrationHash("same cadence command")
	id := integrationID(320)
	var mutations atomic.Int32
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	mutate := func(s Snapshot) (Snapshot, []byte, error) {
		mutations.Add(1)
		entered <- struct{}{}
		select {
		case <-release:
			return s, []byte("{\"ok\":true}"), nil
		case <-ctx.Done():
			return Snapshot{}, nil, ctx.Err()
		}
	}
	type result struct {
		receipt Receipt
		err     error
	}
	outputs := make(chan result, 2)
	var ready sync.WaitGroup
	ready.Add(2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			ready.Done()
			<-start
			r, e := p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, id, 0, h, policy, mutate)
			outputs <- result{r, e}
		}()
	}
	ready.Wait()
	close(start)
	select {
	case <-entered:
	case r := <-outputs:
		close(release)
		t.Fatal("returned before mutator", r.err)
	case <-ctx.Done():
		close(release)
		t.Fatal(ctx.Err())
	}
	close(release)
	first, second := <-outputs, <-outputs
	if first.err != nil || second.err != nil || first.receipt.Replayed == second.receipt.Replayed ||
		first.receipt.Revision != 1 || second.receipt.Revision != 1 || mutations.Load() != 1 || clock.calls.Load() != 2 {
		t.Fatalf("same ID race calls=%d clock=%d errors=%v/%v", mutations.Load(), clock.calls.Load(), first.err, second.err)
	}
	due := now.Add(policy.Recovery)
	requireCadenceDeadline(t, ctx, p, initial.OwnerID, initial.FarmID, due)
	cadenceReceiptCount(t, ctx, p, initial.FarmID, 1)

	// An in-flight command with revision 1 owns the row lock. A distinct
	// command with the same old revision becomes stale; a distinct command
	// anticipating revision 2 reaches the new deadline and is blocked.
	clock.Set(due)
	entered2 := make(chan struct{})
	release2 := make(chan struct{})
	winner := make(chan result, 1)
	go func() {
		r, e := p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, integrationID(321), 1, h, policy, func(s Snapshot) (Snapshot, []byte, error) {
			mutations.Add(1)
			close(entered2)
			select {
			case <-release2:
				return s, []byte("{\"ok\":true}"), nil
			case <-ctx.Done():
				return Snapshot{}, nil, ctx.Err()
			}
		})
		winner <- result{r, e}
	}()
	select {
	case <-entered2:
	case r := <-winner:
		close(release2)
		t.Fatal("winner returned before mutator", r.err)
	case <-ctx.Done():
		close(release2)
		t.Fatal(ctx.Err())
	}
	never := func(Snapshot) (Snapshot, []byte, error) {
		mutations.Add(1)
		return Snapshot{}, nil, errors.New("unexpected concurrent mutation")
	}
	staleResult, nextResult := make(chan error, 1), make(chan error, 1)
	go func() {
		_, e := p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, integrationID(322), 1, h, policy, never)
		staleResult <- e
	}()
	go func() {
		_, e := p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, integrationID(323), 2, h, policy, never)
		nextResult <- e
	}()
	close(release2)
	w := <-winner
	if w.err != nil || w.receipt.Replayed || w.receipt.Revision != 2 {
		t.Fatal("winner", w.err)
	}
	if err := <-staleResult; !errors.Is(err, ErrStaleRevision) {
		t.Fatal("concurrent stale", err)
	}
	nextDue := due.Add(policy.Recovery)
	requireCadenceRejected(t, <-nextResult, nextDue)
	if mutations.Load() != 2 {
		t.Fatal("concurrent loser called mutator", mutations.Load())
	}
	requireCadenceDeadline(t, ctx, p, initial.OwnerID, initial.FarmID, nextDue)
	cadenceReceiptCount(t, ctx, p, initial.FarmID, 2)
}

func TestPostgresIntegrationCooldownUpgradeOldSeedNull(t *testing.T) {
	ctx, db, _ := postgresIntegrationDB(t)
	p := New(db)
	// Apply exact historical migrations 001 and 002 first, then import an
	// ordinary seed using the old schema prior to adding the cooldown column.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `CREATE TABLE schema_migrations (
 version INTEGER PRIMARY KEY CHECK (version > 0),
 checksum BYTEA NOT NULL CHECK (octet_length(checksum) = 32),
 applied_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
)`); err != nil {
		t.Fatal(err)
	}
	if len(schemaMigrations) < 3 {
		t.Fatal("missing forward cooldown migration")
	}
	for i, m := range schemaMigrations[:2] {
		if m.version != i+1 {
			t.Fatal("unexpected historical version", m.version)
		}
		if _, err = tx.ExecContext(ctx, m.sql); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(m.sql))
		if _, err = tx.ExecContext(ctx, "INSERT INTO schema_migrations (version,checksum) VALUES ($1,$2)", m.version, sum[:]); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Minute)
	a := integrationAccount(integrationOwner, "cooldown_old_seed", now)
	initial := integrationSnapshot(a.ID, integrationFarm, now, []byte("{\n\"version\":12\n}\n"))
	h := integrationHash("legacy seed source")
	seed, err := p.ImportSeed(ctx, "old-seed", "Old Farm", 9, h, a, initial)
	if err != nil || seed.Replayed {
		t.Fatal("old schema seed", err)
	}
	if err = p.Migrate(ctx); err != nil {
		t.Fatal("cooldown migration", err)
	}
	if err = p.Migrate(ctx); err != nil {
		t.Fatal("idempotent cooldown migration", err)
	}
	requireIntegrationSnapshot(t, ctx, p, a.ID, initial.FarmID, initial)
	requireCadenceDeadline(t, ctx, p, a.ID, initial.FarmID, time.Time{})
	var isNull bool
	if err = db.QueryRowContext(ctx, "SELECT next_action_not_before IS NULL FROM farms WHERE farm_id=$1", initial.FarmID).Scan(&isNull); err != nil || !isNull {
		t.Fatal("old imported farm did not retain NULL", err)
	}
	replayed, err := p.ImportSeed(ctx, "old-seed", "Old Farm", 9, h, a, initial)
	if err != nil || !replayed.Replayed || !seedReceiptEqual(seed, replayed) {
		t.Fatal("historical seed receipt changed", err)
	}
}
