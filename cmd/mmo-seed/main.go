// mmo-seed is an offline operator CLI, not a gameplay or HTTP endpoint.
// By default it performs a dry-run and never connects to a database.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/seed"
	"cozyfarm.local/golang/internal/mmo/storage"
	"github.com/jackc/pgx/v5"
)

func localHost(host string) bool {
	if host == "localhost" || strings.HasPrefix(host, "/") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
func devDSN(dsn, confirm string) error {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil || dsn == "" || confirm == "" || cfg.Database != confirm || !localHost(cfg.Host) || cfg.Database == "postgres" || cfg.Database == "template0" || cfg.Database == "template1" {
		return errors.New("apply requires local COZYFARM_MMO_DEV_DSN and matching --confirm-db with a dedicated dev database")
	}
	for _, fallback := range cfg.Fallbacks {
		if !localHost(fallback.Host) {
			return errors.New("remote or fallback DB host rejected")
		}
	}
	return nil
}
func readPassword(fromStdin bool) (string, error) {
	env := os.Getenv("COZYFARM_MMO_SEED_PASSWORD")
	if fromStdin {
		if env != "" {
			return "", errors.New("choose stdin or password environment, not both")
		}
		b, e := io.ReadAll(io.LimitReader(os.Stdin, 4097))
		if e != nil || len(b) > 4096 {
			return "", errors.New("password input too long")
		}
		env = strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	}
	if env == "" {
		return "", errors.New("password required via COZYFARM_MMO_SEED_PASSWORD or --password-stdin")
	}
	return env, nil
}
func run(args []string) error {
	f := flag.NewFlagSet("mmo-seed", flag.ContinueOnError)
	manifest := f.String("manifest", "", "local six-field manifest JSON")
	apply := f.Bool("apply", false, "create test account and farm in local dev DB")
	backup := f.String("backup-dir", "", "required private directory for exact source archive when applying")
	confirm := f.String("confirm-db", "", "exact dedicated local dev database name (required with --apply)")
	stdin := f.Bool("password-stdin", false, "read password from stdin instead of environment")
	at := f.String("at", "", "optional RFC3339 UTC migration time for reproducible dry-run (dev only)")
	if e := f.Parse(args); e != nil {
		return e
	}
	if *manifest == "" || f.NArg() != 0 {
		return errors.New("--manifest is required")
	}
	now := time.Now().UTC()
	if *at != "" {
		t, e := time.Parse(time.RFC3339, *at)
		if e != nil {
			return errors.New("invalid --at RFC3339 timestamp")
		}
		now = t.UTC()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	m, e := seed.LoadManifest(*manifest)
	if e != nil {
		return e
	}
	plan, e := seed.Prepare(ctx, m, now)
	if e != nil {
		return e
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if e = enc.Encode(plan.Stats); e != nil {
		return e
	}
	if !*apply {
		fmt.Println("DRY RUN PASS; no database connection, account or farm created.")
		return nil
	}
	if *backup == "" {
		return errors.New("--backup-dir required with --apply")
	}
	dsn := os.Getenv("COZYFARM_MMO_DEV_DSN")
	if e = devDSN(dsn, *confirm); e != nil {
		return e
	}
	pass, e := readPassword(*stdin)
	if e != nil {
		return e
	}
	encoded, e := auth.HashPassword(pass)
	pass = ""
	if e != nil {
		return errors.New("password rejected by MMO auth")
	}
	if e = plan.BackupSource(*backup); e != nil {
		return e
	}
	db, e := storage.Open(ctx, dsn)
	if e != nil {
		return e
	}
	defer db.Close()
	repo := storage.New(db)
	if e = repo.Migrate(ctx); e != nil {
		return e
	}
	receipt, e := plan.Import(ctx, repo, *backup, encoded, now)
	encoded = ""
	if e != nil {
		return e
	}
	// Only identifiers and hashes for the operator; no credentials or save bytes.
	return enc.Encode(map[string]any{"import_id": receipt.ImportID, "account_id": receipt.AccountID, "farm_id": receipt.FarmID, "replayed": receipt.Replayed,
		"source_sha256": fmt.Sprintf("%x", receipt.SourceSHA256), "snapshot_sha256": fmt.Sprintf("%x", receipt.SnapshotSHA256)})
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		// DB errors are mapped to safe sentinels, never print DSN or secret.
		fmt.Fprintln(os.Stderr, "mmo-seed:", e)
		os.Exit(1)
	}
}
