package river

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
)

func TestTownLifePhasesActualRegistryProjection(t *testing.T) {
	base := c.Active()
	dir := t.TempDir()
	for _, name := range []string{"objects.v1.json", "trees.v1.json", "terrain.v1.json", "town.v1.json", "town-life.v1.json", "town-animals.v1.json", "interior.v1.json"} {
		p, err := os.ReadFile(filepath.Join("../../../content/river", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), p, 0600); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "town-life.v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var d c.TownLifeDocument
	if err = json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	w := d.Routines[2].Walk
	w.Phases = []c.TownWalkPhase{
		{Hours: [2]int{w.Open, 810}, Stops: [][2]int{{2, 0}}, Dwell: []int{90}, Activity: "morning-stroll"},
		{Hours: [2]int{810, w.Close}, Stops: append([][2]int(nil), w.Stops...), Activity: "afternoon-visit"},
	}
	// A real phased craftsman must still perform his registered work
	// during the validated narrow time window, not merely visit the cell.
	for i := range d.Routines {
		r := &d.Routines[i]
		if r.ResidentID != "cuong" {
			continue
		}
		w := r.Walk
		r.Work[0].Hours = [2]int{430, 460}
		w.Phases = []c.TownWalkPhase{
			{Hours: [2]int{w.Open, 750}, Stops: append([][2]int(nil), w.Stops...), Activity: "morning-work"},
			{Hours: [2]int{750, w.Close}, Stops: append([][2]int(nil), w.Stops...), Activity: "afternoon-work"},
		}
	}
	data, err = json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "town-life.v1.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	alt, err := c.LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Activate(alt); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.Activate(base); err != nil {
			t.Fatal(err)
		}
	})
	s := lifeTown(t)
	reg := c.Active()
	n := reg.Town.Residents[reg.TownLife.ResidentIndex(2)]
	w = reg.TownLife.Routines[2].Walk
	home := townCell(n.Cell).Center()
	seen := map[int]bool{}
	waypoints := func(p world.Vec) bool {
		if world.Dist2(p, home) < 1e-8 {
			return true
		}
		for _, ph := range w.Phases {
			for _, q := range ph.Stops {
				at := world.Vec{X: home.X + float64(q[1]*Tile), Y: home.Y + float64(q[0]*Tile)}
				if world.Dist2(at, p) < 1e-8 {
					return true
				}
			}
		}
		return false
	}
	var previous world.Vec
	visible := false
	for tick := w.Open * TownLifeTicksPerMinute; tick <= w.Close*TownLifeTicksPerMinute; tick++ {
		s.Minutes = tick / TownLifeTicksPerMinute
		a := routinePose(n, &reg.TownLife.Routines[2], s.Minutes, tick%TownLifeTicksPerMinute)
		if a.Opacity <= 0 {
			visible = false
			continue
		}
		if !townSweep(a.Pos, a.Pos) {
			t.Fatalf("invalid feet %v", a)
		}
		if visible && (math.Sqrt(world.Dist2(a.Pos, previous)) > 0.400001 || !townEdge(previous, a.Pos)) {
			t.Fatalf("jump/blocked %d %+v → %+v", tick, previous, a.Pos)
		}
		previous, visible = a.Pos, true
		if tick/c.TownLifeSlotTicks%3 != w.Slot && (a.Moving || !waypoints(a.Pos)) {
			t.Fatalf("paused in middle of a leg at %d: %+v", tick, a)
		}
		if s.Minutes == 810 && world.Dist2(a.Pos, home) > 1e-8 {
			t.Fatal("phase boundary not home")
		}
		if world.Dist2(a.Pos, home) > 1e-8 {
			seen[s.Minutes/810] = true
		}
	}
	if len(seen) != 2 {
		t.Fatal("both phases must be exercised", seen)
	}
	workSeen := false
	for tick := 430 * TownLifeTicksPerMinute; tick < 460*TownLifeTicksPerMinute; tick++ {
		s.Minutes = tick / TownLifeTicksPerMinute
		f := s.TownLife(tick%TownLifeTicksPerMinute, false)
		for _, p := range f.Actors[:f.Count] {
			if p.ID == "cuong" && p.Motion == "chop" {
				if p.Moving || p.Pos != At(22, 57).Center() || p.Facing != "north" {
					t.Fatal("actual work pose mismatch", p)
				}
				workSeen = true
			}
		}
	}
	if !workSeen {
		t.Fatal("validated narrow window did not produce actual work")
	}
	s.Minutes = 825
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	f := s.TownLife(77, false)
	if f != s.TownLife(77, false) {
		t.Fatal("sampler nondeterministic")
	}
	for i := range 120 {
		s.TownLife(i, true)
	}
	z, err := json.Marshal(s)
	if err != nil || !bytes.Equal(b, z) {
		t.Fatal("sampling wrote save state", err)
	}
	var reload State
	if err = json.Unmarshal(b, &reload); err != nil || reload.TownLife(77, false) != f {
		t.Fatal("save reload changed pose", err)
	}
}
