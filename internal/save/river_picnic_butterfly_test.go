package save

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
)

// Build the exact prior document by removing only the two newly authored
// lines. The old save is created by the real persistence entrypoint.
func TestPicnicButterflyOldSaveReadOnlyAndGuardedRoundTrip(t *testing.T) {
	current, err := rc.Bundled()
	if err != nil {
		t.Fatal(err)
	}
	active := rc.Active()
	t.Cleanup(func() {
		if err := rc.Activate(active); err != nil {
			t.Error(err)
		}
	})
	dir := t.TempDir()
	for _, name := range []string{"objects.v1.json", "trees.v1.json", "terrain.v1.json", "town.v1.json", "town-life.v1.json", "town-animals.v1.json", "interior.v1.json"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "content", "river", name))
		if err != nil {
			t.Fatal(err)
		}
		if name == "town.v1.json" {
			var keep [][]byte
			count := 0
			for _, line := range bytes.Split(raw, []byte("\n")) {
				if bytes.Contains(line, []byte(`"id":"picnic-butterfly"`)) || bytes.Contains(line, []byte(`"id":"town.picnic-butterfly"`)) {
					count++
					continue
				}
				keep = append(keep, line)
			}
			if count != 2 {
				t.Fatal("expected exact two added fixture/art lines", count)
			}
			raw = bytes.Join(keep, []byte("\n"))
		}
		if err = os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	prior, err := rc.LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if prior.Digest() == current.Digest() {
		t.Fatal("expected content fingerprint change")
	}
	if err = rc.Activate(prior); err != nil {
		t.Fatal(err)
	}
	s := r.New()
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town travel")
	}
	s.Player = r.At(16, 91).Center()
	s.Minutes = 720
	if !s.Fits(s.Player) {
		t.Fatal("prior picnic cell unsafe")
	}
	path := filepath.Join(t.TempDir(), "river.json")
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = rc.Activate(current); err != nil {
		t.Fatal(err)
	}
	live, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	unchanged, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, unchanged) {
		t.Fatal("open rewrote save", err)
	}
	s.TownVisit.Content = live.TownVisit.Content
	want, _ := json.Marshal(s)
	got, _ := json.Marshal(live)
	if !bytes.Equal(want, got) || !live.Fits(live.Player) || live.TownVisit.Content != current.Digest() {
		t.Fatal("unexpected save or position mutation")
	}
	if err = SaveRiverObserved(path, live, &rev); err != nil {
		t.Fatal(err)
	}
	again, _, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(again)
	if !bytes.Equal(got, after) {
		t.Fatal("reopen drift")
	}
}
