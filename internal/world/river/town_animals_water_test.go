package river

import (
	"bytes"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"

	c "cozyfarm.local/golang/content/river"
)

func TestTownWaterStaticProjectionAndFishingProtection(t *testing.T) {
	// Synthetic QA sheet names only. The actual owner asset uses audited
	// metadata; no image or game save is copied into this fixture.
	base := c.Active()
	dir := t.TempDir()
	for _, name := range []string{"objects.v1.json", "trees.v1.json", "terrain.v1.json", "town.v1.json", "town-life.v1.json", "town-animals.v1.json", "interior.v1.json"} {
		p, e := os.ReadFile(filepath.Join("../../../content/river", name))
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, name), p, 0600); e != nil {
			t.Fatal(e)
		}
	}
	p, e := os.ReadFile(filepath.Join(dir, "town-animals.v1.json"))
	if e != nil {
		t.Fatal(e)
	}
	var d c.TownAnimals
	if e = json.Unmarshal(p, &d); e != nil {
		t.Fatal(e)
	}
	// The independent synthetic fixture deliberately exercises the production pond.
	d.Animals = slices.DeleteFunc(d.Animals, func(a c.YardAnimal) bool { return a.ID == "capybara-pond" })
	d.Looks = slices.DeleteFunc(d.Looks, func(l c.YardLook) bool { return l.ID == "capybara" })
	l := c.YardLook{ID: "qa-water-look", Optional: true, Asset: "Animals/QAWater/TestIdle.png", Sheet: [2]int{64, 32}, Size: 32, Pivot: [2]int{16, 16}, Radius: 1, Clips: map[string]c.YardClip{
		"idle":   {Count: 2, Ticks: 10},
		"dive":   {Count: 3, Ticks: 6, Asset: "Animals/QAWater/TestDive.png", Sheet: &[2]int{96, 32}},
		"emerge": {Count: 3, Ticks: 7, Asset: "Animals/QAWater/TestEmerge.png", Sheet: &[2]int{96, 32}},
	}}
	a := c.YardAnimal{ID: "qa-water-actor", Look: l.ID, Mode: "water-static", VisibleMinutes: &[2]int{420, 1080}, Water: &c.YardWater{Anchor: [2]int{29, 117}, Sequence: []c.YardWaterBeat{{Clip: "idle", Repeats: 3}, {Clip: "dive", Repeats: 1}, {Clip: "emerge", Repeats: 1}}}}
	d.Looks = append(d.Looks, l)
	d.Animals = append(d.Animals, a)
	p, e = json.Marshal(d)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "town-animals.v1.json"), p, 0600); e != nil {
		t.Fatal(e)
	}
	reg, e := c.LoadDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	if e = c.Activate(reg); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e = c.Activate(base); e != nil {
			t.Fatal(e)
		}
	})
	s := lifeTown(t)
	reg = c.Active()
	animal := &reg.TownAnimals.Animals[len(d.Animals)-1]
	look := &reg.TownAnimals.Looks[animal.LookIndex()]
	seen := map[string]bool{}
	frames := map[string]map[int]bool{}
	for tick := 0; tick < Day*TownLifeTicksPerMinute; tick++ {
		p, ok := yardPose(animal, look, tick)
		if ok != (tick >= 420*TownLifeTicksPerMinute && tick < 1080*TownLifeTicksPerMinute) {
			t.Fatal("visibility", tick)
		}
		if !ok {
			continue
		}
		if !p.WaterStatic || p.Moving || p.Flip || p.X != 1880 || p.Y != 472 || p.Column < 0 || p.Column >= look.Clips[p.Clip].Count {
			t.Fatal("invalid stationary pose", p)
		}
		seen[p.Clip] = true
		if frames[p.Clip] == nil {
			frames[p.Clip] = map[int]bool{}
		}
		frames[p.Clip][p.Column] = true
	}
	if len(seen) != 3 || len(frames["dive"]) != 3 || len(frames["emerge"]) != 3 {
		t.Fatal("missing real clip frames", frames)
	}
	rect := image.Rect(1880-16, 472-16, 1880+16, 472+16)
	for _, spot := range FishingSpots() {
		if spot.Site != FishingTown {
			continue
		}
		for _, q := range append([]Cell{spot.Stance}, spot.Targets...) {
			if rect.Overlaps(image.Rect(q.Col*Tile, q.Row*Tile, (q.Col+1)*Tile, (q.Row+1)*Tile)) {
				t.Fatal("water art overlaps real fishing geometry", q)
			}
		}
	}
	s.Minutes = 720
	b, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	f := s.TownAnimals(57)
	if f.Count != len(d.Animals) || !f.Poses[f.Count-1].WaterStatic || f != s.TownAnimals(57) {
		t.Fatal("missing deterministic optional actor")
	}
	for i := range 120 {
		s.TownAnimals(i)
	}
	z, e := json.Marshal(s)
	if e != nil || !bytes.Equal(b, z) {
		t.Fatal("projection wrote state", e)
	}
	var reload State
	if e = json.Unmarshal(b, &reload); e != nil || reload.TownAnimals(57) != f {
		t.Fatal("reload changed ambient pose", e)
	}
}

