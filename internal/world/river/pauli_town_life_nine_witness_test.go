package river

import (
	"bytes"
	"encoding/json"
	"testing"

	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
)

func TestPauliNineNPCPhaseWitness(t *testing.T) {
	s := lifeTown(t)
	reg := c.Active()
	targets := map[string][2]int{"thao": {9, 46}, "nam": {30, 19}, "hoa": {16, 11}, "binh": {18, 23}, "son": {34, 44}, "hanh": {10, 67}, "loc": {9, 88}, "mai": {10, 65}, "tam": {33, 94}}
	startBytes, _ := json.Marshal(s)
	seen := 0
	for i, routine := range reg.TownLife.Routines {
		stand, ok := targets[routine.ResidentID]
		if !ok {
			if routine.Walk != nil && len(routine.Walk.Phases) > 0 {
				t.Fatal("unassigned phased NPC", routine.ResidentID)
			}
			continue
		}
		seen++
		t.Run(routine.ResidentID, func(t *testing.T) {
			npc := reg.Town.Residents[reg.TownLife.ResidentIndex(i)]
			w := routine.Walk
			if w == nil || len(w.Phases) != 2 || w.Phases[1].Hours[0] != 810 {
				t.Fatal("missing schema")
			}
			home := townCell(npc.Cell).Center()
			goal := At(stand[0], stand[1]).Center()
			var prior world.Vec
			var priorVisible bool
			visited, restTicks := false, 0
			morningMoving, afternoonMoving := 0, 0
			for tick := w.Open * TownLifeTicksPerMinute; tick <= w.Close*TownLifeTicksPerMinute; tick++ {
				minute, sub := tick/TownLifeTicksPerMinute, tick%TownLifeTicksPerMinute
				p := routinePose(npc, &routine, minute, sub)
				if minute == 810 && p.Pos != home {
					t.Fatalf("phase boundary away from home at %d: %v", tick, p.Pos)
				}
				if p.Opacity <= 0 {
					priorVisible = false
					continue
				}
				if !townSweep(p.Pos, p.Pos) {
					t.Fatalf("invalid sole %d %v", tick, p.Pos)
				}
				if priorVisible && (world.Dist2(p.Pos, prior) > 0.160001 || !townEdge(prior, p.Pos)) {
					t.Fatalf("jump/blocked at %d: %v -> %v", tick, prior, p.Pos)
				}
				prior, priorVisible = p.Pos, true
				if p.Moving {
					if minute < 810 {
						morningMoving++
					} else {
						afternoonMoving++
					}
					if tick/c.TownLifeSlotTicks%3 != w.Slot {
						t.Fatal("moves outside slot", tick)
					}
				}
				if minute >= 810 && p.Pos == goal && !p.Moving {
					restTicks++
					visited = true
				}
			}
			if !visited || restTicks < 420 || morningMoving == 0 || afternoonMoving == 0 {
				t.Fatal("missing planned visit/rest", stand, restTicks, morningMoving, afternoonMoving)
			}
			s.Minutes = 825
			frame := s.TownLife(77, false)
			if frame != s.TownLife(77, false) {
				t.Fatal("non deterministic")
			}
			t.Logf("exact rest at %v for %d ticks, both phases move, continuous safe path", stand, restTicks)
		})
	}
	if seen != 9 {
		t.Fatal("nine residents", seen)
	}
	var restored State
	if err := json.Unmarshal(startBytes, &restored); err != nil {
		t.Fatal(err)
	}
	restored.Minutes = 825
	if restored.TownLife(77, false) != s.TownLife(77, false) {
		t.Fatal("reload changed clock-derived frame")
	}
	compare, _ := json.Marshal(s)
	for i := 0; i < 120; i++ {
		s.TownLife(i, true)
	}
	end, _ := json.Marshal(s)
	if !bytes.Equal(end, compare) {
		t.Fatal("read-only changed state")
	}
}
