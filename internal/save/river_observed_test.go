package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"cozyfarm.local/golang/internal/world/river"
)

func TestRiverObservedSaveRejectsChangedOrMissingPrimary(t *testing.T) {
	for _, mode := range []string{"existing", "missing", "corrupt", "removed", "nonregular"} {
		t.Run(mode, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "river-slot", "river-v1.json")
			if mode != "missing" {
				s := river.New()
				s.Coins = 17
				if err := SaveRiver(p, s); err != nil {
					t.Fatal(err)
				}
			}
			a, ra, err := OpenRiverObserved(p)
			if err != nil {
				t.Fatal(err)
			}
			b, rb, err := OpenRiverObserved(p)
			if err != nil || ra != rb {
				t.Fatalf("two readers disagree: %v", err)
			}
			a.Coins = 34
			if err := SaveRiverObserved(p, a, &ra); err != nil {
				t.Fatal(err)
			}
			oldRead := rb
			written, err := os.ReadFile(p)
			if err != nil || len(written) <= maxBytes {
				t.Fatalf("fixture must exceed Classic limit: %d %v", len(written), err)
			}
			switch mode {
			case "corrupt":
				written = []byte("{\"partial\": ")
				if err := os.WriteFile(p, written, 0600); err != nil {
					t.Fatal(err)
				}
			case "removed", "nonregular":
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
				if mode == "nonregular" {
					if err := os.Mkdir(p, 0700); err != nil {
						t.Fatal(err)
					}
				}
			}
			b.Coins = 85
			if err := SaveRiverObserved(p, b, &rb); !errors.Is(err, ErrRiverSaveConflict) || rb != oldRead {
				t.Fatalf("stale writer changed its token or was not rejected: %v", err)
			}
			switch mode {
			case "removed":
				if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("recreated removed primary: %v", err)
				}
			case "nonregular":
				if info, err := os.Lstat(p); err != nil || !info.IsDir() {
					t.Fatalf("nonregular path changed: %v", err)
				}
			default:
				live, err := os.ReadFile(p)
				if err != nil || !bytes.Equal(live, written) {
					t.Fatalf("conflict rewrote primary: %v", err)
				}
			}
			if mode != "existing" && mode != "missing" {
				return
			}
			a.Coins = 46
			if err := SaveRiverObserved(p, a, &ra); err != nil {
				t.Fatal("same session couldn't save again", err)
			}
			got, _, err := OpenRiverObserved(p)
			if err != nil || got.Coins != 46 {
				t.Fatalf("active session lost later progress: %v", err)
			}
		})
	}
}

func TestRiverObservedSaveUsesLeaseAndExactPath(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "river-v1.json")
	s, rev, err := OpenRiverObserved(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path string
		rev  *RiverRevision
	}{
		{p, nil}, {p, &RiverRevision{}}, {filepath.Join(d, "other-river.json"), &rev},
	} {
		if err := SaveRiverObserved(c.path, s, c.rev); !errors.Is(err, ErrProtected) {
			t.Fatalf("accepted wrong token: %v", err)
		}
	}
	root, err := os.OpenRoot(d)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	release, err := acquireWriterNamed(root, riverWriterName(filepath.Base(p)))
	if err != nil {
		t.Fatal(err)
	}
	before := rev
	err = SaveRiverObserved(p, s, &rev)
	release()
	if !errors.Is(err, ErrBusy) || rev != before {
		t.Fatalf("did not respect held lease or changed token: %v", err)
	}
	if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("write while lease held: %v", err)
	}
	if err := SaveRiverObserved(p, s, &rev); err != nil {
		t.Fatal("lease was not usable after release", err)
	}
}

