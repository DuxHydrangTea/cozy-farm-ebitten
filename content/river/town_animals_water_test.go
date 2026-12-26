package rivercontent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func testWaterLookFixture() YardLook {
	return YardLook{
		ID: "qa-water-look", Optional: true, Asset: "Animals/QAWater/TestIdle.png", Sheet: [2]int{64, 32}, Size: 32, Pivot: [2]int{16, 16}, Radius: 1,
		Clips: map[string]YardClip{
			"idle":   {Row: 0, Count: 2, Ticks: 10},
			"dive":   {Row: 0, Count: 3, Ticks: 6, Asset: "Animals/QAWater/TestDive.png", Sheet: &[2]int{96, 32}},
			"emerge": {Row: 0, Count: 3, Ticks: 7, Asset: "Animals/QAWater/TestEmerge.png", Sheet: &[2]int{96, 32}},
		},
	}
}
func testWaterActorFixture() YardAnimal {
	return YardAnimal{ID: "qa-water-actor", Look: "qa-water-look", Mode: "water-static", VisibleMinutes: &[2]int{420, 1080},
		Water: &YardWater{Anchor: [2]int{29, 117}, Sequence: []YardWaterBeat{{"idle", 3}, {"dive", 1}, {"emerge", 1}}},
	}
}

// The synthetic fixture intentionally occupies the same audited pond anchor
// as the production capybara. Keep its tests isolated from that actor.
func withoutCapybaraFixture(d *TownAnimals) {
	d.Animals = slices.DeleteFunc(d.Animals, func(a YardAnimal) bool { return a.ID == "capybara-pond" })
	d.Looks = slices.DeleteFunc(d.Looks, func(l YardLook) bool { return l.ID == "capybara" })
}
func TestTownWaterStaticOptionalMultiSheetContent(t *testing.T) {
	r, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	d := r.TownAnimals
	withoutCapybaraFixture(d)
	d.Looks = append(d.Looks, testWaterLookFixture())
	d.Animals = append(d.Animals, testWaterActorFixture())
	if err := validateAnimals(d, &r.Town); err != nil {
		t.Fatal(err)
	}
	last := d.Looks[len(d.Looks)-1]
	asset, sz := last.ClipSource(last.Clips["dive"])
	if asset != "Animals/QAWater/TestDive.png" || sz != [2]int{96, 32} {
		t.Fatal(asset, sz)
	}
	asset, sz = last.ClipSource(last.Clips["idle"])
	if asset != last.Asset || sz != last.Sheet {
		t.Fatal("base source lost")
	}
	dir := t.TempDir()
	testDocuments(t, dir)
	p, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "town-animals.v1.json"), p, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := loaded.TownAnimals.Animals[len(loaded.TownAnimals.Animals)-1]
	if a.LookIndex() != len(d.Looks)-1 || a.Mode != "water-static" {
		t.Fatal("lost water look index", a)
	}
}
func TestTownWaterStaticRejectsInvalidLookHabitatAndClip(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*YardLook, *YardAnimal, *TownSpec)
	}{
		{"required-look", func(l *YardLook, a *YardAnimal, t *TownSpec) { l.Optional = false }},
		{"bad-mode", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Mode = "swim" }},
		{"route-present", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Stops = []YardStop{{Cell: [2]int{29, 117}}} }},
		{"stride-present", func(l *YardLook, a *YardAnimal, t *TownSpec) { l.Stride = "idle" }},
		{"dry-ground", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Water.Anchor = [2]int{27, 119} }},
		{"bank-padding", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Water.Anchor = [2]int{28, 118} }},
		{"shifted-pivot", func(l *YardLook, a *YardAnimal, t *TownSpec) { l.Pivot = [2]int{0, 0} }},
		{"fishing", func(l *YardLook, a *YardAnimal, t *TownSpec) {
			a.Water.Anchor = [2]int{31, 119}
			for i := 29; i <= 33; i++ {
				for j := 117; j <= 121; j++ {
					t.water[[2]int{i, j}] = 255
				}
			}
		}},
		{"missing-water", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Water = nil }},
		{"visibility", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.VisibleMinutes = &[2]int{120, 180} }},
		{"clip-pair", func(l *YardLook, a *YardAnimal, t *TownSpec) {
			c := l.Clips["dive"]
			c.Sheet = nil
			l.Clips["dive"] = c
		}},
		{"crop-outside", func(l *YardLook, a *YardAnimal, t *TownSpec) { c := l.Clips["dive"]; c.Count = 4; l.Clips["dive"] = c }},
		{"conflicting-sheet", func(l *YardLook, a *YardAnimal, t *TownSpec) {
			c := l.Clips["dive"]
			c.Asset = l.Asset
			l.Clips["dive"] = c
		}},
		{"path-traversal", func(l *YardLook, a *YardAnimal, t *TownSpec) {
			c := l.Clips["dive"]
			c.Asset = "../qa.png"
			l.Clips["dive"] = c
		}},
		{"missing-sequence-clip", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Water.Sequence[1].Clip = "unknown" }},
		{"no-idle-first", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Water.Sequence[0].Clip = "dive" }},
		{"bad-repeat", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Water.Sequence[0].Repeats = 9 }},
		{"base-stride-required", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Mode = ""; a.Water = nil; l.Optional = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, e := Bundled()
			if e != nil {
				t.Fatal(e)
			}
			withoutCapybaraFixture(r.TownAnimals)
			l, a := testWaterLookFixture(), testWaterActorFixture()
			tc.change(&l, &a, &r.Town)
			r.TownAnimals.Looks = append(r.TownAnimals.Looks, l)
			r.TownAnimals.Animals = append(r.TownAnimals.Animals, a)
			if e = validateAnimals(r.TownAnimals, &r.Town); e == nil {
				t.Fatal("invalid water actor accepted")
			}
		})
	}
}

