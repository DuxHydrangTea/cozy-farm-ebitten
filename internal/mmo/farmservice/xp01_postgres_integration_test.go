package farmservice

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Real V1 PostgreSQL: update of XP and inventory must commit or roll back
// together with immutable receipt. No DSN is printed or production DB used.
func TestXP01PostgresV1ReceiptRollbackAndIsolation(t *testing.T) {
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Skip("set COZYFARM_MMO_TEST_DSN to disposable PostgreSQL")
	}
	cfg, err := parseDisposablePGConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	admin := stdlib.OpenDB(*cfg)
	defer admin.Close()
	var nonce [12]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	schema := "cozyfarm_xp01_it_" + hex.EncodeToString(nonce[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal("create owned schema", err)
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
	db.SetMaxOpenConns(4)
	var scope string
	if err = db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&scope); err != nil || scope != schema {
		t.Fatal("refuse writes outside owned schema", err)
	}
	repo := storage.New(db)
	if err = repo.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	clock := realtime.NewFakeClock(start)
	svc, err := New(repo, clock)
	if err != nil {
		t.Fatal(err)
	}
	// A = actual V12-shaped legacy snapshot missing XP, B = valid current
	// snapshot with unrelated nonzero total and unchanged watering Level.
	for i, p := range [][3]string{{owner, farmID, "qa_xp01_a"}, {stranger, strangerFarm, "qa_xp01_b"}} {
		snap, err := svc.Starter(ctx, p[0], p[1])
		if err != nil {
			t.Fatal(err)
		}
		st, err := domain.Decode(fromSnapshot(snap))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			var fields map[string]json.RawMessage
			if err = json.Unmarshal(snap.Data, &fields); err != nil {
				t.Fatal(err)
			}
			delete(fields, "total_xp")
			snap.Data, err = json.Marshal(fields)
		} else {
			st.TotalXP = 246
			snap.Data, err = json.Marshal(st)
		}
		if err != nil {
			t.Fatal(err)
		}
		a := storage.Account{ID: p[0], Username: p[2], UsernameNorm: p[2], PasswordHash: "opaque-xp01-qa-hash", CreatedAt: start}
		if err = repo.CreateAccountAndFarm(ctx, a, snap); err != nil {
			t.Fatal(err)
		}
	}
	legacy, initial := stateAt(t, repo, owner, farmID)
	other, otherInitial := stateAt(t, repo, stranger, strangerFarm)
	if initial.TotalXP != 0 || otherInitial.TotalXP != 246 || bytes.Contains(legacy.Data, []byte(`"total_xp"`)) {
		t.Fatal("legacy zero/import isolation failed")
	}
	oldLevel := initial.Level
	// Only normal server-side commands are used to make the plot ready.
	for i, cmd := range []domain.Command{sow(), water()} {
		if rec, err := svc.Command(ctx, owner, farmID, []string{"xp-plant", "xp-water"}[i], int64(i), cmd); err != nil || rec.Revision != int64(i+1) {
			t.Fatal("non-awarding command", err)
		}
	}
	clock.Advance(299 * time.Minute)
	if _, err = svc.Command(ctx, owner, farmID, "xp-early", 2, harvest()); !errors.Is(err, domain.ErrInvalidAction) {
		t.Fatal("early harvest accepted", err)
	}
	clock.Advance(2 * time.Minute)
	ready, err := svc.ReadConditional(ctx, owner, farmID, "", 1)
	readyToken := svc.IssueProjectedView(ready)
	if err != nil || ready.Unchanged || readyToken == "" {
		t.Fatal("read/settle", err)
	}
	before, beforeState := stateAt(t, repo, owner, farmID)
	if beforeState.TotalXP != 0 || beforeState.Level != oldLevel || beforeState.BagQty(r.ProduceItem(r.CropWheat)) != 0 || ready.Snapshot.Revision != before.Revision {
		t.Fatal("sow/water/offline settle awarded XP")
	}
	// Verify no client authoring of XP, including a bogus action name or
	// amount smuggled into an otherwise legal command payload.
	for _, cmd := range []domain.Command{
		{Type: "award_xp", Payload: json.RawMessage(`{"amount":1000000000000}`)},
		{Type: "harvest", Payload: json.RawMessage(`{"row":59,"col":94,"total_xp":1000000000000}`)},
		{Type: "harvest", Payload: json.RawMessage(`{"row":59,"col":94,"quantity":999999}`)},
	} {
		if _, err := svc.Command(ctx, owner, farmID, "xp-forged", before.Revision, cmd); !errors.Is(err, domain.ErrInvalidAction) {
			t.Fatal("client authority accepted", err)
		}
	}
	if _, err = svc.Command(ctx, owner, farmID, "xp-stale", before.Revision-1, harvest()); !errors.Is(err, storage.ErrStaleRevision) {
		t.Fatal("stale expected revision accepted", err)
	}
	if _, err = svc.Command(ctx, stranger, farmID, "xp-other", before.Revision, harvest()); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("foreign command accepted", err)
	}

	// Inject a *real* PostgreSQL error at receipt insertion, after the
	// snapshot UPDATE. Trigger proves the updated row contains the XP,
	// then aborts the transaction. No fake Commit or manual save writes.
	_, err = db.ExecContext(ctx, `CREATE FUNCTION xp01_fail_receipt() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE awarded bigint;
BEGIN
 SELECT (convert_from(snapshot, 'UTF8')::jsonb->>'total_xp')::bigint INTO awarded
   FROM farms WHERE farm_id=NEW.farm_id;
 IF NEW.request_id = 'xp-harvest' THEN
   IF awarded IS DISTINCT FROM 9 THEN
     RAISE EXCEPTION 'XP01 candidate did not contain exact award';
   END IF;
   RAISE check_violation USING MESSAGE='XP01 injected receipt failure after award';
 END IF;
 RETURN NEW;
END $$`)
	if err != nil {
		t.Fatal("create owned failure function", err)
	}
	if _, err = db.ExecContext(ctx, "CREATE TRIGGER xp01_fail_receipt BEFORE INSERT ON farm_command_receipts FOR EACH ROW EXECUTE FUNCTION xp01_fail_receipt()"); err != nil {
		t.Fatal("create owned failure trigger", err)
	}
	if _, err = svc.Command(ctx, owner, farmID, "xp-harvest", before.Revision, harvest()); !errors.Is(err, storage.ErrInvalid) {
		t.Fatal("did not hit real rollback after exact XP update", err)
	}
	afterFail, failedState := stateAt(t, repo, owner, farmID)
	if afterFail.Revision != before.Revision || !bytes.Equal(afterFail.Data, before.Data) || failedState.TotalXP != 0 {
		t.Fatal("failed receipt persisted gameplay/XP")
	}
	var count int
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1 AND request_id='xp-harvest'", farmID).Scan(&count); err != nil || count != 0 {
		t.Fatal("failed transaction left receipt", count, err)
	}
	if _, err = db.ExecContext(ctx, "DROP TRIGGER xp01_fail_receipt ON farm_command_receipts"); err != nil {
		t.Fatal(err)
	}
	// Two independent service objects race the same immutable command.
	// Only one row-lock holder may apply it, the other must replay.
	svc2, err := New(repo, clock)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var receipts [2]storage.Receipt
	var errs [2]error
	for i, s := range []*Service{svc, svc2} {
		wg.Add(1)
		go func(i int, s *Service) {
			defer wg.Done()
			receipts[i], errs[i] = s.Command(ctx, owner, farmID, "xp-harvest", before.Revision, harvest())
		}(i, s)
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || receipts[0].Replayed == receipts[1].Replayed || !bytes.Equal(receipts[0].Response, receipts[1].Response) || receipts[0].Revision != before.Revision+1 || receipts[1].Revision != before.Revision+1 {
		t.Fatal("racing retry did not commit exactly once", errs)
	}
	committed, earned := stateAt(t, repo, owner, farmID)
	if earned.TotalXP != 9 || earned.BagQty(r.ProduceItem(r.CropWheat)) != 100 || earned.Level != oldLevel || committed.Revision != before.Revision+1 {
		t.Fatal("XP/produce/legacy Level transaction mismatch", earned.TotalXP)
	}
	updated, err := svc.ReadConditional(ctx, owner, farmID, readyToken, 1)
	updatedToken := svc.IssueProjectedView(updated)
	if err != nil || updated.Unchanged || updatedToken == "" || updatedToken == readyToken || !bytes.Equal(updated.Snapshot.Data, committed.Data) {
		t.Fatal("prior conditional view hid XP", err)
	}
	stable, err := svc.ReadConditional(ctx, owner, farmID, updatedToken, 1)
	if err != nil || !stable.Unchanged || stable.Snapshot.Revision != committed.Revision {
		t.Fatal("stable conditional view invalid", err)
	}
	if _, err = svc.Command(ctx, owner, farmID, "xp-new-double", committed.Revision, harvest()); !errors.Is(err, domain.ErrInvalidAction) {
		t.Fatal("new request ID double harvest", err)
	}
	if _, err = svc.Command(ctx, stranger, farmID, "xp-harvest", before.Revision, harvest()); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("cross-owner receipt replay", err)
	}
	foreign, afterOther := stateAt(t, repo, stranger, strangerFarm)
	if foreign.Revision != other.Revision || !bytes.Equal(foreign.Data, other.Data) || afterOther.TotalXP != 246 {
		t.Fatal("foreign farm changed")
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := stdlib.OpenDB(*cfg)
	defer reopened.Close()
	repo2 := storage.New(reopened)
	svc3, err := New(repo2, clock)
	if err != nil {
		t.Fatal(err)
	}
	// Reopen/reconnect through a new service and advance wall-clock/read.
	clock.Advance(time.Minute)
	synced, err := svc3.Read(ctx, owner, farmID)
	if err != nil || synced.Snapshot.Revision <= committed.Revision {
		t.Fatal("new observation did not settle", err)
	}
	persisted, state := stateAt(t, repo2, owner, farmID)
	if state.TotalXP != 9 || state.BagQty(r.ProduceItem(r.CropWheat)) != 100 {
		t.Fatal("reconnect/catchup lost or duplicated XP")
	}
	replay, err := svc3.CommandForSession(ctx, owner, farmID, "xp-new-session", "xp-harvest", before.Revision, harvest())
	if err != nil || !replay.Replayed || !bytes.Equal(replay.Response, receipts[0].Response) {
		t.Fatal("reopened receipt not immutable", err)
	}
	final, finalState := stateAt(t, repo2, owner, farmID)
	if final.Revision != persisted.Revision || !bytes.Equal(final.Data, persisted.Data) || finalState.TotalXP != 9 {
		t.Fatal("replay touched durable state")
	}
}