func TestRiverObservedSimultaneousWritersHaveOneWinner(t *testing.T) {
	p := filepath.Join(t.TempDir(), "river-v1.json")
	a, ra, err := OpenRiverObserved(p)
	if err != nil {
		t.Fatal(err)
	}
	b, rb, err := OpenRiverObserved(p)
	if err != nil {
		t.Fatal(err)
	}
	a.Coins, b.Coins = 21, 42
	writers := []struct {
		s   *river.State
		rev *RiverRevision
	}{{a, &ra}, {b, &rb}}
	start := make(chan struct{})
	var wg sync.WaitGroup
	var out [2]error
	for i, w := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			out[i] = SaveRiverObserved(p, w.s, w.rev)
		}()
	}
	close(start)
	wg.Wait()
	won := -1
	for i, err := range out {
		if err == nil {
			if won >= 0 {
				t.Fatal("both sessions won")
			}
			won = i
		} else if !errors.Is(err, ErrRiverSaveConflict) && !errors.Is(err, ErrBusy) {
			t.Fatalf("unexpected lease error: %v", err)
		}
	}
	if won < 0 {
		t.Fatalf("no winner: %v", out)
	}
	lose := writers[1-won]
	if err := SaveRiverObserved(p, lose.s, lose.rev); !errors.Is(err, ErrRiverSaveConflict) {
		t.Fatalf("loser can overwrite after the lease cleared: %v", err)
	}
	actual, _, err := OpenRiverObserved(p)
	if err != nil || actual.Coins != writers[won].s.Coins {
		t.Fatalf("winning save lost or damaged: %v", err)
	}
}

func TestRiverObservedLegacyBackupPrecedesUpgradeAndStaysImmutable(t *testing.T) {
	p := filepath.Join(t.TempDir(), "river-v1.json")
	initial := river.New()
	initial.Economy, initial.Coins = nil, 17
	raw, err := json.MarshalIndent(initial, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n', ' ')
	if err := os.WriteFile(p, raw, 0600); err != nil {
		t.Fatal(err)
	}
	a, ra, err := OpenRiverObserved(p)
	if err != nil || !a.LegacyEconomyLoaded {
		t.Fatalf("first legacy load: %v", err)
	}
	b, rb, err := OpenRiverObserved(p)
	if err != nil || !b.LegacyEconomyLoaded {
		t.Fatalf("second legacy load: %v", err)
	}
	a.Coins, b.Coins = 34, 85
	if err := SaveRiverObserved(p, a, &ra); err != nil || a.LegacyEconomyLoaded {
		t.Fatalf("legacy save: %v", err)
	}
	if err := SaveRiverObserved(p, b, &rb); !errors.Is(err, ErrRiverSaveConflict) || !b.LegacyEconomyLoaded {
		t.Fatalf("legacy stale save: %v", err)
	}
	old, err := os.ReadFile(p + riverLegacySuffix)
	if err != nil || !bytes.Equal(old, raw) {
		t.Fatalf("backup lost original whitespace/bytes: %v", err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if s, _, err := OpenRiverObserved(p); s != nil || !errors.Is(err, ErrProtected) {
		t.Fatalf("orphan backup masked by fresh farm: %v", err)
	}
	if err := SaveRiverObserved(p, a, &ra); !errors.Is(err, ErrRiverSaveConflict) {
		t.Fatalf("deleted migrated slot was re-created: %v", err)
	}
	still, err := os.ReadFile(p + riverLegacySuffix)
	if err != nil || !bytes.Equal(still, raw) {
		t.Fatalf("backup modified: %v", err)
	}
}

func TestRiverObservedCorruptLegacyBackupBlocksUpgradeWithoutChangingToken(t *testing.T) {
	p := filepath.Join(t.TempDir(), "river-v1.json")
	legacy := river.New()
	legacy.Economy = nil
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, raw, 0600); err != nil {
		t.Fatal(err)
	}
	s, token, err := OpenRiverObserved(p)
	if err != nil {
		t.Fatal(err)
	}
	before := token
	broken := []byte("{")
	bak := p + riverLegacySuffix
	if err := os.WriteFile(bak, broken, 0600); err != nil {
		t.Fatal(err)
	}
	if err := SaveRiverObserved(p, s, &token); !errors.Is(err, ErrProtected) || token != before || !s.LegacyEconomyLoaded {
		t.Fatalf("failed backup changed token or migration state: %v", err)
	}
	onDisk, err := os.ReadFile(p)
	if err != nil || !bytes.Equal(onDisk, raw) {
		t.Fatalf("failed backup overwrote legacy primary: %v", err)
	}
	onDisk, err = os.ReadFile(bak)
	if err != nil || !bytes.Equal(onDisk, broken) {
		t.Fatalf("failed backup was overwritten: %v", err)
	}
	if err := os.Remove(bak); err != nil {
		t.Fatal(err)
	}
	if err := SaveRiverObserved(p, s, &token); err != nil || token == before || s.LegacyEconomyLoaded {
		t.Fatalf("retry after backup fault: %v", err)
	}
}
