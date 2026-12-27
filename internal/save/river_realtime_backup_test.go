package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world/river"
)

func realtimeMigrationFixture(t *testing.T, s *river.State) *river.State {
	t.Helper()
	next, err := s.StageRealtimeMigration(time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC), realtime.Vietnam, river.DefaultRealtimeProductionRules())
	if err != nil || next == nil || next.Version != preRealtimeVersion {
		t.Fatalf("stage V10: %v", err)
	}
	return next
}
func rawRealtimeLegacy(t *testing.T, oldEconomy bool) []byte {
	t.Helper()
	s := river.New()
	if oldEconomy {
		s.Economy = nil
	}
	raw, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return append(raw, '\n', ' ')
}
func writeRT(t *testing.T, p string, b []byte) {
	t.Helper()
	if err := os.WriteFile(p, b, 0600); err != nil {
		t.Fatal(err)
	}
}
func assertRTBytes(t *testing.T, p string, want []byte) {
	t.Helper()
	actual, err := os.ReadFile(p)
	if err != nil || !bytes.Equal(actual, want) {
		t.Fatalf("%s byte mismatch: %v", filepath.Base(p), err)
	}
}

func TestRiverRealtimeNativeBackupCAS(t *testing.T) {
	p := filepath.Join(t.TempDir(), "farm.json")
	raw := rawRealtimeLegacy(t, true)
	writeRT(t, p, raw)
	first, rev, err := OpenRiverObserved(p)
	if err != nil {
		t.Fatal(err)
	}
	stale, oldRev, err := OpenRiverObserved(p)
	if err != nil {
		t.Fatal(err)
	}
	next := realtimeMigrationFixture(t, first)
	other := realtimeMigrationFixture(t, stale)
	// Simulated interrupted publish: the exact archive already exists.
	writeRT(t, p+riverRealtimeSuffix, raw)
	if err = SaveRiverObserved(p, next, &rev); err != nil {
		t.Fatal(err)
	}
	assertRTBytes(t, p+riverRealtimeSuffix, raw)
	assertRTBytes(t, p+riverLegacySuffix, raw)
	if err = SaveRiverObserved(p, other, &oldRev); !errors.Is(err, ErrRiverSaveConflict) {
		t.Fatal("stale", err)
	}
	next.Coins++
	if err = SaveRiverObserved(p, next, &rev); err != nil {
		t.Fatal(err)
	}
	assertRTBytes(t, p+riverRealtimeSuffix, raw)
	assertRTBytes(t, p+riverLegacySuffix, raw)
	if got, _, err := OpenRiverObserved(p); err != nil || got.Version != preRealtimeVersion || got.Coins != next.Coins {
		t.Fatal("reopen", err)
	}
	if err = os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(p + riverLegacySuffix); err != nil {
		t.Fatal(err)
	}
	if s, _, err := OpenRiverObserved(p); s != nil || !errors.Is(err, ErrProtected) {
		t.Fatal("orphan realtime archive", err)
	}
	if err = SaveRiver(p, river.New()); !errors.Is(err, ErrProtected) {
		t.Fatal("orphan overwrite", err)
	}
}

func TestRiverRealtimeNativeRejectDifferentBackup(t *testing.T) {
	for _, other := range [][]byte{[]byte("{"), rawRealtimeLegacy(t, false)} {
		p := filepath.Join(t.TempDir(), "farm.json")
		raw := rawRealtimeLegacy(t, true)
		writeRT(t, p, raw)
		s, rev, err := OpenRiverObserved(p)
		if err != nil {
			t.Fatal(err)
		}
		next := realtimeMigrationFixture(t, s)
		old := rev
		writeRT(t, p+riverRealtimeSuffix, other)
		if err = SaveRiverObserved(p, next, &rev); !errors.Is(err, ErrProtected) || rev != old {
			t.Fatal("different backup accepted", err)
		}
		assertRTBytes(t, p, raw)
		assertRTBytes(t, p+riverRealtimeSuffix, other)
		if _, err = os.Stat(p + riverLegacySuffix); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("unexpected legacy backup", err)
		}
	}
}

type memoryRealtimeRecord struct {
	memoryRiverRecord
	realtime []byte
}

