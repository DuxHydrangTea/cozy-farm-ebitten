// Package seed is an operator-only importer for disposable development farms.
// It is not connected to any game HTTP endpoint. The source is read-only,
// checksum verified, validated through the actual River save migrations, and
// independently archived before the first database transaction.
package seed

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

const manifestLimit = 64 << 10

var ErrManifest = errors.New("invalid seed manifest")
var ErrSourceChecksum = errors.New("seed source checksum mismatch")
var ErrSeedBackup = errors.New("seed backup conflict")

// Exactly six manifest fields; no password, token, database DSN or raw data.
type Manifest struct {
	Username       string `json:"username"`
	FarmName       string `json:"farm_name"`
	SavePath       string `json:"save_path"`
	ExpectedSHA256 string `json:"expected_sha256"`
	SourceVersion  int    `json:"source_version"`
	ImportID       string `json:"import_id"`
}

type Stats struct {
	Username                                              string `json:"username"`
	FarmName                                              string `json:"farm_name"`
	ImportID                                              string `json:"import_id"`
	SourceVersion, SchemaVersion                          int
	SourceSHA256, SnapshotSHA256                          string
	LastSimulatedAt                                       time.Time
	Fields, Planted, Objects, Animals, Hives, Coins, Wood int
	BagSlots, WarehouseSlots                              int
	BuildStock                                            int64
}
type Plan struct {
	Manifest   Manifest
	Stats      Stats
	Snapshot   storage.Snapshot
	source     []byte
	sourceHash [32]byte
}

