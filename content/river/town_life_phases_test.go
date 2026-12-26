package rivercontent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func phaseTestRoutine(t *testing.T) (*Registry, *TownWalk) {
	t.Helper()
	b, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	w := b.TownLife.Routines[2].Walk // Thảo's existing route is audited against the map.
	w.Phases = []TownWalkPhase{
		{Hours: [2]int{w.Open, 810}, Stops: [][2]int{{2, 0}}, Dwell: []int{90}, Activity: "morning-stroll"},
		{Hours: [2]int{810, w.Close}, Stops: append([][2]int(nil), w.Stops...), Activity: "afternoon-visit"},
	}
	return b, w
}
func TestTownLifePhasesContentAndLegacy(t *testing.T) {
	b, w := phaseTestRoutine(t)
	if err := validateTownLife(&b.TownLife, &b.Town, b.Terrain.PlayerSole); err != nil {
		t.Fatal(err)
	}
	for _, p := range w.Phases {
		if p.Period() <= 0 || p.Period()%TownLifeSlotTicks != 0 {
			t.Fatal("period not aligned", p)
		}
		for _, s := range p.segments {
			if s.From != s.To && s.Start/TownLifeSlotTicks != (s.End-1)/TownLifeSlotTicks {
				t.Fatal("mid-leg pause", s)
			}
		}
	}
	// Load through the real strict document decoder, not merely a mutated registry.
	dir := t.TempDir()
	testDocuments(t, dir)
	data, err := json.Marshal(b.TownLife)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "town-life.v1.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := LoadDir(dir)
	if err != nil || r.TownLife.Routines[2].Walk.Phases[0].Period() != w.Phases[0].Period() {
		t.Fatal("phases lost on strict reload", err)
	}
	legacy, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	if len(legacy.TownLife.Routines[2].Walk.Phases) != 0 {
		t.Fatal("legacy gained phantom phase")
	}
	if legacy.Digest() == r.Digest() {
		t.Fatal("different scheduled content shares digest")
	}
}
func TestTownLifePhaseValidatorRejectsInvalidWindowsRoutesAndDwell(t *testing.T) {
	for _, tc := range []struct {
		name string
		bad  func(*TownWalk)
	}{
		{"gap", func(w *TownWalk) { w.Phases[1].Hours[0]++ }},
		{"overlap", func(w *TownWalk) { w.Phases[1].Hours[0]-- }},
		{"short", func(w *TownWalk) { w.Phases[0].Hours[1] = w.Open + 89; w.Phases[1].Hours[0] = w.Open + 89 }},
		{"outside", func(w *TownWalk) { w.Phases[1].Hours[1]++ }},
		{"uncovered", func(w *TownWalk) { w.Phases[1].Hours[1]-- }},
		{"bad-id", func(w *TownWalk) { w.Phases[0].Activity = "" }},
		{"diagonal", func(w *TownWalk) { w.Phases[0].Stops[0] = [2]int{1, 1} }},
		{"cross-facade", func(w *TownWalk) { w.Phases[0].Stops[0] = [2]int{-4, 0} }},
		{"leg-over-slot", func(w *TownWalk) { w.Phases[0].Stops[0] = [2]int{0, 10} }},
		{"home-as-stop", func(w *TownWalk) { w.Phases[0].Stops[0] = [2]int{0, 0} }},
		{"dwell-count", func(w *TownWalk) { w.Phases[0].Dwell = []int{90, 90} }},
		{"dwell-outside", func(w *TownWalk) { w.Phases[0].Dwell = []int{541} }},
		{"too-many", func(w *TownWalk) { w.Phases = append(w.Phases, w.Phases[0], w.Phases[0], w.Phases[0]) }},
		{"no-complete-tour", func(w *TownWalk) {
			w.Phases[0].Hours[1] = w.Open + 90
			w.Phases[1].Hours[0] = w.Open + 90
			w.Phases[0].Stops = nil
			w.Phases[0].Dwell = nil
			for i := range 15 {
				p := [2]int{2, 0}
				if i%2 != 0 {
					p = [2]int{2, -5}
				}
				w.Phases[0].Stops = append(w.Phases[0].Stops, p)
				w.Phases[0].Dwell = append(w.Phases[0].Dwell, 540)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, w := phaseTestRoutine(t)
			tc.bad(w)
			if err := validateTownLife(&b.TownLife, &b.Town, b.Terrain.PlayerSole); err == nil {
				t.Fatal("invalid phase accepted")
			}
		})
	}
}
