//go:build s1s2_integration

package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/domain/storagecodec"
	"cozyfarm.local/golang/internal/mmo/persistv2"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Real HTTP/TCP + repository + disposable PostgreSQL. Keep the same safety
// gate as the existing server PG integration tests: loopback test DB only,
// a randomly named owned schema, and no user data or external service.
func representationHTTPDB(t *testing.T) (context.Context, *sql.DB) {
	t.Helper()
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Skip("set COZYFARM_MMO_TEST_DSN to a disposable local database")
	}
	cfg, e := pgx.ParseConfig(dsn)
	hostOK := func(host string) bool { ip := net.ParseIP(host); return ip != nil && ip.IsLoopback() }
	if e != nil || !hostOK(cfg.Host) || !(cfg.Database == "cozyfarm_mmo_dev" || strings.HasSuffix(cfg.Database, "_test")) {
		t.Fatal("refusing non-local/non-dev integration DB")
	}
	for _, fb := range cfg.Fallbacks {
		if fb == nil || !hostOK(fb.Host) {
			t.Fatal("refusing non-local fallback")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	admin := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = admin.Close() })
	var nonce [12]byte
	if _, e = rand.Read(nonce[:]); e != nil {
		t.Fatal(e)
	}
	schema := "cozyfarm_rep_http_" + hex.EncodeToString(nonce[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, e = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); e != nil {
		t.Fatal("create isolated schema failed")
	}
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if _, e := admin.ExecContext(clean, "DROP SCHEMA "+quoted+" CASCADE"); e != nil {
			t.Error("cleanup owned schema failed")
		}
	})
	cfg = cfg.Copy()
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	cfg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(8)
	var active string
	if e = db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&active); e != nil || active != schema {
		t.Fatal("refusing writes outside owned schema")
	}
	return ctx, db
}

type representationHTTPReply struct {
	body  []byte
	token string
}

