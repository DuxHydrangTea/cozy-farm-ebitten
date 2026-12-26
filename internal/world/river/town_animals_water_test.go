package river

import (
	"bytes"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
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
