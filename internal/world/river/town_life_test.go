package river

import (
	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	"encoding/json"
	"testing"
)

func lifeTown(t *testing.T) *State {
	t.Helper()
	s := New()
	s.Player = FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("real town portal not reachable")
	}
	return s
}
func TestTownLifeActualStreetAndClockBudget(t *testing.T) {
	s := lifeTown(t)
	var seen [7]bool
	var moved map[string]bool = map[string]bool{}
	const step = 19
	previous := map[string]world.Vec{}
	for tick := 0; tick < Day*TownLifeTicksPerMinute; tick += step {
		s.Minutes = tick / TownLifeTicksPerMinute
		f := s.TownLife(tick%TownLifeTicksPerMinute, true)
		if !f.Enabled || f.Count < 2 || f.Count > len(f.Actors) {
			t.Fatalf("invalid cast at %d: %d", tick, f.Count)
		}
		names := map[string]bool{}
		movers, voices := 0, 0
		for j := 0; j < f.Count; j++ {
			a := f.Actors[j]
			if names[a.ID] || a.Opacity <= 0 || a.Opacity > 1 || a.Column < 0 || a.Column > 5 || !townSweep(a.Pos, a.Pos) {
				t.Fatalf("bad actor at %d: %+v", tick, a)
			}
			names[a.ID] = true
			seen[a.Skin] = true
			if p, ok := previous[a.ID]; ok {
				if world.Dist2(a.Pos, p) > float64(step*step)*0.16+0.0001 || !townEdge(p, a.Pos) {
					t.Fatalf("jump or blocked path: %s at %d: %+v -> %+v", a.ID, tick, p, a.Pos)
				}
			}
			previous[a.ID] = a.Pos
			if a.Moving {
				movers++
				if a.Merchant {
					t.Fatal("merchant left")
				}
				if s.Minutes >= 720 && s.Minutes < 729 {
					moved[a.ID] = true
				}
			}
			if a.Line != "" {
				voices++
				if a.Moving || s.Minutes%15 > 1 || world.Dist2(s.Player, a.Pos) > 48*48 {
					t.Fatal("out-of-window/moving/distant speech")
				}
			}
		}
		if movers > 8 || voices > 1 || !names["lien"] || !names["hai"] {
			t.Fatalf("cap/merchant at %d", tick)
		}
		if s.Minutes == 720 && f.Count != len(c.Active().Town.Residents) {
			t.Fatal("midday missing people")
		}
		if s.Minutes == 1320 && f.Count >= len(c.Active().Town.Residents) {
			t.Fatal("all residents still outside at night")
		}
		for id := range previous {
			if !names[id] {
				delete(previous, id)
			}
		}
	}
	for _,id:=range []string{"nam","thao","hoa","binh","son"}{if !moved[id]{
		t.Fatal("original plaza walkers lost their midday routes", moved)
 }}
	for _, v := range seen {
		if !v {
			t.Fatal("missing distinctive skin")
		}
	}
}
func TestTownLifeReadOnlyPauseSaveAndNoninteractive(t *testing.T) {
	s := lifeTown(t)
	s.Minutes = 720
	residents := c.Active().Town.Residents
	for _, n := range residents {
		if n.ID == "lien" {
			s.Player = townCell(n.Cell).Center()
		}
	}
	bytes, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	a, b := s.TownLife(20, true), s.TownLife(20, false)
	text := 0
	for i := 0; i < a.Count; i++ {
		if a.Actors[i].Line != "" {
			text++
			a.Actors[i].Line = ""
		}
	}
	if text != 1 || a != b {
		t.Fatal("menu must silence only the nearby idle voice and preserve the frame")
	}
	if s.TownLife(20, true) != s.TownLife(20, true) {
		t.Fatal("nondeterministic")
	}
	var copy State
	if err = json.Unmarshal(bytes, &copy); err != nil {
		t.Fatal(err)
	}
	if copy.TownLife(20, false) != b {
		t.Fatal("reload changed world-clock projection")
	}
	after, _ := json.Marshal(s)
	if string(bytes) != string(after) {
		t.Fatal("sampling touched saved state")
	}
	for _, n := range residents {
		if !c.Active().TownLife.Passive(n.ID) {
			continue
		}
		s.Player = townCell(n.Cell).Center()
		if s.NearbyResident() == n.ID {
			t.Fatal("passive resident stole interaction at its authored home", n.ID)
		}
	}
	s.Minutes = 720
	s.Player = TownExit().Center()
	if !s.TryTravel() || s.InTown() || s.TownLife(5, true).Enabled {
		t.Fatal("town life leaked to farm")
	}
}

// A big plaza must read as shared public space from the street, not merely
// house a looping walker. Sample real trajectories on its actual paved cells.
func TestTownLifeTwoNeighboursMeetAtFountain(t *testing.T) {
	s := lifeTown(t)
	town := &c.Active().Town
	var center world.Vec
	for _, f := range town.Fixtures {
		if f.ID == "square-fountain" {
			center = townCell(f.Cell).Center()
		}
	}
	if center == (world.Vec{}) {
		t.Fatal("missing authored fountain")
	}
	paved := func(v world.Vec) bool {
		p := Locate(v)
		kind := "grass"
		for _, g := range town.Ground {
			a := g.Rect
			if p.Row >= a[0] && p.Row < a[0]+a[2] && p.Col >= a[1] && p.Col < a[1]+a[3] {
				kind = g.Kind
			}
		}
		return kind == "plaza"
	}
	visited := map[string]bool{}
	met := -1
	paused := false
	for m := 9 * 60; m < 17*60; m++ {
		s.Minutes = m
		for sub := 0; sub < TownLifeTicksPerMinute; sub += 12 {
			count := 0
			f := s.TownLife(sub, false)
			for _, a := range f.Actors[:f.Count] {
				if a.Merchant || !paved(a.Pos) || world.Dist2(center, a.Pos) > 64*64 {
					continue
				}
				if a.Moving {
					count++
					visited[a.ID] = true
				} else if a.ID == "nam" {
					paused = true
				}
			}
			if count >= 2 && met < 0 {
				met = m
			}
		}
	}
	if !visited["nam"] || !visited["binh"] || met < 0 || !paused {
		t.Fatalf("missing distinct plaza trajectories/shared walking/dwell: %v at %d, dwell %v", visited, met, paused)
	}
	t.Logf("two walkers together on authored plaza within four native cells of fountain at %02d:%02d", met/60, met%60)
}