func (m *memoryRealtimeRecord) ReadRealtime() ([]byte, []byte, []byte, error) {
	a, b, e := m.Read()
	return a, b, bytes.Clone(m.realtime), e
}
func (m *memoryRealtimeRecord) CompareAndSwapRealtime(observed, next, legacy, realtime []byte) error {
	if m.writeErr != nil {
		return m.writeErr
	}
	if (observed == nil) != (m.primary == nil) || !bytes.Equal(observed, m.primary) {
		return ErrRiverSaveConflict
	}
	if realtime != nil && (!bytes.Equal(realtime, observed) || (m.realtime != nil && !bytes.Equal(realtime, m.realtime))) {
		return ErrProtected
	}
	if err := m.CompareAndSwap(observed, next, legacy); err != nil {
		return err
	}
	if m.realtime == nil {
		m.realtime = bytes.Clone(realtime)
	}
	return nil
}
func TestRiverRealtimeBrowserBackupCAS(t *testing.T) {
	raw := rawRealtimeLegacy(t, true)
	store := &memoryRealtimeRecord{memoryRiverRecord: memoryRiverRecord{primary: raw}}
	a, write, err := OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	b, stale, err := OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	next := realtimeMigrationFixture(t, a)
	other := realtimeMigrationFixture(t, b)
	store.writeErr = errors.New("quota")
	if err = write(next); !errors.Is(err, store.writeErr) || !bytes.Equal(store.primary, raw) || store.legacy != nil || store.realtime != nil {
		t.Fatal("failed atomic write", err)
	}
	store.writeErr = nil
	// Retry with exact existing archive, no replacement.
	store.realtime = bytes.Clone(raw)
	if err = write(next); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(store.realtime, raw) || !bytes.Equal(store.legacy, raw) {
		t.Fatal("archives wrong")
	}
	if err = stale(other); !errors.Is(err, ErrRiverSaveConflict) {
		t.Fatal("stale", err)
	}
	next.Coins++
	if err = write(next); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(store.realtime, raw) || !bytes.Equal(store.legacy, raw) {
		t.Fatal("archives overwritten")
	}
	if got, _, err := OpenRiverRecord(store); err != nil || got.Coins != next.Coins || got.Version != preRealtimeVersion {
		t.Fatal("reopen", err)
	}
	store.primary = nil
	store.legacy = nil
	if s, fn, err := OpenRiverRecord(store); s != nil || fn != nil || !errors.Is(err, ErrProtected) {
		t.Fatal("orphan archive", err)
	}
}

func TestRiverRealtimeBrowserBackupProtection(t *testing.T) {
	raw := rawRealtimeLegacy(t, false)
	for _, arch := range [][]byte{[]byte("{"), rawRealtimeLegacy(t, true)} {
		store := &memoryRealtimeRecord{memoryRiverRecord: memoryRiverRecord{primary: raw}, realtime: arch}
		s, write, err := OpenRiverRecord(store)
		if err != nil {
			t.Fatal(err)
		}
		if err = write(realtimeMigrationFixture(t, s)); !errors.Is(err, ErrProtected) || !bytes.Equal(raw, store.primary) || !bytes.Equal(arch, store.realtime) {
			t.Fatal("different archive", err)
		}
	}
	// Racing archive change while primary bytes stay the same: extended
	// backend itself is responsible for rejecting the atomic transaction.
	store := &memoryRealtimeRecord{memoryRiverRecord: memoryRiverRecord{primary: raw}}
	s, write, err := OpenRiverRecord(store)
	if err != nil {
		t.Fatal(err)
	}
	store.realtime = []byte("changed")
	if err = write(realtimeMigrationFixture(t, s)); !errors.Is(err, ErrProtected) || !bytes.Equal(raw, store.primary) {
		t.Fatal("racing archive", err)
	}
	old := &memoryRiverRecord{primary: raw}
	s, write, err = OpenRiverRecord(old)
	if err != nil {
		t.Fatal(err)
	}
	if err = write(realtimeMigrationFixture(t, s)); !errors.Is(err, ErrProtected) || !bytes.Equal(raw, old.primary) || old.legacy != nil {
		t.Fatal("unsupported legacy backend", err)
	}
}
