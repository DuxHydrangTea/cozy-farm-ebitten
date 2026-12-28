//go:build storagev2_integrated

package storage

import (
	"net"
	"os"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/mmo/persistcatalog"
	"github.com/jackc/pgx/v5"
)

// Evaluate the actual installed PG CHECK predicate, not a regex over the DDL.
// This gate only uses a dedicated, isolated test schema.
func TestS3PostgresCatalogParity(t *testing.T) {
	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Skip("requires dedicated loopback PostgreSQL test database")
	}
	cfg, e := pgx.ParseConfig(dsn)
	loop := func(host string) bool { ip := net.ParseIP(host); return ip != nil && ip.IsLoopback() }
	if e != nil || !loop(cfg.Host) || !(strings.HasSuffix(cfg.Database, "_test") || cfg.Database == "cozyfarm_mmo_dev") {
		t.Fatal("refusing non-disposable PostgreSQL")
	}
	for _, f := range cfg.Fallbacks {
		if !loop(f.Host) {
			t.Fatal("refusing non-loopback fallback")
		}
	}
	ctx, db, _ := postgresIntegrationDB(t)
	if e := New(db).Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	for _, table := range []string{"inventory_items", "economy_ledger"} {
		t.Run(table, func(t *testing.T) {
			// The known schema-local CHECK constraint is PostgreSQL's own
			// parsed expression. The returned predicate has no client input.
			rows, e := db.QueryContext(ctx, `SELECT pg_get_expr(conbin,conrelid) FROM pg_constraint WHERE contype='c' AND conrelid=to_regclass($1) AND pg_get_expr(conbin,conrelid) LIKE '%item_id%' AND pg_get_expr(conbin,conrelid) LIKE '%27%'`, table)
			if e != nil {
				t.Fatal(e)
			}
			var exprs []string
			for rows.Next() {
				var x string
				if e = rows.Scan(&x); e != nil {
					rows.Close()
					t.Fatal(e)
				}
				exprs = append(exprs, x)
			}
			if e = rows.Err(); e != nil {
				rows.Close()
				t.Fatal(e)
			}
			rows.Close()
			if len(exprs) != 1 {
				t.Fatalf("expected one frozen V12 ID check, got %d", len(exprs))
			}
			rs, e := db.QueryContext(ctx, `SELECT item_id FROM generate_series(-100,300) AS ids(item_id) WHERE (`+exprs[0]+`) ORDER BY item_id`)
			if e != nil {
				t.Fatal(e)
			}
			defer rs.Close()
			got := map[int]bool{}
			for rs.Next() {
				var id int
				if e = rs.Scan(&id); e != nil {
					t.Fatal(e)
				}
				got[id] = true
			}
			if e = rs.Err(); e != nil {
				t.Fatal(e)
			}
			if len(got) != 75 {
				t.Fatal("SQL item count", len(got))
			}
			for id := -100; id <= 300; id++ {
				if got[id] != persistcatalog.ValidV12ItemID(id) {
					t.Fatal("SQL membership drift", id)
				}
			}
		})
	}
}
