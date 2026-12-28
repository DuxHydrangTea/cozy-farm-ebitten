package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/persistv2"
	r "cozyfarm.local/golang/internal/world/river"
)

func projectionDomainState(s Snapshot) (*r.State, error) {
	return domain.Decode(domain.Farm{SchemaVersion: s.SchemaVersion, LastSimulatedAt: s.LastSimulatedAt, Data: s.Data})
}
func projectionRequireCanonical(t *testing.T, ctx context.Context, p *Postgres, want Snapshot) Snapshot {
	t.Helper()
	got, e := p.GetFarm(ctx, want.OwnerID, want.FarmID)
	if e != nil || got.OwnerID != want.OwnerID || got.FarmID != want.FarmID || got.SchemaVersion != want.SchemaVersion || got.Revision != want.Revision || !got.LastSimulatedAt.Equal(want.LastSimulatedAt) || !persistv2.EqualJSON(got.Data, want.Data) {
		t.Fatalf("reconstructed canonical mismatch: revision=%d wanted=%d err=%v", got.Revision, want.Revision, e)
	}
	if _, e = projectionDomainState(got); e != nil {
		t.Fatal("reconstruction invalid:", e)
	}
	return got
}
func projectionExec(t *testing.T, ctx context.Context, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, e := db.ExecContext(ctx, q, args...); e != nil {
		t.Fatal("fixture SQL:", e)
	}
}
func projectionCount(t *testing.T, ctx context.Context, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if e := db.QueryRowContext(ctx, q, args...).Scan(&n); e != nil {
		t.Fatal(e)
	}
	return n
}
func projectionNoRows(t *testing.T, ctx context.Context, db *sql.DB, owner, farm string) {
	t.Helper()
	for _, q := range []struct{ query, id string }{
		{"SELECT count(*) FROM player_wallets WHERE account_id=$1", owner},
		{"SELECT count(*) FROM inventory_containers WHERE account_id=$1", owner},
		{"SELECT count(*) FROM farm_projections WHERE farm_id=$1", farm},
		{"SELECT count(*) FROM farm_storage_migrations WHERE farm_id=$1", farm},
		{"SELECT count(*) FROM economy_ledger WHERE farm_id=$1", farm},
	} {
		if n := projectionCount(t, ctx, db, q.query, q.id); n != 0 {
			t.Fatalf("failed cutover left %d rows: %s", n, q.query)
		}
	}
}
func projectionBuy(t *testing.T, quantity int, feed bool, response []byte, calls *int) Mutator {
	t.Helper()
	return func(s Snapshot) (Snapshot, []byte, error) {
		*calls++
		st, e := projectionDomainState(s)
		if e != nil {
			return Snapshot{}, nil, e
		}
		ok := false
		if feed {
			ok = st.BuyFeed(quantity)
		} else {
			ok = st.BuySeeds(r.CropWheat, quantity)
		}
		if !ok {
			return Snapshot{}, nil, errors.New("fixture purchase failed")
		}
		if e = st.Validate(); e != nil {
			return Snapshot{}, nil, e
		}
		s.Data, e = json.Marshal(st)
		if e != nil {
			return Snapshot{}, nil, e
		}
		return s, bytes.Clone(response), nil
	}
}

