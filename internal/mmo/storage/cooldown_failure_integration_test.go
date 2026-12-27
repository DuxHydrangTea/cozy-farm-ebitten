package storage

import (
	"testing"
	"time"
)

func TestPostgresIntegrationCooldownDatabaseReceiptFailure(t *testing.T) {
	ctx, db, _ := postgresIntegrationDB(t)
	p := New(db)
	if err := p.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Minute)
	initial := integrationSnapshot(integrationOwner, integrationFarm, now, []byte(`{"version":12,"coins":100}`))
	if err := p.CreateAccountAndFarm(ctx, integrationAccount(initial.OwnerID, "cooldown_db_fail", now), initial); err != nil {
		t.Fatal(err)
	}
	id := integrationID(401)
	hash := integrationHash("database failure")
	clock := &integrationCadenceClock{}
	clock.Set(now)
	mutate := func(s Snapshot) (Snapshot, []byte, error) {
		s.Data = []byte(`{"version":12,"coins":200}`)
		return s, []byte(`{"ok":true}`), nil
	}
	policy := CooldownPolicy{Now: clock.Now, Recovery: MaxActionRecovery}

	// A receipt insert failure happens AFTER the UPDATE. The transaction
	// must roll back the snapshot, revision and cadence deadline together.
	// Only the test's random isolated schema receives this trigger.
	if _, err := db.ExecContext(ctx, `
CREATE FUNCTION qa_fail_cooldown_receipt() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'synthetic receipt failure'; END; $$;
CREATE TRIGGER qa_fail_cooldown_receipt BEFORE INSERT ON farm_command_receipts
FOR EACH ROW EXECUTE FUNCTION qa_fail_cooldown_receipt();
`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, id, 0, hash, policy, mutate); err == nil {
		t.Fatal("trigger allowed commit")
	}
	requireIntegrationSnapshot(t, ctx, p, initial.OwnerID, initial.FarmID, initial)
	requireCadenceDeadline(t, ctx, p, initial.OwnerID, initial.FarmID, time.Time{})
	cadenceReceiptCount(t, ctx, p, initial.FarmID, 0)
	if _, err := db.ExecContext(ctx, "DROP TRIGGER qa_fail_cooldown_receipt ON farm_command_receipts; DROP FUNCTION qa_fail_cooldown_receipt()"); err != nil {
		t.Fatal(err)
	}
	r, err := p.ApplyWithCooldown(ctx, initial.OwnerID, initial.FarmID, id, 0, hash, policy, mutate)
	if err != nil || r.Replayed || r.Revision != 1 {
		t.Fatal("retry after DB rollback", r, err)
	}
	requireCadenceDeadline(t, ctx, p, initial.OwnerID, initial.FarmID, now.Add(MaxActionRecovery))
	cadenceReceiptCount(t, ctx, p, initial.FarmID, 1)
}
