package save

import (
	"bytes"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"os"
	"path/filepath"
	"testing"
)

func TestRiverObservedSaveOffCenterCoopRail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Stock[r.Coop]++
	if got := s.Place(r.Object{Kind: r.Coop, Foot: r.At(52, 114)}, -1, true); got != "" {
		t.Fatal(got)
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	// Exact position captured from the real F5 failure, injected only in an
	// isolated test fixture. The route fix must not move or normalize it.
	start := world.Vec{X: 1874.84, Y: 767.11}
	s.Player = start
	if !s.Fits(start) {
		t.Fatal("off-center point must be physically valid")
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatalf("F5 from valid off-center position: %v", err)
	}
	loaded, _, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Player != start || loaded.Version != s.Version || loaded.Coins != s.Coins || len(loaded.Objects) != len(s.Objects) {
		t.Fatal("save or reload changed valid snapshot", loaded.Player)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	savedRev := rev
	s.Player = r.At(48, 117).Center()
	if s.Fits(s.Player) {
		t.Fatal("negative witness must collide with pen rail")
	}
	if err = SaveRiverObserved(path, s, &rev); err == nil {
		t.Fatal("accepted player inside a rail")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) || rev != savedRev {
		t.Fatal("failed save changed primary or observation", err)
	}
}
