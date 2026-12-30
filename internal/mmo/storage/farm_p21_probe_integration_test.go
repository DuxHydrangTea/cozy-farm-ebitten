package storage

import (
	"bytes"
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestPostgresIntegrationP21ProbeReceiptAndCooldown(t *testing.T) {
	ctx, db, _ := postgresIntegrationDB(t)
	p := New(db)
	if err := p.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Minute)
	raw := []byte("{\n \"version\":12, \"coins\":100\n}\n")
	initial := integrationSnapshot(integrationOwner, integrationFarm, at, raw)
	if err := p.CreateAccountAndFarm(ctx, integrationAccount(integrationOwner, "qa_p21", at), initial); err != nil {
		t.Fatal(err)
	}
	other := integrationSnapshot(integrationOtherOwner, integrationOtherFarm, at, raw)
	if err := p.CreateAccountAndFarm(ctx, integrationAccount(integrationOtherOwner, "qa_p21_other", at), other); err != nil {
		t.Fatal(err)
	}
	var probe FarmCommandProber = p
	hash := integrationHash("p21")
	clockAt := at.Add(time.Second)
	clocks, checks := 0, 0
	policy := CooldownPolicy{Now: func() time.Time { clocks++; return clockAt }, Recovery: 250 * time.Millisecond}
	check := func(m FarmCommandMetadata) error {
		checks++
		if m.FarmID != initial.FarmID || m.OwnerID != initial.OwnerID || m.SchemaVersion != initial.SchemaVersion ||
			m.Revision != initial.Revision || !m.LastSimulatedAt.Equal(initial.LastSimulatedAt) {
			t.Errorf("unexpected metadata: %+v", m)
		}
		return nil
	}
	never := func(FarmCommandMetadata) error { t.Error("callback ran on replay/rejection"); return ErrInvalid }
	if got, err := probe.ProbeFarmCommand(ctx, integrationOwner, integrationFarm, "p21", 0, hash, &policy, check); got != nil || err != nil || checks != 1 || clocks != 1 {
		t.Fatalf("new probe: got=%+v err=%v checks=%d clocks=%d", got, err, checks, clocks)
	}
	requireIntegrationSnapshot(t, ctx, p, integrationOwner, integrationFarm, initial)
	if deadline, err := p.NextActionNotBefore(ctx, integrationOwner, integrationFarm); err != nil || !deadline.IsZero() {
		t.Fatalf("probe consumed recovery: %v %v", deadline, err)
	}
	var n int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts").Scan(&n); err != nil || n != 0 {
		t.Fatalf("probe created durable receipt: %d %v", n, err)
	}
	reject := errors.New("probe rejection")
	if got, err := probe.ProbeFarmCommand(ctx, integrationOwner, integrationFarm, "abort", 0, hash, nil, func(FarmCommandMetadata) error { return reject }); got != nil || !errors.Is(err, reject) {
		t.Fatal("callback rejection", got, err)
	}
	// A successful mutation still validates the complete snapshot and sets
	// both durable cooldown and byte-exact receipt atomically.
	reply := []byte("{\n \"goods\": 100\n}\n")
	rec, err := p.ApplyWithCooldown(ctx, integrationOwner, integrationFarm, "p21", 0, hash, policy,
		func(s Snapshot) (Snapshot, []byte, error) {
			if !bytes.Equal(s.Data, raw) {
				t.Error("mutator did not receive original JSON")
			}
			s.Data = []byte("{\"version\":12,\"coins\":101}")
			s.LastSimulatedAt = clockAt
			return s, reply, nil
		})
	if err != nil || rec.Replayed || !bytes.Equal(rec.Response, reply) || rec.BaseRevision != 0 || rec.Revision != 1 {
		t.Fatal("mutate", rec, err)
	}
	deadline, err := p.NextActionNotBefore(ctx, integrationOwner, integrationFarm)
	if err != nil || !deadline.Equal(clockAt.Add(policy.Recovery)) {
		t.Fatal(deadline, err)
	}
	clockCount := clocks
	// Replays win before CAS and cooldown even with a regressed clock.
	clockAt = at.Add(-time.Second)
	got, err := probe.ProbeFarmCommand(ctx, integrationOwner, integrationFarm, "p21", 0, hash, &policy, never)
	if err != nil || got == nil || !got.Replayed || got.RequestID != "p21" || got.BaseRevision != 0 || got.Revision != 1 || !bytes.Equal(got.Response, reply) || clocks != clockCount {
		t.Fatal("probe exact replay", got, err, clocks)
	}
	got.Response[0] = '!'
	got, err = probe.ProbeFarmCommand(ctx, integrationOwner, integrationFarm, "p21", 0, hash, nil, never)
	if err != nil || got == nil || !bytes.Equal(got.Response, reply) {
		t.Fatal("receipt was aliased", got, err)
	}
	for _, tc := range []struct {
		name, owner, request string
		rev                  int64
		hash                 [32]byte
		expect               error
	}{
		{"foreign", integrationOtherOwner, "p21", 0, hash, ErrForbidden},
		{"hash", integrationOwner, "p21", 0, integrationHash("other"), ErrRequestConflict},
		{"base", integrationOwner, "p21", 1, hash, ErrRequestConflict},
		{"stale", integrationOwner, "new", 0, hash, ErrStaleRevision},
		{"clock", integrationOwner, "new", 1, hash, ErrClockBackwards},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := probe.ProbeFarmCommand(ctx, tc.owner, integrationFarm, tc.request, tc.rev, tc.hash, &policy, never)
			if got != nil || !errors.Is(err, tc.expect) {
				t.Fatalf("got=%+v err=%v want=%v", got, err, tc.expect)
			}
		})
	}
	clockAt = deadline.Add(-time.Microsecond)
	got, err = probe.ProbeFarmCommand(ctx, integrationOwner, integrationFarm, "new", 1, hash, &policy, never)
	var cooldown *ActionCooldownError
	if got != nil || !errors.As(err, &cooldown) || !cooldown.RetryAt.Equal(deadline) {
		t.Fatal("cooldown", got, err)
	}
	clockAt = deadline
	var entered bool
	got, err = probe.ProbeFarmCommand(ctx, integrationOwner, integrationFarm, "new", 1, hash, &policy, func(m FarmCommandMetadata) error {
		entered = true
		if m.Revision != 1 {
			t.Error("wrong current revision")
		}
		return nil
	})
	if got != nil || err != nil || !entered {
		t.Fatal("exact cutoff", got, err, entered)
	}
	if got, err := p.NextActionNotBefore(ctx, integrationOwner, integrationFarm); err != nil || !got.Equal(deadline) {
		t.Fatal("probe changed deadline", got, err)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	got, err = probe.ProbeFarmCommand(cancelCtx, integrationOwner, integrationFarm, "cancel", 1, hash, nil, func(FarmCommandMetadata) error {
		cancel()
		return nil
	})
	if got != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("canceled probe", got, err)
	}
	// Storage corruption is still fail-closed on any actual load/mutation.
	// Metadata and immutable committed receipt remain independent of the
	// heavyweight snapshot, even if an out-of-band write corrupted JSON.
	if _, err = db.ExecContext(ctx, "UPDATE farms SET snapshot=$1 WHERE farm_id=$2", []byte("!"), integrationFarm); err != nil {
		t.Fatal(err)
	}
	if _, err = p.GetFarm(ctx, integrationOwner, integrationFarm); !errors.Is(err, ErrUnavailable) {
		t.Fatal("corrupt load", err)
	}
	if _, err = p.Apply(ctx, integrationOwner, integrationFarm, "fresh", 1, hash, func(Snapshot) (Snapshot, []byte, error) {
		t.Error("mutator accepted corrupt snapshot")
		return Snapshot{}, nil, ErrInvalid
	}); !errors.Is(err, ErrUnavailable) {
		t.Fatal("corrupt mutate", err)
	}
	got, err = probe.ProbeFarmCommand(ctx, integrationOwner, integrationFarm, "p21", 0, hash, nil, never)
	if err != nil || got == nil || !bytes.Equal(got.Response, reply) {
		t.Fatal("immutable receipt depends on corrupt snapshot", got, err)
	}
}

