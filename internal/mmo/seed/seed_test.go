package seed

import (
	"bytes"
	"context"
	r "cozyfarm.local/golang/internal/world/river"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func fixtureManifest(t *testing.T) (Manifest, string, []byte) {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "farm.json")
	s := r.New()
	b, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(src, b, 0600); e != nil {
		t.Fatal(e)
	}
	h := sha256.Sum256(b)
	m := Manifest{Username: "qa_seed", FarmName: "Test farm", SavePath: src, ExpectedSHA256: hex.EncodeToString(h[:]), SourceVersion: 1, ImportID: "qa-seed-001"}
	return m, src, b
}

func TestPrepareSourceReadOnlyBackupAndV12(t *testing.T) {
	m, src, raw := fixtureManifest(t)
	at := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	p, e := Prepare(context.Background(), m, at)
	if e != nil {
		t.Fatal(e)
	}
	if p.Stats.SchemaVersion != 12 || p.Snapshot.Revision != 0 || p.Stats.Coins != 10000 || p.Stats.Animals != 3 {
		t.Fatal(p.Stats)
	}
	if b, _ := os.ReadFile(src); !bytes.Equal(b, raw) {
		t.Fatal("source changed")
	}
	d := t.TempDir()
	if e = p.BackupSource(d); e != nil {
		t.Fatal(e)
	}
	if b, _ := os.ReadFile(filepath.Join(d, m.ImportID+".source.json")); !bytes.Equal(b, raw) {
		t.Fatal("backup mismatch")
	}
	if e = p.BackupSource(d); e != nil {
		t.Fatal("retry", e)
	}
	if e = os.WriteFile(filepath.Join(d, m.ImportID+".source.json"), []byte("conflict"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = p.BackupSource(d); !errors.Is(e, ErrSeedBackup) {
		t.Fatal("overwrote conflicting backup", e)
	}
	if b, _ := os.ReadFile(src); !bytes.Equal(b, raw) {
		t.Fatal("source changed")
	}
	second, e := Prepare(context.Background(), m, at)
	if e != nil || !bytes.Equal(p.Snapshot.Data, second.Snapshot.Data) || p.Snapshot.FarmID != second.Snapshot.FarmID {
		t.Fatal("deterministic dry-run", e)
	}
}

func TestManifestChecksumAndStrictFields(t *testing.T) {
	m, src, _ := fixtureManifest(t)
	at := time.Now().UTC()
	m.ExpectedSHA256 = "0000000000000000000000000000000000000000000000000000000000000000"
	if p, e := Prepare(context.Background(), m, at); p != nil || !errors.Is(e, ErrSourceChecksum) {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(src)
	h := sha256.Sum256(b)
	m.ExpectedSHA256 = hex.EncodeToString(h[:])
	m.SourceVersion = 9
	if p, e := Prepare(context.Background(), m, at); p != nil || !errors.Is(e, ErrManifest) {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "manifest.json")
	m.SourceVersion = 1
	raw, _ := json.Marshal(m)
	raw = append(raw[:len(raw)-1], []byte(`,"password":"secret"}`)...)
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := LoadManifest(path); !errors.Is(e, ErrManifest) {
		t.Fatal("unknown secret field accepted", e)
	}
}