func validSimple(v string, min, max int) bool {
	if len(v) < min || len(v) > max {
		return false
	}
	for _, c := range v {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}
func validFarmName(v string) bool {
	if len(v) == 0 || len(v) > 128 || !utf8.ValidString(v) || strings.TrimSpace(v) != v {
		return false
	}
	for _, c := range v {
		if unicode.IsControl(c) {
			return false
		}
	}
	return true
}
func (m Manifest) validate() error {
	b, e := hex.DecodeString(m.ExpectedSHA256)
	if _, err := auth.NormalizeUsername(m.Username); err != nil {
		return ErrManifest
	}
	if !validFarmName(m.FarmName) || m.SavePath == "" || strings.ContainsRune(m.SavePath, 0) || e != nil || len(b) != 32 || m.SourceVersion < 1 || m.SourceVersion > r.UnitEconomySaveVersion || !validSimple(m.ImportID, 1, 128) {
		return ErrManifest
	}
	return nil
}
func readBounded(path string, limit int64) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > limit {
		return nil, ErrManifest
	}
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil {
		return nil, e
	}
	if len(b) == 0 || int64(len(b)) > limit {
		return nil, ErrManifest
	}
	return b, nil
}
func LoadManifest(path string) (Manifest, error) {
	var m Manifest
	b, e := readBounded(path, manifestLimit)
	if e != nil {
		return m, e
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if e = dec.Decode(&m); e != nil {
		return Manifest{}, ErrManifest
	}
	var extra any
	if e = dec.Decode(&extra); e != io.EOF {
		return Manifest{}, ErrManifest
	}
	if e = m.validate(); e != nil {
		return Manifest{}, e
	}
	if !filepath.IsAbs(m.SavePath) {
		m.SavePath = filepath.Join(filepath.Dir(path), m.SavePath)
	}
	return m, nil
}

// Deterministic UUIDs derive exclusively from the normalized QA username;
// repeated import IDs cannot accidentally manufacture additional accounts.
// This is not authentication or a secret.
func seedUUID(domain, name string) string {
	h := sha256.Sum256([]byte("cozyfarm/mmo/seed/" + domain + "/" + name))
	b := h[:16]
	b[6] = (b[6] & 0x0f) | 0x80
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Prepare is the dry-run. A private temporary copy guarantees the bytes
// validated by OpenRiver are exactly the bytes hashed above, not a file
// changed between checking the manifest and opening the source.
func Prepare(ctx context.Context, m Manifest, now time.Time) (*Plan, error) {
	if e := m.validate(); e != nil {
		return nil, e
	}
	if ctx == nil || now.IsZero() {
		return nil, ErrManifest
	}
	raw, e := readBounded(m.SavePath, storage.SnapshotLimit)
	if e != nil {
		return nil, e
	}
	digest := sha256.Sum256(raw)
	expected, _ := hex.DecodeString(m.ExpectedSHA256)
	if !bytes.Equal(digest[:], expected) {
		return nil, ErrSourceChecksum
	}
	var version struct{ Version int }
	if e = json.Unmarshal(raw, &version); e != nil || version.Version != m.SourceVersion {
		return nil, ErrManifest
	}
	dir, e := os.MkdirTemp("", "cozyfarm-seed-")
	if e != nil {
		return nil, e
	}
	defer os.RemoveAll(dir)
	copyPath := filepath.Join(dir, "source.json")
	if e = os.WriteFile(copyPath, raw, 0600); e != nil {
		return nil, e
	}
	st, e := save.OpenRiver(copyPath)
	if e != nil {
		return nil, fmt.Errorf("source save validation: %w", e)
	}
	if st.Version < r.RealtimeSaveVersion {
		st, e = st.StageRealtimeMigration(now.UTC(), realtime.Vietnam, r.DefaultRealtimeProductionRules())
		if e != nil {
			return nil, fmt.Errorf("real-time migration: %w", e)
		}
	}
	// Existing realtime V10/V11 snapshots use their stored clock and
	// offline rules. Reconcile in bounded stages before version changes.
	// A V12 source is not aged or changed by the importer; server catch-up
	// on the first normal command will handle the saved UTC cursor.
	if version.Version >= r.RealtimeSaveVersion && st.Version < r.UnitEconomySaveVersion {
		for {
			if e = ctx.Err(); e != nil {
				return nil, e
			}
			chunk, ce := st.Realtime.Plan(now.UTC(), 720)
			if ce != nil {
				return nil, ce
			}
			if chunk.Before == chunk.After {
				break
			}
			st, e = st.StageRealtimeChunk(chunk)
			if e != nil {
				return nil, e
			}
			if chunk.RemainingMinutes == 0 {
				break
			}
		}
	}
	if st.Version < r.LivestockSaveVersion {
		st, e = st.StageLivestockMigration()
		if e != nil {
			return nil, fmt.Errorf("livestock migration: %w", e)
		}
	}
	if st.Version < r.UnitEconomySaveVersion {
		st, e = st.StageUnitEconomyMigration()
		if e != nil {
			return nil, fmt.Errorf("unit migration: %w", e)
		}
	}
	if !st.UnitEconomyActive() || st.Realtime == nil || st.Realtime.AppliedUnix > now.Unix() {
		return nil, ErrManifest
	}
	if e = st.Validate(); e != nil {
		return nil, e
	}
	data, e := json.Marshal(st)
	if e != nil || len(data) > storage.SnapshotLimit {
		return nil, ErrManifest
	}
	snapHash := sha256.Sum256(data)
	norm, _ := auth.NormalizeUsername(m.Username)
	snapshot := storage.Snapshot{FarmID: seedUUID("farm", norm), OwnerID: seedUUID("account", norm), SchemaVersion: st.Version, Revision: 0, LastSimulatedAt: time.Unix(st.Realtime.AppliedUnix, 0).UTC(), Data: data}
	stats := Stats{Username: m.Username, FarmName: m.FarmName, ImportID: m.ImportID, SourceVersion: version.Version, SchemaVersion: st.Version, SourceSHA256: hex.EncodeToString(digest[:]), SnapshotSHA256: hex.EncodeToString(snapHash[:]), LastSimulatedAt: snapshot.LastSimulatedAt, Fields: len(st.Fields), Objects: len(st.Objects), Coins: st.Coins, Wood: st.Wood, BagSlots: st.UsedBagSlots()}
	if st.Warehouse != nil {
		stats.WarehouseSlots = st.UsedItemSlots(st.Warehouse.Goods)
	}
	for _, pl := range st.Fields {
		if pl.Planted {
			stats.Planted++
		}
	}
	for _, o := range st.Objects {
		stats.Animals += len(o.Herd)
		if o.Hive != nil {
			stats.Hives++
		}
	}
	for _, n := range st.Stock {
		if n < 0 || int64(n) > math.MaxInt64-stats.BuildStock {
			return nil, ErrManifest
		}
		stats.BuildStock += int64(n)
	}
	return &Plan{Manifest: m, Stats: stats, Snapshot: snapshot, source: raw, sourceHash: digest}, nil
}

// BackupSource is exclusive-create and verifies already-existing bytes. It
// never replaces either the immutable backup or the original save. A failed
// or conflicting backup stops before any DB import.
func (p *Plan) BackupSource(dir string) error {
	if p == nil || len(p.source) == 0 || dir == "" || !validSimple(p.Manifest.ImportID, 1, 128) {
		return ErrManifest
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	dest := filepath.Join(dir, p.Manifest.ImportID+".source.json")
	f, e := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(e, os.ErrExist) {
		st, x := os.Lstat(dest)
		if x != nil || !st.Mode().IsRegular() {
			return ErrSeedBackup
		}
		existing, x := readBounded(dest, storage.SnapshotLimit)
		if x != nil || !bytes.Equal(existing, p.source) {
			return ErrSeedBackup
		}
		return nil
	}
	if e != nil {
		return e
	}
	n, e := f.Write(p.source)
	if e == nil && n != len(p.source) {
		e = io.ErrShortWrite
	}
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		_ = os.Remove(dest)
	}
	return e
}

// Import is intentionally a private operator API. No password hashing
// duplication: the caller passes the encoded value produced by MMO auth.
func (p *Plan) Import(ctx context.Context, db *storage.Postgres, backupDir, passwordHash string, now time.Time) (storage.SeedImportReceipt, error) {
	if p == nil || db == nil || !strings.HasPrefix(passwordHash, "$argon2id$") || now.IsZero() {
		return storage.SeedImportReceipt{}, ErrManifest
	}
	norm, err := auth.NormalizeUsername(p.Manifest.Username)
	if err != nil || p.Snapshot.OwnerID != seedUUID("account", norm) || p.Snapshot.FarmID != seedUUID("farm", norm) ||
		p.Snapshot.Revision != 0 || p.Snapshot.SchemaVersion != p.Stats.SchemaVersion ||
		!p.Snapshot.LastSimulatedAt.Equal(p.Stats.LastSimulatedAt) || sha256.Sum256(p.source) != p.sourceHash {
		return storage.SeedImportReceipt{}, ErrManifest
	}
	snapshotHash := sha256.Sum256(p.Snapshot.Data)
	if hex.EncodeToString(snapshotHash[:]) != p.Stats.SnapshotSHA256 || p.Manifest.ImportID != p.Stats.ImportID ||
		p.Manifest.Username != p.Stats.Username || p.Manifest.FarmName != p.Stats.FarmName || p.Manifest.SourceVersion != p.Stats.SourceVersion ||
		!strings.EqualFold(p.Manifest.ExpectedSHA256, hex.EncodeToString(p.sourceHash[:])) {
		return storage.SeedImportReceipt{}, ErrManifest
	}
	if e := p.BackupSource(backupDir); e != nil {
		return storage.SeedImportReceipt{}, e
	}
	a := storage.Account{ID: p.Snapshot.OwnerID, Username: p.Manifest.Username, UsernameNorm: norm, PasswordHash: passwordHash, CreatedAt: now.UTC()}
	return db.ImportSeed(ctx, p.Manifest.ImportID, p.Manifest.FarmName, p.Manifest.SourceVersion, p.sourceHash, a, p.Snapshot)
}
