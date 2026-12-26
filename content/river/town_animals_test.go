package rivercontent

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestYardPackIsOptionalStrictAndAuthored(t *testing.T) {
	dir := t.TempDir()
	testDocuments(t, dir)
	head, e := LoadDir(dir)
	if e != nil || head.TownAnimals == nil {
		t.Fatal(e)
	}
	p := filepath.Join(dir, "town-animals.v1.json")
	if e = os.Remove(p); e != nil {
		t.Fatal(e)
	}
	old, e := LoadDir(dir)
	if e != nil || old.TownAnimals != nil || old.Digest() == head.Digest() {
		t.Fatal("old authored pack must be animal free", e)
	}
	if e = os.WriteFile(p, []byte(`{"version":1,"looks":[],"animals":[],"cash":0}`), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = LoadDir(dir); e == nil || !strings.Contains(e.Error(), "town-animals.v1.json") {
		t.Fatal("bad explicit file silently defaulted", e)
	}
}
func TestYardRouteRejectsIntrusionAndUnrealFrames(t *testing.T) {
	for name, mutate := range map[string]func(*TownAnimals, *TownSpec){
		"solid": func(d *TownAnimals, s *TownSpec) {
			pt := townPoint(d.Animals[0].Stops[0].Cell)
			s.contact = append(s.contact, image.Rect(pt.X+1, pt.Y-1, pt.X+2, pt.Y+1))
		},
		"road": func(d *TownAnimals, s *TownSpec) {
			c := d.Animals[0].Stops[0].Cell
			s.Ground = append(s.Ground, TownPatch{"road", [4]int{c[0], c[1], 1, 1}})
		},
		"pond": func(d *TownAnimals, s *TownSpec) {
			p := d.Animals[0].Stops[1].Cell
			if s.water == nil {
				s.water = map[[2]int]uint8{}
			}
			s.water[p] = 0
		},
		"exit":                  func(d *TownAnimals, s *TownSpec) { s.Portal.TownCell = d.Animals[0].Stops[1].Cell },
		"outside":               func(d *TownAnimals, s *TownSpec) { d.Animals[0].Stops[0].Cell[0]++; d.Animals[0].Stops[0].Cell[1] = -1 },
		"unknown species":       func(d *TownAnimals, s *TownSpec) { d.Animals[0].Look = "bad" },
		"bad sheet heading":     func(d *TownAnimals, s *TownSpec) { d.Looks[0].NativeSide = "up" },
		"missing backward idle": func(d *TownAnimals, s *TownSpec) { d.Looks[0].NorthIdle = "missing" },
		"bad crop":              func(d *TownAnimals, s *TownSpec) { d.Looks[0].Clips["bad"] = YardClip{Row: 999, Count: 2, Ticks: 1} },
		"unsafe source":         func(d *TownAnimals, s *TownSpec) { d.Looks[0].Asset = "../outside.png" },
	} {
		t.Run(name, func(t *testing.T) {
			p, e := Bundled()
			if e != nil {
				t.Fatal(e)
			}
			mutate(p.TownAnimals, &p.Town)
			if e = validateAnimals(p.TownAnimals, &p.Town); e == nil {
				t.Fatalf("accepted %s", name)
			}
		})
	}
}
