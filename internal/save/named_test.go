package save

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"cozyfarm.local/golang/internal/farm"
)

func TestNamedFarmDefaultAndExplicitCreateIsolation(t *testing.T) {
	base := t.TempDir()
	s, e := OpenStore(base)
	if e != nil {
		t.Fatal(e)
	}
	list, e := s.ListFarms()
	if e != nil || !slices.Equal(list, []FarmProfile{{DefaultFarmID}}) {
		t.Fatal(list, e)
	}
	if _, e = os.Stat(filepath.Join(base, profileFolder)); !errors.Is(e, os.ErrNotExist) {
		t.Fatalf("listing created storage: %v", e)
	}
	if _, e = s.Farm("empty"); !errors.Is(e, os.ErrNotExist) {
		t.Fatalf("missing lookup: %v", e)
	}
	if _, e = s.CreateFarm(DefaultFarmID); !errors.Is(e, ErrProtected) {
		t.Fatalf("default alias creation: %v", e)
	}
	q, e := FromFarm(farm.New(), nil)
	if e != nil {
		t.Fatal(e)
	}
	q.Coins = 111
	if e = s.SaveNew(q); e != nil {
		t.Fatal(e)
	}
	legacy := filepath.Join(base, profileFolder, progressFile)
	if s.Path() != legacy {
		t.Fatalf("legacy location changed: %s", s.Path())
	}
	b1, e := os.ReadFile(legacy)
	if e != nil {
		t.Fatal(e)
	}
	a, e := s.CreateFarm("orchard")
	if e != nil {
		t.Fatal(e)
	}
	b, e := a.CreateFarm("con")
	if e != nil {
		t.Fatal(e)
	}
	if a.FarmID() != "orchard" || b.FarmID() != "con" || a.Path() == b.Path() || a.Path() == legacy {
		t.Fatal(a, b)
	}
	if _, e = s.CreateFarm("orchard"); !errors.Is(e, os.ErrExist) {
		t.Fatalf("duplicate creation: %v", e)
	}
	list, e = b.ListFarms()
	if e != nil || !slices.Equal(list, []FarmProfile{{DefaultFarmID}, {"con"}, {"orchard"}}) {
		t.Fatal(list, e)
	}
	if _, e = os.Stat(a.Path()); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("creation wrote progress", e)
	}
	_, rev, e := a.Observe()
	if !errors.Is(e, os.ErrNotExist) {
		t.Fatal("expected unplayed", e)
	}
	q.Coins = 222
	if e = a.SaveObserved(q, &rev); e != nil {
		t.Fatal(e)
	}
	q.Coins = 333
	if e = a.SaveObserved(q, &rev); e != nil {
		t.Fatal(e)
	}
	if e = b.SaveObserved(q, &rev); !errors.Is(e, ErrProtected) {
		t.Fatal("cross-profile revision approved", e)
	}
	if h, e := a.Health(); e != nil || h.Primary.Coins != 333 || h.Backup.Coins != 222 {
		t.Fatalf("named health %#v %v", h, e)
	}
	if h, e := b.Health(); e != nil || h.Primary.Status != HealthMissing || h.Backup.Status != HealthMissing {
		t.Fatal(h, e)
	}
	m, e := b.Farm(DefaultFarmID)
	if e != nil || m.Path() != legacy || m.FarmID() != DefaultFarmID {
		t.Fatal(m, e)
	}
	b2, e := os.ReadFile(legacy)
	if e != nil || string(b1) != string(b2) {
		t.Fatal("legacy changed", e)
	}
	d, e := s.Farm("orchard")
	if e != nil || d != a {
		t.Fatal("lookup identity differs", d, e)
	}
}

