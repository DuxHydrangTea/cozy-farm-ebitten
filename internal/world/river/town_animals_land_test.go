package river

import (
	"bytes"
	c "cozyfarm.local/golang/content/river"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestTownLandStaticFrogClockAndLegacyCapyProjection(t *testing.T) {
	base := c.Active()
	s := lifeTown(t)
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
	raw, e := os.ReadFile(filepath.Join(dir, "town-animals.v1.json"))
	if e != nil {
		t.Fatal(e)
	}
	var d c.TownAnimals
	if e = json.Unmarshal(raw, &d); e != nil {
		t.Fatal(e)
	}
	// Isolate the previous eight actors, preserving their exact order and data.
	d.Animals = slices.DeleteFunc(d.Animals, func(a c.YardAnimal) bool { return a.ID == "frog-pond-bank" })
	d.Looks = slices.DeleteFunc(d.Looks, func(l c.YardLook) bool { return l.ID == "frog" })
	raw, e = json.Marshal(d)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "town-animals.v1.json"), raw, 0600); e != nil {
		t.Fatal(e)
	}
	alt, e := c.LoadDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	// All existing animals, including the production capy, are unchanged at every tick.
	for i, b := range alt.TownAnimals.Animals {
		a := base.TownAnimals.Animals[i]
		al := &base.TownAnimals.Looks[a.LookIndex()]
		bl := &alt.TownAnimals.Looks[b.LookIndex()]
		for tick := 0; tick < Day*TownLifeTicksPerMinute; tick++ {
			p, ok := yardPose(&a, al, tick)
			q, qok := yardPose(&b, bl, tick)
			if ok != qok || p != q {
				t.Fatalf("existing actor %s changed at %d", a.ID, tick)
			}
		}
	}
	reg := c.Active()
	var a *c.YardAnimal
	for i := range reg.TownAnimals.Animals {
		if reg.TownAnimals.Animals[i].ID == "frog-pond-bank" {
			a = &reg.TownAnimals.Animals[i]
		}
	}
	if a == nil {
		t.Fatal("missing production frog")
	}
	if len(d.Animals) != 8 || len(d.Looks) != 8 {
		t.Fatal("legacy/capy count changed")
	}
	l := &reg.TownAnimals.Looks[a.LookIndex()]
	type expected struct {
		clip   string
		column int
	}
	var loop []expected
	for _, b := range []struct {
		clip                 string
		repeat, count, ticks int
	}{{"idle", 8, 2, 18}, {"croak", 1, 8, 8}, {"idle", 3, 2, 18}, {"catch-fly", 1, 10, 6}} {
		for repeat := 0; repeat < b.repeat; repeat++ {
			for col := 0; col < b.count; col++ {
				for n := 0; n < b.ticks; n++ {
					loop = append(loop, expected{b.clip, col})
				}
			}
		}
	}
	if len(loop) != 520 {
		t.Fatal(len(loop))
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
		want := loop[elapsed%len(loop)]
		if elapsed >= (dusk-dawn)/len(loop)*len(loop) {
			want = expected{"idle", (tick / 18) % 2}
		}
		if p.Clip != want.clip || p.Column != want.column || p.X != 1864 || p.Y != 504 || !p.LandStatic || p.WaterStatic || p.Moving || p.Flip {
			t.Fatal("exact land pose", tick, p, want)
		}
	}
	s.Minutes = 820
	s.Player = At(31, 116).Center()
	if !s.Fits(s.Player) {
		t.Fatal("ambient blocked player sole")
	}
	before, _ := json.Marshal(s)
	for i := 0; i < 120; i++ {
		s.TownAnimals(i)
		s.TownLife(i, false)
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("queries touched save")
	}
}
