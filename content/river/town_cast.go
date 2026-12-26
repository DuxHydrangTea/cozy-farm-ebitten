package rivercontent

import (
	"fmt"
	"slices"
	"strings"
)

// Motion rows are [south,east,north]; west mirrors the authored east frame.
// A second row can continue a cast with its native reel, without inserting
// a blank ninth frame. Every body/garment/tool is chosen by editable paths.
type TownMotion struct {
	Rows       [3]int  `json:"rows"`
	Counts     [3]int  `json:"counts"`
	NextRows   *[3]int `json:"next_rows,omitempty"`
	NextCounts *[3]int `json:"next_counts,omitempty"`
}
type TownRig struct {
	ID      string                `json:"id"`
	Size    [2]int                `json:"size"`
	Motions map[string]TownMotion `json:"motions"`
}
type TownCostume struct {
	Asset       string `json:"asset"`
	Rig         string `json:"rig"`
	BehindNorth bool   `json:"behind_north,omitempty"`
}
type TownLook struct {
	ID     string        `json:"id"`
	Layers []TownCostume `json:"layers"`
}
type TownWork struct {
	Dwell  int    `json:"dwell_ticks,omitempty"`
	Motion string `json:"motion"`
	At     [2]int `json:"at"`
	Target [2]int `json:"target"`
	Site   string `json:"site"` // a named noncommercial prop, or the physical water surface
	Hours  [2]int `json:"hours"`
}
type TownNightOutfit struct {
	Idle string `json:"idle"`
	Walk string `json:"walk"`
}