func TestNamedFarmRejectsPathAliasesAndMarkerChanges(t *testing.T) {
	s, e := OpenStore(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{"", ".", "..", "../orchard", "a/b", "a\\b", "orchard:meta", "orchard.", " orch", "orch ", "Á", "Main", "main", "Default", "abcdefghijklnopqrstuvwxyz1"} {
		if ValidFarmID(bad) {
			t.Fatalf("accepted %q", bad)
		}
		if _, e = s.CreateFarm(bad); !errors.Is(e, ErrProtected) {
			t.Fatal(bad, e)
		}
		if _, e = s.Farm(bad); !errors.Is(e, ErrProtected) {
			t.Fatal(bad, e)
		}
	}
	a, e := s.CreateFarm("orchard")
	if e != nil {
		t.Fatal(e)
	}
	v, e := FromFarm(farm.New(), nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.SaveNew(v); e != nil {
		t.Fatal(e)
	}
	before, rev, e := a.Observe()
	if e != nil {
		t.Fatal(e)
	}
	v.Coins++
	if e = a.SaveObserved(v, &rev); e != nil {
		t.Fatal(e)
	}
	h, e := a.Health()
	if e != nil || !h.CanRestore() {
		t.Fatal(h, e)
	}
	dir := filepath.Dir(a.Path())
	if e = os.Rename(dir, dir+"-old-fixture"); e != nil {
		t.Fatal(e)
	}
	newA, e := s.CreateFarm("orchard")
	if e != nil || newA == a {
		t.Fatal(newA, e)
	}
	if _, _, e = a.Observe(); !errors.Is(e, ErrProtected) {
		t.Fatalf("stale Store reopened replacement: %v", e)
	}
	if e = newA.SaveObserved(v, &rev); !errors.Is(e, ErrProtected) {
		t.Fatalf("stale revision authorized replacement: %v", e)
	}
	if e = newA.SaveNew(before); e != nil {
		t.Fatal(e)
	}
	if e = newA.Save(v); e != nil {
		t.Fatal(e)
	}
	if _, e = newA.RestoreBackup(h); !errors.Is(e, ErrReviewStale) {
		t.Fatalf("same save bytes authorized stale review: %v", e)
	}
	if e = os.Mkdir(filepath.Join(filepath.Dir(dir), "farm-incomplete"), 0700); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Farm("incomplete"); !errors.Is(e, ErrProtected) {
		t.Fatalf("unmarked folder accepted: %v", e)
	}
	if _, e = s.CreateFarm("incomplete"); !errors.Is(e, os.ErrExist) {
		t.Fatalf("unmarked folder claimed: %v", e)
	}
	list, e := s.ListFarms()
	if e != nil || !slices.Equal(list, []FarmProfile{{DefaultFarmID}, {"orchard"}}) {
		t.Fatal(list, e)
	}
}

func TestNamedFarmCatalogBoundAndNoProgressRead(t *testing.T) {
	s, e := OpenStore(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	// Reversed creation order does not alter sorting or the bound.
	for n := 35; n >= 0; n-- {
		p, e := s.CreateFarm(fmt.Sprintf("farm-%02d", n))
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(p.Path(), []byte("invalid progress: do not read on listing"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	rows, e := s.ListFarms()
	if e != nil || len(rows) != maxFarmRows+1 || rows[0].ID != DefaultFarmID || rows[1].ID != "farm-00" || rows[maxFarmRows].ID != "farm-31" {
		t.Fatal(rows, e)
	}
	x, e := s.Farm("farm-35")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = x.Load(); e == nil {
		t.Fatal("chosen invalid save loaded")
	}
}

func TestNamedFarmCreateExclusive(t *testing.T) {
	s, e := OpenStore(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	results := make(chan error, 8)
	var started sync.WaitGroup
	for range cap(results) {
		started.Add(1)
		go func() { defer started.Done(); _, e := s.CreateFarm("willow"); results <- e }()
	}
	started.Wait()
	close(results)
	winners := 0
	for e := range results {
		if e == nil {
			winners++
		} else if !errors.Is(e, os.ErrExist) {
			t.Fatal(e)
		}
	}
	if winners != 1 {
		t.Fatal("number of reserving writers", winners)
	}
}

func TestNamedFarmSameFarmProgressIsConservative(t *testing.T) {
	a := farm.New()
	b := a
	b.Clock = 1
	b.Player.X++
	b.Facing = farm.North
	b.Walking = true
	b.Slot = 2
	b.RosterRevision++
	b.ToolPin = farm.Fertilizer
	b.BarCustom = true
	if !SameFarmProgress(a, b) {
		t.Fatal("ordinary walking/controls were treated as save mutations")
	}
	for n, mut := range []func(*farm.State){
		func(s *farm.State) { s.Day++ }, func(s *farm.State) { s.Area = farm.Town }, func(s *farm.State) { s.Coins++ }, func(s *farm.State) { s.Level++ },
		func(s *farm.State) { s.Inv[farm.Wheat]++ }, func(s *farm.State) { s.Stash[farm.Wheat]++ },
		func(s *farm.State) { s.Plots[0].Crop = farm.CropWheat }, func(s *farm.State) { s.Plots[0].Growth = .01 },
		func(s *farm.State) { s.FieldCells[0]++ }, func(s *farm.State) { s.Animals[0].Feed = .01 },
		func(s *farm.State) { s.Quests[0][0].Status++ }, func(s *farm.State) { s.OrderClaimDay++ }, func(s *farm.State) { s.MarketSupplyDay++ },
	} {
		b := a
		mut(&b)
		if SameFarmProgress(a, b) {
			t.Fatal("material change ignored", n)
		}
	}
}
