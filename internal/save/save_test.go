package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, v int) []byte {
	t.Helper()
	n := "odin-synth"
	if v <= 4 {
		n = "qa-migration"
	}
	b, e := os.ReadFile(filepath.Join("testdata", fmt.Sprintf("%s-v%d.json", n, v)))
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func loaded(t *testing.T, v int) Snapshot {
	t.Helper()
	s, e := DecodeOdin(fixture(t, v))
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func TestFrozenOdinFixturesAndNoLossRoundTrip(t *testing.T) {
	for v := 1; v <= 7; v++ {
		t.Run(fmt.Sprint(v), func(t *testing.T) {
			p := fixture(t, v)
			s := loaded(t, v)
			if s.SourceVersion != v || s.Level != 2 || s.Day != 3 {
				t.Fatal(s.SourceVersion, s.Level, s.Day)
			}
			if v <= 4 {
				if s.Coins != 303 || s.Inv[9] != 11 || s.Plots[0].Crop != 1 || s.Clock != 512 {
					t.Fatal("legacy farm fields")
				}
			}
			if v >= 5 {
				if s.Coins != 477 || s.Stash[5] != 22 || s.OrderClaimDay != 2 || s.Quests[0][0].Status != 2 || s.Plots[4] != (Plot{2, .25, true}) || s.Animals[1] != (Animal{1, 13, .5}) {
					t.Fatal("modern farm fields")
				}
			}
			if (v >= 6) != (s.MarketSupplyDay == 3) || (v == 7) != (s.FieldCells[0] == 1) {
				t.Fatal("version-specific fields")
			}
			state, e := s.Farm()
			if e != nil {
				t.Fatal(e)
			}
			state.Coins++
			out, e := FromFarm(state, &s)
			if e != nil {
				t.Fatal(e)
			}
			store, _ := OpenStore(t.TempDir())
			if e = store.SaveNew(out); e != nil {
				t.Fatal(e)
			}
			got, e := store.Load()
			if e != nil {
				t.Fatal(e)
			}
			want := s
			want.Coins++
			want.SourceVersion = versionFor(want)
			if got != want {
				t.Fatal("persisted state lost")
			}
			if !bytes.Equal(fixture(t, v), p) {
				t.Fatal("altered golden file")
			}
		})
	}
}
func reject(t *testing.T, b []byte) {
	t.Helper()
	if _, e := DecodeOdin(b); e == nil {
		t.Fatalf("unexpectedly accepted %.100s", b)
	}
}
func TestStrictEnvelopeAndBounds(t *testing.T) {
	raw := fixture(t, 7)
	n, _ := tree(raw)
	edit := func(fn func(map[string]any)) {
		t.Helper()
		b, _ := json.Marshal(n)
		m, _ := tree(b)
		fn(m.(map[string]any)["farm"].(map[string]any))
		b, _ = json.Marshal(m)
		reject(t, b)
	}
	edit(func(f map[string]any) { delete(f, "day") })
	edit(func(f map[string]any) { f["mystery"] = 4 })
	edit(func(f map[string]any) { f["day"] = 1.5 })
	edit(func(f map[string]any) { f["Day"] = f["day"]; delete(f, "day") })
	edit(func(f map[string]any) { f["inv"].(map[string]any)["Egg"] = 1000 })
	edit(func(f map[string]any) { f["field_cells"].([]any)[1] = 1 })
	edit(func(f map[string]any) { f["field_cells"].([]any)[0] = 593 })
	edit(func(f map[string]any) { f["player"] = []float64{0} })
	edit(func(f map[string]any) { f["area"] = 2 })
	edit(func(f map[string]any) { f["day"] = nil })
	edit(func(f map[string]any) { f["animals"].([]any)[1].(map[string]any)["feed"] = 65 })
	edit(func(f map[string]any) {
		f["quests"].(map[string]any)["records"].([]any)[0].([]any)[0].(map[string]any)["qty"] = 11
	})
	b, _ := json.Marshal(n)
	reject(t, append(b, '{'))
	reject(t, []byte(strings.Repeat(" ", maxBytes+1)))
	reject(t, []byte(strings.Repeat("[", 17)+strings.Repeat("]", 17)))
	reject(t, []byte(`{"version":2,"version":7,"farm":{}}`))
	reject(t, []byte(`{"version":1e99,"farm":{}}`))
	if _, e := DecodeOdin([]byte(`{"version":8,"farm":{}}`)); !errors.Is(e, ErrVersion) {
		t.Fatalf("future version: %v", e)
	}
}
func TestPrivateStoreImportNoOverwriteAndBackup(t *testing.T) {
	base := t.TempDir()
	legacy := filepath.Join(base, "explicit-copy.json")
	data := fixture(t, 6)
	if e := os.WriteFile(legacy, data, 0600); e != nil {
		t.Fatal(e)
	}
	s, e := ImportOdin(legacy)
	if e != nil {
		t.Fatal(e)
	}
	store, e := OpenStore(base)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = store.Load(); !errors.Is(e, os.ErrNotExist) {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Dir(store.Path())); !os.IsNotExist(e) {
		t.Fatal("Load unexpectedly created profile")
	}
	if e = store.SaveNew(s); e != nil {
		t.Fatal(e)
	}
	if e = store.SaveNew(s); !errors.Is(e, os.ErrExist) {
		t.Fatalf("create-only: %v", e)
	}
	original, _ := os.ReadFile(store.Path())
	s.Coins++
	if e = store.Save(s); e != nil {
		t.Fatal(e)
	}
	backup, _ := os.ReadFile(store.Path() + ".bak")
	if !bytes.Equal(backup, original) {
		t.Fatal("backup did not preserve old bytes")
	}
	current, e := store.Load()
	if e != nil || current.Coins != s.Coins {
		t.Fatal(e, current.Coins)
	}
	before, e := os.ReadFile(legacy)
	if e != nil || !bytes.Equal(before, data) {
		t.Fatal("import file was modified")
	}
	d := filepath.Dir(store.Path())
	if e = os.WriteFile(filepath.Join(d, writerLock), []byte{}, 0600); e != nil {
		t.Fatal(e)
	}
	if e = store.Save(s); !errors.Is(e, ErrBusy) {
		t.Fatal("write did not fail busy")
	}
	os.Remove(filepath.Join(d, writerLock))
	bad := []byte(`{"format":"cozy-farm-golang/v500","snapshot":{}}`)
	os.WriteFile(store.Path(), bad, 0600)
	if e = store.Save(s); !errors.Is(e, ErrProtected) {
		t.Fatal("future save not protected", e)
	}
	b, _ := os.ReadFile(store.Path())
	if !bytes.Equal(b, bad) {
		t.Fatal("future save changed")
	}
}
func TestRejectSourceCheckoutAndRelativeStore(t *testing.T) {
	base := t.TempDir()
	os.WriteFile(filepath.Join(base, "main.odin"), []byte("synthetic sentinel"), 0600)
	os.MkdirAll(filepath.Join(base, "src", "cozy_farm"), 0700)
	store, _ := OpenStore(base)
	if e := store.Save(loaded(t, 6)); !errors.Is(e, ErrProtected) {
		t.Fatal(e)
	}
	if _, e := OpenStore("."); e == nil {
		t.Fatal("relative profile accepted")
	}
}