func TestTownWaterStaticRejectsOverlappingOpaqueActors(t *testing.T) {
	r, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	withoutCapybaraFixture(r.TownAnimals)
	r.TownAnimals.Looks = append(r.TownAnimals.Looks, testWaterLookFixture())
	a, b := testWaterActorFixture(), testWaterActorFixture()
	b.ID = "qa-water-other"
	r.TownAnimals.Animals = append(r.TownAnimals.Animals, a, b)
	if err = validateAnimals(r.TownAnimals, &r.Town); err == nil || !strings.Contains(err.Error(), "overlapping stationary-water actor footprint") {
		t.Fatal(err)
	}
}

func TestTownVisibilityRejectsIntegerOverflowAndAcceptsBoundaries(t *testing.T) {
	const maxInt = int(^uint(0) >> 1)
	const minInt = -maxInt - 1
	for _, tc := range []struct {
		window [2]int
		want   bool
	}{
		{[2]int{maxInt, minInt + 90}, false}, // end-start wrapped to +91
		{[2]int{maxInt, minInt + 89}, false},
		{[2]int{minInt, maxInt}, false},
		{[2]int{maxInt, 1440}, false},
		{[2]int{0, minInt}, false},
		{[2]int{-1, 420}, false},
		{[2]int{420, 1441}, false},
		{[2]int{700, 699}, false},
		{[2]int{1351, 1440}, false},
		{[2]int{0, 90}, true},
		{[2]int{1350, 1440}, true},
		{[2]int{0, 1440}, true},
		{[2]int{420, 1080}, true},
	} {
		t.Run(fmt.Sprint(tc.window), func(t *testing.T) {
			r, err := Bundled()
			if err != nil {
				t.Fatal(err)
			}
			r.TownAnimals.Animals[0].VisibleMinutes = &tc.window
			dir := t.TempDir()
			testDocuments(t, dir)
			raw, err := json.Marshal(r.TownAnimals)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, "town-animals.v1.json"), raw, 0600); err != nil {
				t.Fatal(err)
			}
			_, err = LoadDir(dir)
			if (err == nil) != tc.want {
				t.Fatalf("window %v: %v", tc.window, err)
			}
		})
	}
}

func TestProductionCapybaraWetFootprint(t *testing.T) {
	r, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	d := r.TownAnimals
	var l *YardLook
	var a *YardAnimal
	for i := range d.Looks {
		if d.Looks[i].ID == "capybara" {
			l = &d.Looks[i]
		}
	}
	for i := range d.Animals {
		if d.Animals[i].ID == "capybara-pond" {
			a = &d.Animals[i]
		}
	}
	if l == nil || a == nil || !l.Optional || a.Look != l.ID || a.Mode != "water-static" || a.Water == nil || a.Water.Anchor != [2]int{29, 117} {
		t.Fatal("missing authored capybara")
	}
	rect := waterActorRect(a.Water, l)
	if rect.Min.X != 1864 || rect.Min.Y != 456 || rect.Dx() != 32 || rect.Dy() != 32 {
		t.Fatal(rect)
	}
	wet := rect.Inset(-8)
	for row := wet.Min.Y / 16; row <= (wet.Max.Y-1)/16; row++ {
		for col := wet.Min.X / 16; col <= (wet.Max.X-1)/16; col++ {
			if _, ok := r.Town.WaterMask(row, col); !ok {
				t.Fatal("bank margin", row, col)
			}
		}
	}
	// Prove the production actor participates in the same collision guard.
	duplicate := *a
	duplicate.ID = "qa-capybara-overlap"
	d.Animals = append(d.Animals, duplicate)
	if err = validateAnimals(d, &r.Town); err == nil || !strings.Contains(err.Error(), "overlapping stationary-water actor footprint") {
		t.Fatal(err)
	}
}
