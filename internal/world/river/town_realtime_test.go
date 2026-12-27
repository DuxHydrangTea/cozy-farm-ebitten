package river

import (
	"bytes"
	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	"encoding/json"
	"math"
	"testing"
)

func TestTownRealtimeMovementClockAndSchedules(t *testing.T) {
	s := lifeTown(t)
	// Real time spans the same noon schedule while moving at native 60Hz.
	moved, motion, idle, animalsMoved, clips := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]map[int]bool{}
	prevNPC := map[string]TownLifeActor{}
	prevYard := map[string]YardPose{}
	maxNPC, maxYard := 0., 0.
	// Every 60Hz tick around all hour/phase boundaries, and a contiguous
	// 10-minute noon sample. Other hours are sampled every minute.
	for minute := 0; minute < Day; minute++ {
		s.Minutes = minute
		step := 3600
		if minute%60 == 0 || minute%60 == 59 || (minute >= 720 && minute < 730) {
			step = 1
		}
		if step != 1 {
			clear(prevNPC)
			clear(prevYard)
		}
		for tick := 0; tick < 3600; tick += step {
			// Tiny offset avoids float rounding on an exact rational tick.
			second := (float64(tick) + 0.001) / 60
			f := s.TownLifeRealtime(second, false)
			y := s.TownAnimalsRealtime(second)
			ids := map[string]bool{}
			for i := 0; i < f.Count; i++ {
				a := f.Actors[i]
				ids[a.ID] = true
				if a.Merchant && a.Moving {
					t.Fatal("merchant moving", a.ID)
				}
				if !townSweep(a.Pos, a.Pos) {
					t.Fatal("blocked actor", minute, tick, a)
				}
				if p, ok := prevNPC[a.ID]; ok {
					d := math.Sqrt(world.Dist2(a.Pos, p.Pos))
					if d > .40001 {
						t.Fatalf("NPC jump minute=%d tick=%d id=%s distance=%f", minute, tick, a.ID, d)
					}
					maxNPC = max(maxNPC, d)
					if d > 0 {
						moved[a.ID] = true
					}
				}
				if a.Moving {
					motion[a.ID] = true
				} else {
					idle[a.ID] = true
				}
				prevNPC[a.ID] = a
			}
			for id := range prevNPC {
				if !ids[id] {
					delete(prevNPC, id)
				}
			}
			clear(ids)
			for i := 0; i < y.Count; i++ {
				a := y.Poses[i]
				ids[a.ID] = true
				l := c.Active().TownAnimals.Looks[a.Look]
				if a.Column < 0 || a.Column >= l.Clips[a.Clip].Count {
					t.Fatal("bad clip", a)
				}
				if clips[a.ID] == nil {
					clips[a.ID] = map[int]bool{}
				}
				clips[a.ID][a.Column] = true
				if p, ok := prevYard[a.ID]; ok {
					d := math.Abs(a.X-p.X) + math.Abs(a.Y-p.Y)
					if d > 1.00001 {
						t.Fatalf("yard jump minute=%d tick=%d id=%s distance=%f", minute, tick, a.ID, d)
					}
					if (a.WaterStatic || a.LandStatic) && d != 0 {
						t.Fatal("static animal drift", a)
					}
					maxYard = max(maxYard, d)
					if d > 0 {
						animalsMoved[a.ID] = true
					}
				}
				prevYard[a.ID] = a
			}
			for id := range prevYard {
				if !ids[id] {
					delete(prevYard, id)
				}
			}
		}
		if step != 1 || minute+1 == 720 || (minute+1 == 730) {
			clear(prevNPC)
			clear(prevYard)
		}
	}
	for _, id := range []string{"nam", "thao", "hoa", "binh", "son"} {
		if !moved[id] || !motion[id] || !idle[id] {
			t.Fatal("missing walk/idle", id)
		}
	}
	for _, a := range c.Active().TownAnimals.Animals {
		if a.Mode != "water-static" && a.Mode != "land-static" && !animalsMoved[a.ID] {
			t.Fatal("no motion", a.ID)
		}
		if len(clips[a.ID]) < 2 {
			t.Fatal("animation did not change", a.ID)
		}
	}
	t.Logf("max NPC %.3f px/tick, yard %.3f; moved %d NPCs, %d yard animals", maxNPC, maxYard, len(moved), len(animalsMoved))
}

func TestTownRealtimePoseReachReloadAndNoWrite(t *testing.T) {
	s := lifeTown(t)
	s.Minutes = 720
	// Find an actual accessible pose of a moving resident, at a sub-second
	// different from the legacy clock. All UI reach/gift queries must agree.
	var clock TownPoseTime
	var id string
	for tick := 0; tick < 3599 && id == ""; tick += 5 {
		clock = RealtimeTownPoseTime((float64(tick) + .001) / 60)
		f := s.TownLifeAt(clock, false)
		for i := 0; i < f.Count; i++ {
			a := f.Actors[i]
			if a.Merchant || a.Opacity != 1 || !a.Moving {
				continue
			}
			profile, ok := AffinityProfile(a.ID)
			if !ok || len(profile.Likes) == 0 {
				continue
			}
			cell := Locate(a.Pos)
			for _, d := range [][2]int{{0, 0}, {1, 0}, {0, 1}, {-1, 0}, {0, -1}} {
				s.Player = cell.Add(d[0], d[1]).Center()
				if s.Fits(s.Player) && s.NearbyResidentGreetingAt(clock) == a.ID && s.NearbyResidentGreeting(0) != a.ID {
					id = a.ID
					break
				}
			}
			if id != "" {
				break
			}
		}
	}
	if id == "" {
		t.Fatal("no realtime/legacy reach witness")
	}
	if s.NearbyAffinityResidentAt(clock) != id || !s.ResidentAffinityAt(id, clock).Nearby {
		t.Fatal("reach disagrees with visible pose")
	}
	pos, ok := s.AffinityResidentPositionAt(id, clock)
	if !ok || !townNear(s.Player, pos) {
		t.Fatal("wrong visible position")
	}
	before, _ := json.Marshal(s)
	frame, yard := s.TownLifeAt(clock, false), s.TownAnimalsAt(clock)
	var loaded State
	if err := json.Unmarshal(before, &loaded); err != nil {
		t.Fatal(err)
	}
	if loaded.TownLifeAt(clock, false) != frame || loaded.TownAnimalsAt(clock) != yard || loaded.NearbyResidentGreetingAt(clock) != id {
		t.Fatal("reload changed pose")
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("read-only projection changed save")
	}
	if got, first := s.GreetResidentAt(clock); got != id || !first {
		t.Fatal("greeting wrong rendered actor", got, id)
	}
	p, _ := AffinityProfile(id)
	item := p.Likes[0]
	s.Economy.Bag[item] = 1
	ticket, err := s.PreviewAffinityGiftAt(id, item, clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitAffinityGiftAt(ticket, clock); err != nil {
		t.Fatal(err)
	}
	if s.BagQty(item) != 0 {
		t.Fatal("gift did not use exactly one item")
	}
	t.Log("actual realtime greeting/gift/reload witness", id, clock)
}
