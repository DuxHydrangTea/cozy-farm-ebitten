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
	// The shipped companion can now contain opted-in phase data. Construct
	// a genuine old-style, no-phase companion and exercise the same decoder.
	legacySource, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	for i := range legacySource.TownLife.Routines {
		if walk := legacySource.TownLife.Routines[i].Walk; walk != nil {
			walk.Phases = nil
		}
	}
	legacyJSON, err := json.Marshal(legacySource.TownLife)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "town-life.v1.json"), legacyJSON, 0600); err != nil {
		t.Fatal(err)
	}
	legacy, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, routine := range legacy.TownLife.Routines {
		if routine.Walk != nil && len(routine.Walk.Phases) != 0 {
			t.Fatal("legacy gained phantom phase", routine.ResidentID)
		}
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

func TestTownLifePhaseWorkStationMustActuallyBeReachedDuringHours(t *testing.T) {
	for _, tc := range []struct {
		name  string
		hours [2]int
		want  bool
	}{
		{"first-minute-away", [2]int{420, 421}, false},
		{"outside-awake", [2]int{390, 420}, false},
		{"real-dwell", [2]int{430, 460}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := Bundled()
			if err != nil {
				t.Fatal(err)
			}
			var r *TownRoutine
			for i := range b.TownLife.Routines {
				if b.TownLife.Routines[i].ResidentID == "cuong" {
					r = &b.TownLife.Routines[i]
				}
			}
			if r == nil {
				t.Fatal("missing craftsman")
			}
			w := r.Walk
			r.Work[0].Hours = tc.hours
			w.Phases = []TownWalkPhase{
				{Hours: [2]int{w.Open, 750}, Stops: append([][2]int(nil), w.Stops...), Activity: "morning-work"},
				{Hours: [2]int{750, w.Close}, Stops: append([][2]int(nil), w.Stops...), Activity: "afternoon-work"},
			}
			err = validateTownLife(&b.TownLife, &b.Town, b.Terrain.PlayerSole)
			if (err == nil) != tc.want {
				t.Fatalf("window %v got %v", tc.hours, err)
			}
		})
	}
}

func TestTownLifePhaseAnalyticWorkWitnessMatchesPerTickSampling(t *testing.T) {
	home := [2]int{22, 60}
	p := TownWalkPhase{Hours: [2]int{420, 510}, Stops: [][2]int{{0, -3}, {1, -3}, {1, 0}}, Dwell: []int{13, 481, 15}, Activity: "qa-work"}
	w := TownWalk{Open: 420, Close: 510, Retire: true, Phases: []TownWalkPhase{p}}
	w.Phases[0].compile(nil, home)
	checked := 0
	for slot := 0; slot < 3; slot++ {
		w.Slot = slot
		for _, off := range [][2]int{{0, 0}, {0, -3}, {1, -3}, {1, 0}, {7, 7}} {
			for minute := 420; minute < 510; minute++ {
				job := TownWork{At: [2]int{home[0] + off[0], home[1] + off[1]}, Hours: [2]int{minute, minute + 1}}
				want := false
				for tick := minute * TownLifeTicksPerMinute; tick < (minute+1)*TownLifeTicksPerMinute; tick++ {
					if tick < w.Open*TownLifeTicksPerMinute+TownLifeFadeTicks-1 || tick >= w.Close*TownLifeTicksPerMinute-TownLifeFadeTicks+1 {
						continue
					}
					seg, phase, ok := w.Phases[0].Sample(tick, slot)
					if !ok {
						want = off == [2]int{}
					} else {
						want = seg.From == off && (seg.From == seg.To || tick/TownLifeSlotTicks%3 != slot && phase == seg.Start)
					}
					if want {
						break
					}
				}
				if got := phaseWorkWitness(&w, job, home); got != want {
					t.Fatalf("slot=%d off=%v minute=%d got=%v want=%v", slot, off, minute, got, want)
				}
				checked++
			}
		}
	}
	if checked != 1350 {
		t.Fatal(checked)
	}
}

func TestTownWalkAndPhaseWindowsRejectSignedOverflow(t *testing.T) {
	const maxInt = int(^uint(0) >> 1)
	const minInt = -maxInt - 1
	for _, tc := range []struct {
		name   string
		change func(*TownWalk)
	}{
		{"outer-wrap", func(w *TownWalk) { w.Phases = nil; w.Open = maxInt; w.Close = minInt + 90 }},
		{"phase-wrap", func(w *TownWalk) { w.Phases[0].Hours = [2]int{maxInt, minInt + 90} }},
		{"phase-below-zero", func(w *TownWalk) { w.Phases[0].Hours = [2]int{minInt, 810} }},
		{"outer-negative", func(w *TownWalk) { w.Open = minInt; w.Close = maxInt }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, w := phaseTestRoutine(t)
			tc.change(w)
			if err := validateTownLife(&r.TownLife, &r.Town, r.Terrain.PlayerSole); err == nil {
				t.Fatal("invalid time range passed")
			}
		})
	}
}
