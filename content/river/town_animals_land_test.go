package rivercontent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func testLandStaticLook() YardLook {
	return YardLook{ID: "qa-frog", Optional: true, Asset: "Animals/QAFrog/TestFrog.png", Sheet: [2]int{320, 128}, Size: 32, Pivot: [2]int{16, 20}, Radius: 1, Clips: map[string]YardClip{
		"idle": {Row: 0, Count: 2, Ticks: 18}, "croak": {Row: 1, Count: 8, Ticks: 8}, "catch-fly": {Row: 2, Count: 10, Ticks: 6},
	}}
}
func testLandStaticActor() YardAnimal {
	return YardAnimal{ID: "qa-frog-bank", Look: "qa-frog", Mode: "land-static", VisibleMinutes: &[2]int{360, 1140}, Land: &YardLand{Anchor: [2]int{31, 116}, Sequence: []YardWaterBeat{{"idle", 8}, {"croak", 1}, {"idle", 3}, {"catch-fly", 1}}}}
}

// Keep the independent fixture at the audited production anchor without
// duplicating the actual frog. Other actors remain in the registry.
func withoutFrogFixture(d *TownAnimals) {
	d.Animals = slices.DeleteFunc(d.Animals, func(a YardAnimal) bool { return a.ID == "frog-pond-bank" })
	d.Looks = slices.DeleteFunc(d.Looks, func(l YardLook) bool { return l.ID == "frog" })
}

func TestProductionFrogContract(t *testing.T) {
	r, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	d := r.TownAnimals
	var a *YardAnimal
	for i := range d.Animals {
		if d.Animals[i].ID == "frog-pond-bank" {
			a = &d.Animals[i]
		}
	}
	if a == nil {
		t.Fatal("missing production frog")
	}
	l := d.Looks[a.LookIndex()]
	expectedLook := testLandStaticLook()
	expectedLook.ID = "frog"
	expectedLook.Asset = "Animals/Frog/Frog_01.png"
	if !reflect.DeepEqual(l, expectedLook) {
		t.Fatalf("production frog look changed: %+v", l)
	}
	expectedActor := testLandStaticActor()
	expectedActor.ID = "frog-pond-bank"
	expectedActor.Look = "frog"
	if a.ID != expectedActor.ID || a.Look != expectedActor.Look || a.Mode != expectedActor.Mode ||
		!reflect.DeepEqual(a.VisibleMinutes, expectedActor.VisibleMinutes) || !reflect.DeepEqual(a.Land, expectedActor.Land) ||
		a.Water != nil || len(a.Stops) != 0 || a.Travel != 0 || a.Delay != 0 || a.Yard != [4]int{} {
		t.Fatalf("production frog actor changed: %+v", a)
	}
}

func TestTownLandStaticOptionalWithProductionCapy(t *testing.T) {
	reg, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	withoutFrogFixture(reg.TownAnimals)
	reg.TownAnimals.Looks = append(reg.TownAnimals.Looks, testLandStaticLook())
	reg.TownAnimals.Animals = append(reg.TownAnimals.Animals, testLandStaticActor())
	if err = validateAnimals(reg.TownAnimals, &reg.Town); err != nil {
		t.Fatal(err)
	}
	// Test strict real JSON parser with the existing production capy still present.
	dir := t.TempDir()
	testDocuments(t, dir)
	b, err := json.Marshal(reg.TownAnimals)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "town-animals.v1.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := got.TownAnimals
	actor := d.Animals[len(d.Animals)-1]
	look := d.Looks[actor.LookIndex()]
	if actor.Mode != "land-static" || actor.Land.Anchor != [2]int{31, 116} || look.Pivot != [2]int{16, 20} || len(d.Animals) != len(reg.TownAnimals.Animals) {
		t.Fatal("lost stationary data")
	}
}
func TestTownLandStaticRejectsInvalidModeHabitatAndSequence(t *testing.T) {
	for _, tc := range []struct {
		name string
		mut  func(*YardLook, *YardAnimal, *TownSpec)
	}{
		{"required", func(l *YardLook, a *YardAnimal, t *TownSpec) { l.Optional = false }},
		{"stride", func(l *YardLook, a *YardAnimal, t *TownSpec) { l.Stride = "idle" }},
		{"night", func(l *YardLook, a *YardAnimal, t *TownSpec) { l.Night = "idle" }},
		{"directional", func(l *YardLook, a *YardAnimal, t *TownSpec) { l.NorthIdle = "idle" }},
		{"route", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Stops = []YardStop{{Cell: [2]int{31, 116}}} }},
		{"mixed-water", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Water = &YardWater{} }},
		{"missing-land", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Land = nil }},
		{"legacy-land", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Mode = "" }},
		{"water-land", func(l *YardLook, a *YardAnimal, t *TownSpec) {
			a.Mode = "water-static"
			a.Water = &YardWater{Anchor: [2]int{29, 117}}
		}},
		{"outside", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Land.Anchor = [2]int{-1, 116} }},
		{"wet", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Land.Anchor = [2]int{29, 117} }},
		{"paved", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Land.Anchor = [2]int{32, 116} }},
		{"fishing-stance", func(l *YardLook, a *YardAnimal, t *TownSpec) {
			a.Land.Anchor = [2]int{32, 119}
			t.Ground = append(t.Ground, TownPatch{Kind: "grass", Rect: [4]int{32, 119, 1, 1}})
		}},
		{"solid", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Land.Anchor = [2]int{32, 112} }},
		{"bad-first", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Land.Sequence[0].Clip = "croak" }},
		{"unknown-clip", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Land.Sequence[1].Clip = "jump" }},
		{"repeat", func(l *YardLook, a *YardAnimal, t *TownSpec) { a.Land.Sequence[1].Repeats = 9 }},
		{"too-long", func(l *YardLook, a *YardAnimal, t *TownSpec) {
			cl := l.Clips["idle"]
			cl.Ticks = 240
			l.Clips["idle"] = cl
			a.Land.Sequence[0].Repeats = 8
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := Bundled()
			if err != nil {
				t.Fatal(err)
			}
			withoutFrogFixture(r.TownAnimals)
			l, a := testLandStaticLook(), testLandStaticActor()
			tc.mut(&l, &a, &r.Town)
			r.TownAnimals.Looks = append(r.TownAnimals.Looks, l)
			r.TownAnimals.Animals = append(r.TownAnimals.Animals, a)
			if validateAnimals(r.TownAnimals, &r.Town) == nil {
				t.Fatal("invalid stationary land accepted")
			}
		})
	}
}
func TestTownLandStaticRejectsOverlapRegardlessOfOrder(t *testing.T) {
	r, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	withoutFrogFixture(r.TownAnimals)
	r.TownAnimals.Looks = append(r.TownAnimals.Looks, testLandStaticLook())
	a, b := testLandStaticActor(), testLandStaticActor()
	b.ID = "qa-frog-other"
	r.TownAnimals.Animals = append(r.TownAnimals.Animals, a, b)
	if validateAnimals(r.TownAnimals, &r.Town) == nil {
		t.Fatal("overlapping stationary land accepted")
	}
}
