package save

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// No test content override: verifies QA-generated V1–V9 fixture bytes using
// the exact default shipped content registry.  This reader remains isolated.
func TestMaiRealtimeBaselineReadDefaultRegistry(t *testing.T) {
	dir := os.Getenv("MAI_REALTIME_FIXTURES")
	if dir == "" {
		t.Skip("local fixtures only")
	}
	paths, e := filepath.Glob(filepath.Join(dir, "*.json"))
	if e != nil || len(paths) < 13 {
		t.Fatal(e, len(paths))
	}
	for _, p := range paths {
		t.Run(filepath.Base(p), func(t *testing.T) {
			before, e := os.ReadFile(p)
			if e != nil {
				t.Fatal(e)
			}
			native, _, e := OpenRiverObserved(p)
			if e != nil {
				t.Fatal(e)
			}
			m := &memoryRiverRecord{primary: bytes.Clone(before)}
			web, _, e := OpenRiverRecord(m)
			if e != nil {
				t.Fatal(e)
			}
			a, _ := json.Marshal(native)
			b, _ := json.Marshal(web)
			if !bytes.Equal(a, b) || !bytes.Equal(before, penSaveFileBytes(t, p)) || !bytes.Equal(before, m.primary) {
				t.Fatal("reader changed fixture")
			}
		})
	}
}