func TestPostgresIntegrationP21ProbeWaitsThenReplays(t *testing.T) {
	ctx, db, _ := postgresIntegrationDB(t)
	p := New(db)
	if err := p.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Minute)
	initial := integrationSnapshot(integrationOwner, integrationFarm, at, []byte("{\"version\":12}"))
	if err := p.CreateAccountAndFarm(ctx, integrationAccount(integrationOwner, "qa_p21_lock", at), initial); err != nil {
		t.Fatal(err)
	}
	hash := integrationHash("concurrent-probe")
	started := make(chan struct{})
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	applied := make(chan error, 1)
	go func() {
		_, err := p.Apply(ctx, integrationOwner, integrationFarm, "concurrent", 0, hash, func(s Snapshot) (Snapshot, []byte, error) {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return Snapshot{}, nil, ctx.Err()
			}
			return s, []byte("exact reply bytes"), nil
		})
		applied <- err
	}()
	select {
	case <-started:
	case err := <-applied:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	type result struct {
		rec *Receipt
		err error
	}
	probed := make(chan result, 1)
	var checks atomic.Int32
	go func() {
		r, err := p.ProbeFarmCommand(ctx, integrationOwner, integrationFarm, "concurrent", 0, hash, nil, func(FarmCommandMetadata) error {
			checks.Add(1)
			return nil
		})
		probed <- result{r, err}
	}()
	// A per-farm row lock must exclude the probe until the writer commits.
	select {
	case r := <-probed:
		t.Fatalf("probe raced uncommitted writer %+v", r)
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-applied:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case r := <-probed:
		if r.err != nil || r.rec == nil || !r.rec.Replayed || !bytes.Equal(r.rec.Response, []byte("exact reply bytes")) || checks.Load() != 0 {
			t.Fatalf("probe failed to see freshly committed receipt %+v checks=%d", r, checks.Load())
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestPostgresIntegrationP21ProbeWire(t *testing.T) {
	f := p21PerfSetup(t)
	p21PerfRun(t, f, "metadata_probe", 100, func(_ int) {
		got, err := f.p.ProbeFarmCommand(f.ctx, integrationOwner, integrationFarm, "probe", 1, f.replayHash, nil, func(m FarmCommandMetadata) error {
			if m.Revision != 1 || m.OwnerID != integrationOwner || m.FarmID != integrationFarm {
				t.Error("wrong metadata")
			}
			return nil
		})
		if got != nil || err != nil {
			t.Fatal(got, err)
		}
	}, 0)
	p21PerfRun(t, f, "metadata_cooldown_probe", 100, func(_ int) {
		policy := CooldownPolicy{Now: func() time.Time { return f.at.Add(time.Second + MaxActionRecovery) }, Recovery: 200 * time.Millisecond}
		got, err := f.p.ProbeFarmCommand(f.ctx, integrationOwner, integrationFarm, "arm-probe", 1, f.replayHash, &policy, func(m FarmCommandMetadata) error {
			if m.Revision != 1 {
				t.Error("stale metadata")
			}
			return nil
		})
		if got != nil || err != nil {
			t.Fatal(got, err)
		}
	}, 0)
}
