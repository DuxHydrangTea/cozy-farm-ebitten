package river

import (
	c "cozyfarm.local/golang/content/river"
	"testing"
)

func TestHouseholdersUseAuthoredJobsAndWardrobe(t *testing.T) {
	s := lifeTown(t)
	d := &c.Active().TownLife
	if len(d.Looks) != 20 || len(d.Routines) != 20 {
		t.Fatal("unexpected cast size", len(d.Looks), len(d.Routines))
	}
	appearances := map[string]bool{}
	for _, r := range d.Routines {
		if d.Look(r.Look) == nil || appearances[r.Look] {
			t.Fatal("missing or duplicate role look", r.ResidentID)
		}
		appearances[r.Look] = true
	}
	wanted := map[string]bool{"cuong:chop": false, "khoa:chip": false, "tu:till": false, "tu:water": false, "duc:fish": false, "van:tend": false, "loc:lantern-walk": false, "loc:lantern-idle": false, "phuc:torch-walk": false, "phuc:torch-idle": false}
	for tick := 360 * TownLifeTicksPerMinute; tick < 1380*TownLifeTicksPerMinute; tick += 29 {
		s.Minutes = tick / TownLifeTicksPerMinute
		f := s.TownLife(tick%TownLifeTicksPerMinute, false)
		for _, a := range f.Actors[:f.Count] {
			key := a.ID + ":" + a.Motion
			if _, ok := wanted[key]; !ok {
				continue
			}
			wanted[key] = true
			for _, r := range d.Routines {
				if r.ResidentID != a.ID {
					continue
				}
				for _, job := range r.Work {
					if job.Motion != a.Motion {
						continue
					}
					if a.Moving || a.Pos != townCell(job.At).Center() || s.Minutes < job.Hours[0] || s.Minutes >= job.Hours[1] {
						t.Fatalf("%s performed away from its station or outside hours", key)
					}
					facing := "south"
					if job.Target[0] < job.At[0] {
						facing = "north"
					} else if job.Target[1] > job.At[1] {
						facing = "east"
					} else if job.Target[1] < job.At[1] {
						facing = "west"
					}
					if a.Facing != facing {
						t.Fatalf("%s: %s faces away from station", key, a.Facing)
					}
				}
			}
		}
	}
	for k, seen := range wanted {
		if !seen {
			t.Errorf("unreachable scheduled pose %s", k)
		}
	}
}
