package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/world/river"
)

func TestRiverPlayDiagnosticsReadExistingBackupWithoutRecovery(t *testing.T) {
	legacy := river.New()
	legacy.Coins = 17
	legacy.Economy = nil
	good, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	bad := []byte("{private-fixture-marker")
	for _, tt := range []struct {
		name                 string
		primary, backup      []byte
		reason, backupStatus string
	}{
		{"missing with usable backup", nil, good, "Thiếu tệp save chính", "bản sao trước nâng cấp đọc được"},
		{"broken with usable backup", bad, good, "save chính hỏng", "bản sao trước nâng cấp đọc được"},
		{"broken with invalid backup", bad, bad, "save chính hỏng", "Bản sao trước nâng cấp có nhưng không hợp lệ"},
		{"broken without backup", bad, nil, "save chính hỏng", "Không có bản sao trước nâng cấp"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "river-v1.json")
			backup := path + riverLegacySuffix
			for file, data := range map[string][]byte{path: tt.primary, backup: tt.backup} {
				if data != nil {
					if err := os.WriteFile(file, data, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			s, rev, err := OpenRiverForPlay(path)
			if err == nil || s != nil || rev != (RiverRevision{}) {
				t.Fatalf("protected slots must not create/open a farm: %v %v %v", s, rev, err)
			}
			msg := err.Error()
			if !strings.Contains(msg, tt.reason) || !strings.Contains(msg, tt.backupStatus) || !strings.Contains(msg, "--river-preview") || strings.Contains(msg, "private-fixture-marker") || strings.Contains(msg, dir) {
				t.Fatal("unexpected sanitized diagnosis", msg)
			}
			if tt.primary == nil && !errors.Is(err, ErrProtected) {
				t.Fatal("missing backed slot lost protection", err)
			}
			for file, want := range map[string][]byte{path: tt.primary, backup: tt.backup} {
				got, readErr := os.ReadFile(file)
				if want == nil {
					if !errors.Is(readErr, os.ErrNotExist) {
						t.Fatal("diagnostics created a file", file, readErr)
					}
				} else if readErr != nil || !bytes.Equal(got, want) {
					t.Fatal("diagnostics touched stored bytes", file, readErr)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, riverWriterName("river-v1.json"))); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("read-only diagnostic took a writer lease", err)
			}
		})
	}
}

func TestRiverPlayHealthyAndGenuinelyNewSlotsStillOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river-v1.json")
	s, rev, err := OpenRiverForPlay(path)
	if err != nil || s == nil || rev.exists {
		t.Fatal("first-run empty slot no longer opens", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("opening a fresh slot must not create a file", err)
	}
	s.Coins = 131
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	read, newRev, err := OpenRiverForPlay(path)
	if err != nil || read.Coins != 131 || newRev != rev {
		t.Fatal("healthy open changed meaning", err)
	}
	now, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(now, good) {
		t.Fatal("healthy read changed file", err)
	}
}

func TestRiverReadLimitOnlyAppliesToDiagnosticReads(t *testing.T) {
	dir := t.TempDir()
	raw := []byte("a test file longer than sixteen bytes")
	if err := os.WriteFile(filepath.Join(dir, "demo"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := readRiverAtLimited(root, "demo", 16); !errors.Is(err, errRiverBackupTooLarge) {
		t.Fatal("read-only diagnostic size guard failed", err)
	}
	if got, err := readRiverAt(root, "demo"); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("ordinary rooted read changed", err)
	}
}