func (m TownMotion) Length(face int) int {
	v := m.Counts[face]
	if m.NextCounts != nil {
		v += m.NextCounts[face]
	}
	return v
}
func (m TownMotion) Frame(face, index int) (row, col int) {
	n := m.Counts[face]
	if index < n {
		return m.Rows[face], index
	}
	return (*m.NextRows)[face], index - n
}
func (d *TownLifeDocument) Rig(id string) *TownRig {
	for i := range d.Rigs {
		if d.Rigs[i].ID == id {
			return &d.Rigs[i]
		}
	}
	return nil
}
func (d *TownLifeDocument) Look(id string) *TownLook {
	for i := range d.Looks {
		if d.Looks[i].ID == id {
			return &d.Looks[i]
		}
	}
	return nil
}
func (d *TownLifeDocument) UsedMotions(id string) []string {
	keys := []string{"idle", "walk"}
	for _, r := range d.Routines {
		if r.Look != id {
			continue
		}
		for _, w := range r.Work {
			keys = append(keys, w.Motion)
		}
		if r.Night != nil {
			keys = append(keys, r.Night.Idle, r.Night.Walk)
		}
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}
func validateTownCast(d *TownLifeDocument, t *TownSpec) error {
	if len(d.Rigs) > 32 || len(d.Looks) > 32 {
		return fmt.Errorf("town life: at most 32 motion rigs and 32 looks")
	}
	ids := map[string]bool{}
	for _, g := range d.Rigs {
		if !validID(g.ID) || ids[g.ID] || g.Size[0] < 64 || g.Size[1] < 64 || g.Size[0]%64 != 0 || g.Size[1]%64 != 0 || g.Size[0] > 768 || g.Size[1] > 4096 || len(g.Motions) < 1 || len(g.Motions) > 24 {
			return fmt.Errorf("rig %q: invalid ID, dimensions or motion count", g.ID)
		}
		ids[g.ID] = true
		for key, m := range g.Motions {
			if !validID(key) || (m.NextRows == nil) != (m.NextCounts == nil) {
				return fmt.Errorf("rig %s: invalid motion %s", g.ID, key)
			}
			ok := func(row, n int) bool { return row >= 0 && row < g.Size[1]/64 && n >= 1 && n <= g.Size[0]/64 }
			for face := 0; face < 3; face++ {
				if !ok(m.Rows[face], m.Counts[face]) || m.NextRows != nil && !ok((*m.NextRows)[face], (*m.NextCounts)[face]) {
					return fmt.Errorf("rig %s.%s: frame outside declared native sheet", g.ID, key)
				}
			}
		}
	}
	declared := map[string]bool{}
	poseBudget := 0
	stampBudget := 0
	for _, look := range d.Looks {
		if !validID(look.ID) || declared[look.ID] || len(look.Layers) < 1 || len(look.Layers) > 9 {
			return fmt.Errorf("look %s: invalid/duplicate ID or too many layers", look.ID)
		}
		declared[look.ID] = true
		for _, p := range look.Layers {
			if !validAssetPath(p.Asset) || !strings.HasSuffix(p.Asset, ".png") || !(strings.HasPrefix(p.Asset, "Player/") || strings.HasPrefix(p.Asset, "NPCs (Premade)/")) || d.Rig(p.Rig) == nil {
				return fmt.Errorf("look %s: invalid humanoid layer or rig %s", look.ID, p.Rig)
			}
		}
		base := d.Rig(look.Layers[0].Rig)
		for _, key := range d.UsedMotions(look.ID) {
			clip, ok := base.Motions[key]
			if !ok {
				return fmt.Errorf("look %s: missing body motion %s", look.ID, key)
			}
			for dir := 0; dir < 3; dir++ {
				poseBudget += clip.Length(dir)
				stampBudget += clip.Length(dir) * len(look.Layers)
			}
			for _, part := range look.Layers[1:] {
				if m, ok := d.Rig(part.Rig).Motions[key]; ok {
					for dir := 0; dir < 3; dir++ {
						if m.Length(dir) != clip.Length(dir) {
							return fmt.Errorf("look %s: %s motion frame count differs by layer", look.ID, key)
						}
					}
				}
			}
		}
	}
	if poseBudget > 3200 || stampBudget > 7000 {
		return fmt.Errorf("town cast exceeds 3200 baked native poses")
	}
	for _, r := range d.Routines {
		if r.Look != "" && !declared[r.Look] || r.Look == "" && (len(r.Work) > 0 || r.Night != nil) {
			return fmt.Errorf("resident %s: missing registered look", r.ResidentID)
		}
		if len(r.Work) > 4 {
			return fmt.Errorf("resident %s has too many stations", r.ResidentID)
		}
		if r.Night != nil && (!validID(r.Night.Idle) || !validID(r.Night.Walk)) {
			return fmt.Errorf("resident %s: unknown night pose", r.ResidentID)
		}
		for _, w := range r.Work {
			if w.Dwell < 0 || w.Dwell > 540 || r.Role != "ambient" || !validID(w.Motion) || w.Hours[0] < 0 || w.Hours[1] > 1440 || w.Hours[1] <= w.Hours[0] || !townIn(w.At, t.Rows, t.Cols) || !townIn(w.Target, t.Rows, t.Cols) {
				return fmt.Errorf("resident %s: invalid contextual work", r.ResidentID)
			}
			dy, dx := w.Target[0]-w.At[0], w.Target[1]-w.At[1]
			if max(dx, -dx)+max(dy, -dy) != 1 {
				return fmt.Errorf("resident %s: face the adjacent work target", r.ResidentID)
			}
			var home [2]int
			for _, p := range t.Residents {
				if p.ID == r.ResidentID {
					home = p.Cell
				}
			}
			stops := w.At == home
			if r.Walk != nil {
				for _, p := range r.Walk.Stops {
					if [2]int{home[0] + p[0], home[1] + p[1]} == w.At {
						stops = true
					}
				}
			}
			if r.Walk != nil && len(r.Walk.Phases) != 0 {
				stops = false
				for _, phase := range r.Walk.Phases {
					if max(phase.Hours[0], w.Hours[0]) >= min(phase.Hours[1], w.Hours[1]) {
						continue
					}
					stops = stops || w.At == home
					for _, point := range phase.Stops {
						stops = stops || [2]int{home[0] + point[0], home[1] + point[1]} == w.At
					}
				}
			}
			if !stops {
				return fmt.Errorf("resident %s: station not a real dwelling stop", r.ResidentID)
			}
			found := false
			for _, fixture := range t.Fixtures {
				if fixture.ID == w.Site && fixture.Service == "none" {
					f := fixture.Cell
					if max(f[0]-w.Target[0], w.Target[0]-f[0]) <= 2 && max(f[1]-w.Target[1], w.Target[1]-f[1]) <= 2 {
						found = true
					}
				}
			}
			if w.Site == "terrain.water" {
				found = townWorkWater(t, w.Target)
			}
			if !found {
				return fmt.Errorf("resident %s: missing or distant station %s at %v", r.ResidentID, w.Site, w.Target)
			}
		}
	}
	return nil
}
func townWorkWater(t *TownSpec, p [2]int) bool { _, wet := t.WaterMask(p[0], p[1]); return wet }