func representationHTTPCall(t *testing.T, ctx context.Context, client *http.Client, url, method, path, access, view string, body any, want ...int) representationHTTPReply {
	t.Helper()
	var raw []byte
	if body != nil {
		var e error
		raw, e = json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
	}
	req, e := http.NewRequestWithContext(ctx, method, url+path, bytes.NewReader(raw))
	if e != nil {
		t.Fatal(e)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	if view != "" {
		req.Header.Set(protocol.FarmViewHeader, view)
	}
	res, e := client.Do(req)
	if e != nil {
		t.Fatal("HTTP request failed:", e)
	}
	defer res.Body.Close()
	b, e := io.ReadAll(io.LimitReader(res.Body, protocol.MaxSnapshotBytes+4096))
	ok := false
	for _, status := range want {
		if res.StatusCode == status {
			ok = true
		}
	}
	if e != nil || !ok {
		t.Fatalf("%s %s status=%d want=%v body=%.250s err=%v", method, path, res.StatusCode, want, b, e)
	}
	return representationHTTPReply{body: b, token: res.Header.Get(protocol.FarmViewHeader)}
}
func (v representationHTTPReply) full(t *testing.T, owner protocol.AuthResponse, rev int64) protocol.FarmResponse {
	t.Helper()
	var f protocol.FarmResponse
	if e := json.Unmarshal(v.body, &f); e != nil || f.FarmID != owner.FarmID || f.SchemaVersion != domain.SchemaVersion || f.Revision != rev || len(f.Snapshot) == 0 || bytes.Equal(f.Snapshot, []byte("null")) || bytes.Contains(v.body, []byte(`"unchanged"`)) || !protocol.ValidFarmViewToken(v.token) {
		t.Fatalf("expected owned full view at rev %d: %.180s, err=%v", rev, v.body, e)
	}
	return f
}
func (v representationHTTPReply) unchanged(t *testing.T, owner protocol.AuthResponse, rev int64, view string, sim, now time.Time) {
	t.Helper()
	var f protocol.FarmUnchangedResponse
	if e := json.Unmarshal(v.body, &f); e != nil || !f.Unchanged || f.FarmID != owner.FarmID || f.SchemaVersion != domain.SchemaVersion || f.Revision != rev || !f.LastSimulatedAt.Equal(sim) || !f.ServerTime.Equal(now) || v.token != view || bytes.Contains(v.body, []byte(`"snapshot"`)) {
		t.Fatalf("expected unchanged view: %.220s err=%v", v.body, e)
	}
}

type representationVisible struct {
	Coins   int
	Economy struct{ Bag map[r.FarmItem]int } `json:"farmEconomy"`
}

func representationVisibleEconomy(t *testing.T, f protocol.FarmResponse) representationVisible {
	t.Helper()
	var v representationVisible
	if e := json.Unmarshal(f.Snapshot, &v); e != nil || v.Economy.Bag == nil {
		t.Fatal("missing public economy", e)
	}
	return v
}

type representationDurableAudit struct {
	revision         int64
	cursor           time.Time
	deadline         sql.NullTime
	receipts, ledger int
}

func representationAudit(t *testing.T, ctx context.Context, db *sql.DB, who protocol.AuthResponse) representationDurableAudit {
	t.Helper()
	var v representationDurableAudit
	e := db.QueryRowContext(ctx, `SELECT f.revision,f.last_simulated_at,f.next_action_not_before,
 (SELECT count(*) FROM farm_command_receipts q WHERE q.farm_id=f.farm_id),
 (SELECT count(*) FROM economy_ledger l WHERE l.farm_id=f.farm_id)
 FROM farms f WHERE f.farm_id=$1 AND f.owner_id=$2`, who.FarmID, who.Account.ID).Scan(&v.revision, &v.cursor, &v.deadline, &v.receipts, &v.ledger)
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func representationAuditEqual(t *testing.T, want, got representationDurableAudit) {
	t.Helper()
	if got.revision != want.revision || !got.cursor.Equal(want.cursor) || got.deadline.Valid != want.deadline.Valid || got.deadline.Valid && !got.deadline.Time.Equal(want.deadline.Time) || got.receipts != want.receipts || got.ledger != want.ledger {
		t.Fatalf("GET or failed validation changed durable anchor/receipt/ledger: before=%+v after=%+v", want, got)
	}
}
func representationSQLUpdate(t *testing.T, ctx context.Context, db *sql.DB, q string, args ...any) {
	t.Helper()
	res, e := db.ExecContext(ctx, q, args...)
	if e != nil {
		t.Fatal("owned synthetic row edit", e)
	}
	n, e := res.RowsAffected()
	if e != nil || n != 1 {
		t.Fatal("expected exactly one owned synthetic row edit", n, e)
	}
}
func representationNoDisclosure(t *testing.T, v representationHTTPReply, fp storage.FarmFingerprint) {
	t.Helper()
	digest := fp.Representation.Digest
	if v.token == base64.RawURLEncoding.EncodeToString(digest[:]) || bytes.Contains(v.body, []byte(hex.EncodeToString(digest[:]))) {
		t.Fatal("private representation digest exposed")
	}
}

func TestPostgresHTTPProjectedRepresentationConditional(t *testing.T) {
	for _, size := range []int{16, 32} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			ctx, db := representationHTTPDB(t)
			codec, e := storagecodec.NewHybrid(size, persistv2.EconomyCodec{}, persistv2.ValidateUniqueJSON)
			if e != nil {
				t.Fatal(e)
			}
			repo, e := storage.NewWithProjection(db, codec, func(s storage.Snapshot) error {
				_, e := domain.Decode(domain.Farm{SchemaVersion: s.SchemaVersion, LastSimulatedAt: s.LastSimulatedAt, Data: s.Data})
				return e
			})
			if e != nil {
				t.Fatal(e)
			}
			if e = repo.Migrate(ctx); e != nil {
				t.Fatal("migration", e)
			}
			clock := realtime.NewFakeClock(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC))
			h, e := NewIntegratedHandler(repo, clock, auth.ServiceOptions{})
			if e != nil {
				t.Fatal(e)
			}
			srv := httptest.NewServer(h)
			defer srv.Close()
			client := &http.Client{Timeout: 15 * time.Second}
			call := func(method, path, access, view string, body any, want ...int) representationHTTPReply {
				t.Helper()
				return representationHTTPCall(t, ctx, client, srv.URL, method, path, access, view, body, want...)
			}
			register := func(user string) protocol.AuthResponse {
				t.Helper()
				var a protocol.AuthResponse
				v := call("POST", protocol.RouteRegister, "", "", protocol.RegisterRequest{Username: user, Password: "qa-test-passphrase-only"}, 201)
				if e = json.Unmarshal(v.body, &a); e != nil || a.Account.ID == "" || a.FarmID == "" || len(a.AccessToken) != 43 {
					t.Fatal("synthetic registration", e)
				}
				return a
			}
			a, b := register("qa_repr_a"), register("qa_repr_b")
			// Pace normal GETs at 300 ms; no production rate limiter override.
			get := func(access, view string, want ...int) representationHTTPReply {
				t.Helper()
				v := call("GET", protocol.RouteFarm, access, view, nil, want...)
				time.Sleep(300 * time.Millisecond)
				return v
			}
			// Capture a genuine pre-cutover opaque view, then migrate both accounts
			// at revision 0 under the isolated operator API, before any mode lease.
			legacy := get(a.AccessToken, protocol.FarmViewInit, 200)
			legacyFull := legacy.full(t, a, 0)
			get(a.AccessToken, legacy.token, 200).unchanged(t, a, 0, legacy.token, legacyFull.LastSimulatedAt, clock.Now())
			for _, who := range []protocol.AuthResponse{a, b} {
				snap, e := repo.GetFarm(ctx, who.Account.ID, who.FarmID)
				if e != nil || snap.Revision != 0 || snap.Representation != (storage.RepresentationFingerprint{}) {
					t.Fatal("legacy registered anchor", e)
				}
				if cut, e := repo.MigrateFarmV2(ctx, who.Account.ID, who.FarmID, snap.Revision, sha256.Sum256(snap.Data)); e != nil || cut.Replayed || cut.ChunkSize != size {
					t.Fatal("operator cutover", e)
				}
			}
			beforeA, beforeB := representationAudit(t, ctx, db, a), representationAudit(t, ctx, db, b)
			if beforeA.revision != 0 || beforeB.revision != 0 || beforeA.receipts != 0 || beforeA.ledger != 0 || beforeB.receipts != 0 || beforeB.ledger != 0 {
				t.Fatal("migration invented command/economy writes")
			}
			// Same revision and canonical semantics, but distinct V1/V2 storage
			// representation. The old proof is not a V2 unchanged proof.
			migrated := get(a.AccessToken, legacy.token, 200)
			migratedFull := migrated.full(t, a, 0)
			if migrated.token == legacy.token || !persistv2.EqualJSON(migratedFull.Snapshot, legacyFull.Snapshot) {
				t.Fatal("same-revision layout transition proof/canonical mismatch")
			}
			initial := get(a.AccessToken, protocol.FarmViewInit, 200)
			full := initial.full(t, a, 0)
			initialEconomy := representationVisibleEconomy(t, full)
			fp, e := repo.GetOwnedFarmFingerprint(ctx, a.Account.ID, a.FarmID)
			if e != nil || !fp.Representation.Valid() {
				t.Fatal("projected representation proof", e)
			}
			representationNoDisclosure(t, initial, fp)
			clock.Advance(15 * time.Second)
			get(a.AccessToken, initial.token, 200).unchanged(t, a, 0, initial.token, full.LastSimulatedAt, clock.Now())
			// Out-of-band edits are deliberate witnesses in this unique test schema,
			// not gameplay actions or player saves. Change bytes at the same revision.
			representationSQLUpdate(t, ctx, db, "UPDATE player_wallets SET balance=balance+1 WHERE account_id=$1 AND currency_id=1", a.Account.ID)
			money := get(a.AccessToken, initial.token, 200)
			moneyFull := money.full(t, a, 0)
			moneyEconomy := representationVisibleEconomy(t, moneyFull)
			if money.token == initial.token || moneyEconomy.Coins != initialEconomy.Coins+1 {
				t.Fatal("same-revision wallet drift returned cached/wrong data")
			}
			fp2, e := repo.GetOwnedFarmFingerprint(ctx, a.Account.ID, a.FarmID)
			if e != nil || !fp2.Representation.Valid() || fp2.Representation == fp.Representation {
				t.Fatal("wallet fingerprint drift", e)
			}
			representationNoDisclosure(t, money, fp2)
			get(a.AccessToken, money.token, 200).unchanged(t, a, 0, money.token, full.LastSimulatedAt, clock.Now())
			seed := r.SeedItem(r.CropWheat)
			representationSQLUpdate(t, ctx, db, `UPDATE inventory_items i SET quantity=i.quantity+1 FROM inventory_containers c WHERE c.container_id=i.container_id AND c.account_id=$1 AND c.kind='bag' AND i.item_id=$2`, a.Account.ID, int(seed))
			item := get(a.AccessToken, money.token, 200)
			itemFull := item.full(t, a, 0)
			itemEconomy := representationVisibleEconomy(t, itemFull)
			if item.token == money.token || itemEconomy.Economy.Bag[seed] != moneyEconomy.Economy.Bag[seed]+1 || itemEconomy.Coins != moneyEconomy.Coins {
				t.Fatal("same-revision inventory drift returned cached/wrong data")
			}
			fp3, e := repo.GetOwnedFarmFingerprint(ctx, a.Account.ID, a.FarmID)
			if e != nil || !fp3.Representation.Valid() || fp3.Representation == fp2.Representation {
				t.Fatal("item fingerprint drift", e)
			}
			representationNoDisclosure(t, item, fp3)
			get(a.AccessToken, item.token, 200).unchanged(t, a, 0, item.token, full.LastSimulatedAt, clock.Now())
			// Invalid authoritative bytes are not eligible for old proof or archive
			// fallback. Restore the exact synthetic bytes after observing the error.
			var aux []byte
			if e = db.QueryRowContext(ctx, "SELECT aux FROM farm_projections WHERE farm_id=$1", a.FarmID).Scan(&aux); e != nil {
				t.Fatal(e)
			}
			representationSQLUpdate(t, ctx, db, "UPDATE farm_projections SET aux=$1 WHERE farm_id=$2", []byte("{"), a.FarmID)
			bad := get(a.AccessToken, item.token, 500, 503)
			if bad.token != "" || bytes.Contains(bad.body, []byte(`"snapshot"`)) || bytes.Contains(bad.body, []byte(`"unchanged"`)) {
				t.Fatal("unsafe proof or stale fallback on corrupt aux")
			}
			representationSQLUpdate(t, ctx, db, "UPDATE farm_projections SET aux=$1 WHERE farm_id=$2", aux, a.FarmID)
			recovered := get(a.AccessToken, protocol.FarmViewInit, 200)
			recoveredFull := recovered.full(t, a, 0)
			if !persistv2.EqualJSON(recoveredFull.Snapshot, itemFull.Snapshot) {
				t.Fatal("restored exact state differs")
			}
			get(a.AccessToken, recovered.token, 200).unchanged(t, a, 0, recovered.token, full.LastSimulatedAt, clock.Now())
			// Authenticated B with A's validator receives only B's owned full view;
			// unauthenticated/forged bearer may not obtain a view or header at all.
			other := get(b.AccessToken, recovered.token, 200)
			otherFull := other.full(t, b, 0)
			otherEconomy := representationVisibleEconomy(t, otherFull)
			if other.token == recovered.token || otherEconomy.Coins != initialEconomy.Coins || otherEconomy.Economy.Bag[seed] != initialEconomy.Economy.Bag[seed] || bytes.Contains(other.body, []byte(a.FarmID)) {
				t.Fatal("foreign view crossed owner boundary")
			}
			for _, access := range []string{"", strings.Repeat("Z", 43)} {
				denied := get(access, recovered.token, 401)
				if denied.token != "" || bytes.Contains(denied.body, []byte(`"snapshot"`)) || bytes.Contains(denied.body, []byte(a.FarmID)) {
					t.Fatal("unauthenticated view disclosed state")
				}
			}
			representationAuditEqual(t, beforeA, representationAudit(t, ctx, db, a))
			representationAuditEqual(t, beforeB, representationAudit(t, ctx, db, b))
			t.Logf("hybrid %d: same-revision layout/wallet/item changes force full; clean token unchanged; corruption fails closed; authorization and durable audit unchanged", size)
		})
	}
}