func TestProductionCapybaraClockAndLegacySave(t *testing.T) {
	reg := c.Active()
	d := reg.TownAnimals
	var a *c.YardAnimal
	for i := range d.Animals {
		if d.Animals[i].ID == "capybara-pond" {
			a = &d.Animals[i]
		}
	}
	if a == nil {
		t.Fatal("missing capybara")
	}
	l := &d.Looks[a.LookIndex()]
	if l.ID != "capybara" || !l.Optional {
		t.Fatal(l.ID)
	}
	type frame struct {
		clip string
		col  int
	}
	var lap []frame
	for _, b := range []struct {
		clip                 string
		repeat, count, ticks int
	}{{"idle", 3, 9, 12}, {"look", 1, 10, 12}, {"dive", 1, 9, 12}, {"bubbles", 1, 25, 8}, {"submerged", 1, 9, 12}, {"emerge", 1, 10, 12}} {
		c := l.Clips[b.clip]
		if c.Count != b.count || c.Ticks != b.ticks {
			t.Fatal(b, c)
		}
		for k := 0; k < b.repeat; k++ {
			for col := 0; col < b.count; col++ {
				for i := 0; i < b.ticks; i++ {
					lap = append(lap, frame{b.clip, col})
				}
			}
		}
	}
	if len(lap) != 980 {
		t.Fatal(len(lap))
	}
	const dawn = 360 * TownLifeTicksPerMinute
	const dusk = 1140 * TownLifeTicksPerMinute
	for tick := 0; tick < Day*TownLifeTicksPerMinute; tick++ {
		p, ok := yardPose(a, l, tick)
		if ok != (tick >= dawn && tick < dusk) {
			t.Fatal("visibility", tick)
		}
		if !ok {
			continue
		}
		elapsed := tick - dawn
		want := lap[elapsed%980]
		if elapsed >= (dusk-dawn)/980*980 {
			want = frame{"idle", (tick / 12) % 9}
		}
		if p.Clip != want.clip || p.Column != want.col || p.X != 1880 || p.Y != 472 || p.Moving || p.Flip || !p.WaterStatic {
			t.Fatal("exact pose", tick, p, want)
		}
	}
	rect := image.Rect(1864, 456, 1896, 488)
	for _, spot := range FishingSpots() {
		if spot.Site != FishingTown {
			continue
		}
		for _, q := range append([]Cell{spot.Stance}, spot.Targets...) {
			if rect.Overlaps(image.Rect(q.Col*Tile, q.Row*Tile, (q.Col+1)*Tile, (q.Row+1)*Tile)) {
				t.Fatal("fishing overlap", q)
			}
		}
	}
	s := lifeTown(t)
	s.Minutes = 720
	// Simulate a valid old registry digest without changing geometry or progression.
	s.TownVisit.Content = "6d8cea02fe3f7db5c4e9e47e5a11799d69ba90fac24facfeb7b39dde5c2e101d"
	old, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var restored State
	if err = json.Unmarshal(old, &restored); err != nil {
		t.Fatal(err)
	}
	// Decode's only expected migration is existing town-content rebind.
	restored.MigrateFarm()
	if err = restored.ValidateLoaded(); err != nil {
		t.Fatal("decode old save", err)
	}
	s.TownVisit.Content = reg.Digest()
	before, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	after, err := json.Marshal(&restored)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("old-save fields changed", err)
	}
	for i := 0; i < 120; i++ {
		restored.TownAnimals(i)
	}
	after, err = json.Marshal(&restored)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("ambient query wrote state", err)
	}
}