// Real PostgreSQL, in the helper's unique disposable schema only. The
// canonical payload is an actual domain.NewFarm V12, not permissive fake JSON.
func TestPostgresIntegrationProjectionCutoverAndTransactionalLedger(t *testing.T) {
	ctx, db, _ := postgresIntegrationDB(t)
	plain := New(db)
	if e := plain.Migrate(ctx); e != nil {
		t.Fatal("migration 004:", e)
	}
	p, e := NewWithProjection(db, persistv2.EconomyCodec{}, func(s Snapshot) error { _, e := projectionDomainState(s); return e })
	if e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	farm, e := domain.NewFarm(ctx, now)
	if e != nil {
		t.Fatal("new V12 domain:", e)
	}
	initial := Snapshot{FarmID: integrationFarm, OwnerID: integrationOwner, SchemaVersion: farm.SchemaVersion, Revision: 0, LastSimulatedAt: farm.LastSimulatedAt, Data: bytes.Clone(farm.Data)}
	if e = plain.CreateAccountAndFarm(ctx, integrationAccount(integrationOwner, "qa_projection", now), initial); e != nil {
		t.Fatal(e)
	}
	foreign := initial
	foreign.OwnerID = integrationOtherOwner
	foreign.FarmID = integrationOtherFarm
	if e = plain.CreateAccountAndFarm(ctx, integrationAccount(integrationOtherOwner, "qa_projection_other", now), foreign); e != nil {
		t.Fatal(e)
	}
	projectionNoRows(t, ctx, db, initial.OwnerID, initial.FarmID)
	// Existing snapshot command and exact response/cooldown survive migration.
	oldID, oldHash := "qa_before_projection", integrationHash("before projection")
	oldReply := []byte("{ \"legacy_receipt\" : true }\n")
	oldCalls := 0
	gate := now.Add(time.Second)
	policy := CooldownPolicy{Now: func() time.Time { return gate }, Recovery: 200 * time.Millisecond}
	oldReceipt, e := plain.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, oldID, 0, oldHash, policy, projectionBuy(t, 1, false, oldReply, &oldCalls))
	if e != nil || oldCalls != 1 || oldReceipt.Revision != 1 || !bytes.Equal(oldReceipt.Response, oldReply) {
		t.Fatal("legacy receipt:", oldReceipt, e)
	}
	before, e := plain.GetFarm(ctx, initial.OwnerID, initial.FarmID)
	if e != nil {
		t.Fatal(e)
	}
	source := bytes.Clone(before.Data)
	digest := sha256.Sum256(source)
	deadline, e := plain.NextActionNotBefore(ctx, before.OwnerID, before.FarmID)
	if e != nil || !deadline.Equal(gate.Add(policy.Recovery)) {
		t.Fatal("source cooldown:", deadline, e)
	}
	if _, e = p.MigrateFarmV2(ctx, integrationOtherOwner, before.FarmID, before.Revision, digest); !errors.Is(e, ErrForbidden) {
		t.Fatal("foreign migration:", e)
	}
	if _, e = p.MigrateFarmV2(ctx, before.OwnerID, before.FarmID, before.Revision+1, digest); !errors.Is(e, ErrStaleRevision) {
		t.Fatal("stale migration:", e)
	}
	if _, e = p.MigrateFarmV2(ctx, before.OwnerID, before.FarmID, before.Revision, integrationHash("wrong source")); !errors.Is(e, ErrConflict) {
		t.Fatal("wrong digest:", e)
	}
	projectionNoRows(t, ctx, db, before.OwnerID, before.FarmID)
	// Fail AFTER inserting projections, at migration receipt insertion.
	projectionExec(t, ctx, db, `CREATE FUNCTION qa_projection_reject_migration() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic rollback witness' USING ERRCODE='23514'; END; $$;
 CREATE TRIGGER qa_projection_migration_failure BEFORE INSERT ON farm_storage_migrations FOR EACH ROW EXECUTE FUNCTION qa_projection_reject_migration();`)
	if _, e = p.MigrateFarmV2(ctx, before.OwnerID, before.FarmID, before.Revision, digest); e == nil {
		t.Fatal("injected migration fault committed")
	}
	requireIntegrationSnapshot(t, ctx, plain, before.OwnerID, before.FarmID, before)
	projectionNoRows(t, ctx, db, before.OwnerID, before.FarmID)
	if got, e := plain.NextActionNotBefore(ctx, before.OwnerID, before.FarmID); e != nil || !got.Equal(deadline) {
		t.Fatal("failed migration changed cooldown", e)
	}
	projectionExec(t, ctx, db, "DROP TRIGGER qa_projection_migration_failure ON farm_storage_migrations")
	receipt, e := p.MigrateFarmV2(ctx, before.OwnerID, before.FarmID, before.Revision, digest)
	if e != nil || receipt.Replayed || receipt.FarmID != before.FarmID || receipt.SourceRevision != before.Revision || receipt.SourceSHA256 != digest || receipt.MigratedAt.IsZero() {
		t.Fatal("cutover:", receipt, e)
	}
	var layout int
	var missingSnapshot bool
	if e = db.QueryRowContext(ctx, "SELECT storage_schema_version,snapshot IS NULL FROM farms WHERE farm_id=$1", before.FarmID).Scan(&layout, &missingSnapshot); e != nil || layout != 2 || !missingSnapshot {
		t.Fatal("layout marker/mutable old bytes:", layout, missingSnapshot, e)
	}
	var backup, sha []byte
	var sourceRev int64
	var cursor, storedDeadline time.Time
	if e = db.QueryRowContext(ctx, "SELECT source_snapshot,source_sha256,source_revision,source_last_simulated_at,source_next_action_not_before FROM farm_storage_migrations WHERE farm_id=$1", before.FarmID).Scan(&backup, &sha, &sourceRev, &cursor, &storedDeadline); e != nil || !bytes.Equal(backup, source) || !bytes.Equal(sha, digest[:]) || sourceRev != before.Revision || !cursor.Equal(before.LastSimulatedAt) || !storedDeadline.Equal(deadline) {
		t.Fatal("immutable archive mismatch:", e)
	}
	projectionRequireCanonical(t, ctx, p, before)
	if got, e := p.NextActionNotBefore(ctx, before.OwnerID, before.FarmID); e != nil || !got.Equal(deadline) {
		t.Fatal("cutover cooldown:", got, e)
	}
	if n := projectionCount(t, ctx, db, "SELECT count(*) FROM economy_ledger WHERE farm_id=$1", before.FarmID); n != 0 {
		t.Fatal("migration fabricated gameplay ledger", n)
	}
	if n := projectionCount(t, ctx, db, "SELECT count(*) FROM inventory_containers WHERE account_id=$1", before.OwnerID); n != 3 {
		t.Fatal("containers not exactly bag/shipping/warehouse", n)
	}
	// Regular repository cannot reconstruct layout 2 or serve its stale backup.
	if _, e = plain.GetFarm(ctx, before.OwnerID, before.FarmID); !errors.Is(e, ErrUnavailable) {
		t.Fatal("ordinary GetFarm served cutover:", e)
	}
	if _, e = plain.FarmByOwner(ctx, before.OwnerID); !errors.Is(e, ErrUnavailable) {
		t.Fatal("ordinary FarmByOwner served cutover:", e)
	}
	noCalls := 0
	never := func(Snapshot) (Snapshot, []byte, error) {
		noCalls++
		return Snapshot{}, nil, errors.New("must not invoke mutator")
	}
	if _, e = plain.Apply(ctx, before.OwnerID, before.FarmID, "qa_plain_write", before.Revision, integrationHash("no"), never); !errors.Is(e, ErrUnavailable) || noCalls != 0 {
		t.Fatal("ordinary repo attempted V2 write", e)
	}
	if _, e = p.GetFarm(ctx, integrationOtherOwner, before.FarmID); !errors.Is(e, ErrForbidden) {
		t.Fatal("foreign read", e)
	}
	if _, e = p.Apply(ctx, integrationOtherOwner, before.FarmID, oldID, 0, oldHash, never); !errors.Is(e, ErrForbidden) || noCalls != 0 {
		t.Fatal("foreign prior receipt", e)
	}
	replay, e := p.ApplyWithCooldown(ctx, before.OwnerID, before.FarmID, oldID, 0, oldHash, CooldownPolicy{Now: func() time.Time { t.Error("replay read clock"); return time.Time{} }, Recovery: 200 * time.Millisecond}, never)
	if e != nil || !replay.Replayed || replay.Revision != oldReceipt.Revision || !bytes.Equal(replay.Response, oldReply) || noCalls != 0 {
		t.Fatal("pre-cutover receipt replay:", replay, e)
	}
	if _, e = p.ApplyWithCooldown(ctx, before.OwnerID, before.FarmID, "qa_too_soon", before.Revision, integrationHash("too soon"), policy, never); !errors.Is(e, ErrActionCooldown) || noCalls != 0 {
		t.Fatal("cooldown lost after migration", e)
	}
	// Valid V2 purchase crosses actual wallet + bag rows and commits two ledger lines.
	current := projectionRequireCanonical(t, ctx, p, before)
	oldState, e := projectionDomainState(current)
	if e != nil {
		t.Fatal(e)
	}
	newID, newHash := "qa_v2_purchase", integrationHash("V2 buy")
	newReply := []byte("{\"bought\":2}\n")
	newCalls := 0
	newGate := deadline.Add(time.Second)
	nextPolicy := CooldownPolicy{Now: func() time.Time { return newGate }, Recovery: 200 * time.Millisecond}
	bought, e := p.ApplyWithCooldown(ctx, before.OwnerID, before.FarmID, newID, before.Revision, newHash, nextPolicy, projectionBuy(t, 2, true, newReply, &newCalls))
	if e != nil || bought.Replayed || bought.Revision != before.Revision+1 || !bytes.Equal(bought.Response, newReply) || newCalls != 1 {
		t.Fatal("V2 purchase:", bought, e)
	}
	current, e = p.GetFarm(ctx, before.OwnerID, before.FarmID)
	if e != nil {
		t.Fatal(e)
	}
	newState, e := projectionDomainState(current)
	if e != nil {
		t.Fatal(e)
	}
	cost := 2 * oldState.CoinScale(r.FeedUnitPrice)
	item := r.RationItem
	if newState.Coins != oldState.Coins-cost || newState.BagQty(item) != oldState.BagQty(item)+2 {
		t.Fatal("V2 canonical purchase values")
	}
	var balance, qty int64
	if e = db.QueryRowContext(ctx, "SELECT balance FROM player_wallets WHERE account_id=$1 AND currency_id=1", before.OwnerID).Scan(&balance); e != nil || balance != int64(newState.Coins) {
		t.Fatal("wallet row", balance, e)
	}
	if e = db.QueryRowContext(ctx, `SELECT i.quantity FROM inventory_items i JOIN inventory_containers c ON c.container_id=i.container_id WHERE c.account_id=$1 AND c.kind='bag' AND i.item_id=$2`, before.OwnerID, int(item)).Scan(&qty); e != nil || qty != int64(newState.BagQty(item)) {
		t.Fatal("bag row", qty, e)
	}
	rows, e := db.QueryContext(ctx, "SELECT delta,resulting_quantity,currency_id,item_id,source_key,sink_key FROM economy_ledger WHERE farm_id=$1 AND request_id=$2 ORDER BY line_no", before.FarmID, newID)
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	var lines int
	for rows.Next() {
		var delta, after int64
		var currency, id sql.NullInt64
		var src, sink string
		if e = rows.Scan(&delta, &after, &currency, &id, &src, &sink); e != nil {
			t.Fatal(e)
		}
		switch lines {
		case 0:
			if delta != -int64(cost) || after != balance || !currency.Valid || currency.Int64 != 1 || id.Valid || src != "wallet:coin" || sink != "domain" {
				t.Fatal("wallet ledger", delta, after, currency, id, src, sink)
			}
		case 1:
			if delta != 2 || after != qty || currency.Valid || !id.Valid || id.Int64 != int64(item) || src != "domain" || sink != "bag:64" {
				t.Fatal("bag ledger", delta, after, currency, id, src, sink)
			}
		default:
			t.Fatal("extra ledger line")
		}
		lines++
	}
	if e = rows.Err(); e != nil || lines != 2 {
		t.Fatal("ledger count", lines, e)
	}
	rows.Close()
	if second, e := p.Apply(ctx, before.OwnerID, before.FarmID, newID, before.Revision, newHash, never); e != nil || !second.Replayed || !bytes.Equal(second.Response, newReply) || second.Revision != bought.Revision || noCalls != 0 {
		t.Fatal("V2 replay:", second, e)
	}
	if _, e = p.Apply(ctx, before.OwnerID, before.FarmID, newID, before.Revision, integrationHash("wrong"), never); !errors.Is(e, ErrRequestConflict) {
		t.Fatal("V2 conflicting replay", e)
	}
	if _, e = p.Apply(ctx, before.OwnerID, before.FarmID, "qa_stale_new", before.Revision, newHash, never); !errors.Is(e, ErrStaleRevision) {
		t.Fatal("V2 stale request", e)
	}
	if n := projectionCount(t, ctx, db, "SELECT count(*) FROM economy_ledger WHERE farm_id=$1", before.FarmID); n != 2 || noCalls != 0 {
		t.Fatal("replay duplicated ledger", n, noCalls)
	}
	if m, e := p.MigrateFarmV2(ctx, before.OwnerID, before.FarmID, before.Revision, digest); e != nil || !m.Replayed || !m.MigratedAt.Equal(receipt.MigratedAt) || m.SourceSHA256 != receipt.SourceSHA256 {
		t.Fatal("migration idempotency after live mutation", m, e)
	}
	if _, e = p.MigrateFarmV2(ctx, before.OwnerID, before.FarmID, current.Revision, digest); !errors.Is(e, ErrConflict) {
		t.Fatal("wrong archived revision accepted", e)
	}
	// Throw on command receipt insertion AFTER wallet, inventory, ledger and
	// anchor UPDATE. Exact rollback means same request is still admissible.
	failID, failHash := "qa_v2_rollback", integrationHash("V2 rollback")
	projectionExec(t, ctx, db, `CREATE FUNCTION qa_projection_reject_command() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.request_id='qa_v2_rollback' THEN RAISE EXCEPTION 'synthetic command failure' USING ERRCODE='23514'; END IF; RETURN NEW; END; $$;
 CREATE TRIGGER qa_projection_command_failure BEFORE INSERT ON farm_command_receipts FOR EACH ROW EXECUTE FUNCTION qa_projection_reject_command();`)
	failCalls := 0
	if _, e = p.Apply(ctx, before.OwnerID, before.FarmID, failID, current.Revision, failHash, projectionBuy(t, 1, true, []byte("retry"), &failCalls)); e == nil || failCalls != 1 {
		t.Fatal("injected receipt failure", e, failCalls)
	}
	projectionRequireCanonical(t, ctx, p, current)
	if n := projectionCount(t, ctx, db, "SELECT count(*) FROM economy_ledger WHERE farm_id=$1", before.FarmID); n != 2 {
		t.Fatal("failed transaction left ledger", n)
	}
	if n := projectionCount(t, ctx, db, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1 AND request_id=$2", before.FarmID, failID); n != 0 {
		t.Fatal("failed transaction left receipt", n)
	}
	if got, e := p.NextActionNotBefore(ctx, before.OwnerID, before.FarmID); e != nil || !got.Equal(newGate.Add(nextPolicy.Recovery)) {
		t.Fatal("failed transaction changed cooldown", got, e)
	}
	projectionExec(t, ctx, db, "DROP TRIGGER qa_projection_command_failure ON farm_command_receipts")
	if retry, e := p.Apply(ctx, before.OwnerID, before.FarmID, failID, current.Revision, failHash, projectionBuy(t, 1, true, []byte("retry"), &failCalls)); e != nil || retry.Replayed || retry.Revision != current.Revision+1 || failCalls != 2 {
		t.Fatal("receipt rollback retry", retry, e, failCalls)
	}
	var finalBackup []byte
	if e = db.QueryRowContext(ctx, "SELECT source_snapshot FROM farm_storage_migrations WHERE farm_id=$1", before.FarmID).Scan(&finalBackup); e != nil || !bytes.Equal(finalBackup, source) {
		t.Fatal("archived bytes changed", e)
	}
	if _, e = db.ExecContext(ctx, "UPDATE farm_storage_migrations SET source_snapshot=source_snapshot WHERE farm_id=$1", before.FarmID); e == nil {
		t.Fatal("immutable backup allowed update")
	}
	if _, e = db.ExecContext(ctx, "DELETE FROM economy_ledger WHERE farm_id=$1", before.FarmID); e == nil {
		t.Fatal("immutable ledger allowed delete")
	}
	// Synthetic corruption: a missing V2 aux row is not repaired from the
	// obsolete archived bytes. Both opt-in and plain repository fail closed.
	projectionExec(t, ctx, db, "DELETE FROM farm_projections WHERE farm_id=$1", before.FarmID)
	if _, e = p.GetFarm(ctx, before.OwnerID, before.FarmID); !errors.Is(e, ErrUnavailable) {
		t.Fatal("projection corruption fell back", e)
	}
	if _, e = plain.GetFarm(ctx, before.OwnerID, before.FarmID); !errors.Is(e, ErrUnavailable) {
		t.Fatal("plain fallback", e)
	}
}
