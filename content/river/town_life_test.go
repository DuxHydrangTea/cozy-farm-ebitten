package rivercontent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTownLifeRegistryOldPacksAndRouteValidation(t *testing.T) {
	dir := t.TempDir()
	testDocuments(t, dir)
	if err := os.Remove(filepath.Join(dir, "town-life.v1.json")); err != nil {
		t.Fatal(err)
	}
	old, err := LoadDir(dir)
	if err != nil || len(old.TownLife.Routines) != 0 {
		t.Fatal("4-file pack should stay static without NPC ghosts", err)
	}
	if err := os.Remove(filepath.Join(dir, "town.v1.json")); err != nil {
		t.Fatal(err)
	}
	shipped, err := LoadDir(dir)
	if err != nil || len(shipped.TownLife.Routines) != len(shipped.Town.Residents) {
		t.Fatal("true 3-file pack should receive coherent fallback", err)
	}
	testDocuments(t, dir)
	p := filepath.Join(dir, "town-life.v1.json")
	if err := os.WriteFile(p, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDir(dir); err == nil || !strings.Contains(err.Error(), "town-life.v1.json") {
		t.Fatal("invalid schedule silently accepted", err)
	}
	for _, tc := range []struct {
		name string
		bad  func(*Registry)
	}{
		{"duplicate", func(r *Registry) { r.TownLife.Routines[2].ResidentID = r.TownLife.Routines[0].ResidentID }},
		{"cross-corner", func(r *Registry) { r.TownLife.Routines[2].Walk.Stops[0] = [2]int{1, 1} }},
		{"moving-merchant", func(r *Registry) { r.TownLife.Routines[0].Walk = r.TownLife.Routines[2].Walk }},
		{"excess concurrent", func(r *Registry) {
			for _, p := range r.TownLife.Routines {
				if p.Walk != nil {
					p.Walk.Slot = 0
				}
			}
		}},
		{"cross facade", func(r *Registry) { r.TownLife.Routines[2].Walk.Stops = [][2]int{{-4, 0}} }},
		{"long line", func(r *Registry) { r.TownLife.Routines[0].Lines = []string{strings.Repeat("a", 55)} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, e := Bundled()
			if e != nil {
				t.Fatal(e)
			}
			tc.bad(r)
			if e = validateTownLife(&r.TownLife, &r.Town, r.Terrain.PlayerSole); e == nil {
				t.Fatal("invalid schedule accepted")
			}
		})
	}
}
