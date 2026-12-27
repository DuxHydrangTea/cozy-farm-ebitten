package save

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestMaiOldReaderRetainsV10Bytes(t *testing.T) {
	dir := os.Getenv("MAI_REALTIME_V10_OUTPUT")
	if dir == "" {
		t.Skip("isolated V10 copies only")
	}
	paths, e := filepath.Glob(filepath.Join(dir, "*.json"))
	if e != nil || len(paths) < 1 {
		t.Fatal("no candidate copies", e)
	}
	oldBackup, e := os.ReadFile(filepath.Join(os.Getenv("MAI_REALTIME_FIXTURES"), "legacy-v1-pre-farm-economy.json"))
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range paths {
		t.Run(filepath.Base(p), func(t *testing.T) {
			raw, e := os.ReadFile(p)
			if e != nil {
				t.Fatal(e)
			}
			slot := filepath.Join(t.TempDir(), "farm.json")
			if e = os.WriteFile(slot, raw, 0600); e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(slot+riverLegacySuffix, oldBackup, 0600); e != nil {
				t.Fatal(e)
			}
			if a, _, e := OpenRiverObserved(slot); a != nil || e == nil {
				t.Fatal("old native opened V10", e)
			}
			mem := &memoryRiverRecord{primary: bytes.Clone(raw), legacy: bytes.Clone(oldBackup)}
			if a, _, e := OpenRiverRecord(mem); a != nil || e == nil {
				t.Fatal("old browser opened V10", e)
			}
			if !bytes.Equal(raw, penSaveFileBytes(t, slot)) || !bytes.Equal(oldBackup, penSaveFileBytes(t, slot+riverLegacySuffix)) || !bytes.Equal(mem.primary, raw) || !bytes.Equal(mem.legacy, oldBackup) {
				t.Fatal("old read changed bytes")
			}
		})
	}
}
