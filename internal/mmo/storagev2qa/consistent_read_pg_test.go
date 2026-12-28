package storagev2qa

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// This is a deterministic PostgreSQL isolation witness, NOT the V2 adapter
// test. It establishes why a multi-table read needs one snapshot; when the
// adapter exists the same interleavings must be applied at its query boundaries.
func TestPostgresMultiTableReadIsolationWitness(t *testing.T) {
	dsn := os.Getenv("COZY_STORAGE_V2_QA_DSN")
	if dsn == "" {
		t.Skip("set COZY_STORAGE_V2_QA_DSN to local disposable cozyfarm_*_dev DB")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid QA DSN")
	}
	ip := net.ParseIP(cfg.Host)
	if ip == nil || !ip.IsLoopback() || len(cfg.Fallbacks) != 0 ||
		!strings.HasPrefix(cfg.Database, "cozyfarm_") || !strings.HasSuffix(cfg.Database, "_dev") {
		t.Fatal("refusing non-disposable or non-loopback QA DB")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	writer, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal("cannot connect writer")
	}
	defer writer.Close(context.Background())
	reader, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal("cannot connect reader")
	}
	defer reader.Close(context.Background())
	var suffix [12]byte
	if _, err = rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	schema := pgx.Identifier{"cozy_s5_" + hex.EncodeToString(suffix[:])}.Sanitize()
	exec := func(t *testing.T, q string, args ...any) {
		t.Helper()
		if _, e := writer.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec(t, "CREATE SCHEMA "+schema)
	defer func() {
		c, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, e := writer.Exec(c, "DROP SCHEMA "+schema+" CASCADE"); e != nil {
			t.Error("cleanup owned schema", e)
		}
	}()
	// All identifiers are fixed or generated hex. No user data or public schema.
	farm, chunk, bag, ledger, receipt := schema+".farm", schema+".chunk", schema+".bag", schema+".ledger", schema+".receipt"
	exec(t, "CREATE TABLE "+farm+" (id int PRIMARY KEY, revision int NOT NULL, layout int NOT NULL)")
	exec(t, "CREATE TABLE "+chunk+" (id int PRIMARY KEY, ripe bool NOT NULL)")
	exec(t, "CREATE TABLE "+bag+" (id int PRIMARY KEY, wheat int NOT NULL CHECK(wheat>=0))")
	exec(t, "CREATE TABLE "+ledger+" (id int PRIMARY KEY, delta int NOT NULL)")
	exec(t, "CREATE TABLE "+receipt+" (id int PRIMARY KEY, revision int NOT NULL)")
	exec(t, "INSERT INTO "+farm+" VALUES (1,40,1)")
	exec(t, "INSERT INTO "+chunk+" VALUES (1,true)")
	exec(t, "INSERT INTO "+bag+" VALUES (1,0)")
	type view struct {
		rev, layout int
		ripe        bool
		wheat       int
		layoutAfter int
	}
	for _, iso := range []pgx.TxIsoLevel{pgx.ReadCommitted, pgx.RepeatableRead} {
		for _, first := range []string{"chunk", "bag"} {
			t.Run(string(iso)+"/"+first, func(t *testing.T) {
				exec(t, "UPDATE "+farm+" SET revision=40,layout=1 WHERE id=1")
				exec(t, "UPDATE "+chunk+" SET ripe=true WHERE id=1")
				exec(t, "UPDATE "+bag+" SET wheat=0 WHERE id=1")
				exec(t, "DELETE FROM "+ledger)
				exec(t, "DELETE FROM "+receipt)
				tx, e := reader.BeginTx(ctx, pgx.TxOptions{IsoLevel: iso, AccessMode: pgx.ReadOnly})
				if e != nil {
					t.Fatal(e)
				}
				defer tx.Rollback(context.Background())
				var v view
				scan := func(q string, dest ...any) {
					t.Helper()
					if e := tx.QueryRow(ctx, q).Scan(dest...); e != nil {
						t.Fatal(e)
					}
				}
				scan("SELECT revision,layout FROM "+farm+" WHERE id=1", &v.rev, &v.layout)
				if first == "chunk" {
					scan("SELECT ripe FROM "+chunk+" WHERE id=1", &v.ripe)
				} else {
					scan("SELECT wheat FROM "+bag+" WHERE id=1", &v.wheat)
				}
				// Barrier: reader's first statements completed before writer starts.
				// Writer commits all changes on a separate connection before second SELECT.
				wtx, e := writer.Begin(ctx)
				if e != nil {
					t.Fatal(e)
				}
				defer wtx.Rollback(context.Background())
				for _, q := range []string{
					"UPDATE " + chunk + " SET ripe=false WHERE id=1",
					"UPDATE " + bag + " SET wheat=100 WHERE id=1",
					"UPDATE " + farm + " SET revision=41,layout=2 WHERE id=1",
					"INSERT INTO " + ledger + " VALUES (1,100)",
					"INSERT INTO " + receipt + " VALUES (1,41)",
				} {
					if _, e = wtx.Exec(ctx, q); e != nil {
						t.Fatal(e)
					}
				}
				if e = wtx.Commit(ctx); e != nil {
					t.Fatal(e)
				}
				if first == "chunk" {
					scan("SELECT wheat FROM "+bag+" WHERE id=1", &v.wheat)
				} else {
					scan("SELECT ripe FROM "+chunk+" WHERE id=1", &v.ripe)
				}
				scan("SELECT layout FROM "+farm+" WHERE id=1", &v.layoutAfter)
				if e = tx.Commit(ctx); e != nil {
					t.Fatal(e)
				}
				// Read Committed is a negative control; catch the mixed tuple
				// in both orders and the generation switch in a single tx.
				want := view{40, 1, true, 0, 1}
				if iso == pgx.ReadCommitted {
					want.layoutAfter = 2
					if first == "chunk" {
						want.wheat = 100
					} else {
						want.ripe = false
					}
				}
				if v != want {
					t.Fatalf("interleaving not witnessed: got %+v want %+v", v, want)
				}
				var newRev, newLayout, newWheat, delta, recorded int
				var newRipe bool
				q := "SELECT f.revision,f.layout,c.ripe,b.wheat,l.delta,r.revision FROM " + farm + " f JOIN " + chunk + " c USING(id) JOIN " + bag + " b USING(id) JOIN " + ledger + " l USING(id) JOIN " + receipt + " r USING(id) WHERE f.id=1"
				if e = reader.QueryRow(ctx, q).Scan(&newRev, &newLayout, &newRipe, &newWheat, &delta, &recorded); e != nil {
					t.Fatal(e)
				}
				if newRev != 41 || newLayout != 2 || newRipe || newWheat != 100 || delta != 100 || recorded != 41 {
					t.Fatal("new coherent committed view invalid")
				}
				t.Logf("reader rev/layout=%d/%d→%d ripe=%t wheat=%d; fresh rev41/layout2 wheat100", v.rev, v.layout, v.layoutAfter, v.ripe, v.wheat)
			})
		}
	}
}
