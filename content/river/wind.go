package rivercontent

import "fmt"

// Wind is optional in v1 packs. Missing / strength zero means legacy still art.
// Native-pixel travel and the still bottom percentage are presentation only.
type WindBend struct {
	Tip   float64 `json:"tip_px"`
	Still int     `json:"still_bottom_pct"`
}
type WindLeaves struct {
	Max      int      `json:"max_visible"`
	Interval int      `json:"interval_ticks"`
	Life     int      `json:"life_ticks"`
	Allowed  []string `json:"allowed_sprites"`
}
type WindSpec struct {
	Strength float64           `json:"strength"`
	Grass    WindBend          `json:"grass"`
	Flower   WindBend          `json:"flower"`
	Young    WindBend          `json:"young_crop"`
	Mature   WindBend          `json:"mature_crop"`
	Tree     WindBend          `json:"tree"`
	Shrub    WindBend          `json:"shrub"`
	Planter  WindBend          `json:"planter"`
	Town     map[string]string `json:"town_sprites"`
	Leaves   WindLeaves        `json:"leaves"`
}

func (w *WindSpec) validate() error {
	if w == nil {
		return nil
	}
	if !(w.Strength >= 0 && w.Strength <= 1) {
		return fmt.Errorf("terrain.wind.strength: expected 0..1")
	}
	for _, p := range []WindBend{w.Grass, w.Flower, w.Young, w.Mature, w.Tree, w.Shrub, w.Planter} {
		if !(p.Tip >= 0 && p.Tip <= 3) || p.Still < 0 || p.Still > 80 {
			return fmt.Errorf("terrain.wind: tip 0..3 and fixed bottom 0..80 percent required")
		}
	}
	if len(w.Town) > 96 {
		return fmt.Errorf("terrain.wind: too many town sprite profiles")
	}
	for s, p := range w.Town {
		if !validID(s) || (p != "tree" && p != "shrub" && p != "flower" && p != "planter") {
			return fmt.Errorf("terrain.wind.town_sprites: invalid profile for %q", s)
		}
	}
	l := w.Leaves
	if l.Max < 0 || l.Max > 5 || l.Interval < 180 || l.Interval > 3600 || l.Life < 30 || l.Life > 180 || l.Life >= l.Interval || len(l.Allowed) > 24 {
		return fmt.Errorf("terrain.wind.leaves: invalid leaf budget/cadence")
	}
	seen := map[string]bool{}
	for _, s := range l.Allowed {
		if !validID(s) || seen[s] {
			return fmt.Errorf("terrain.wind.leaves: invalid or duplicate sprite %q", s)
		}
		seen[s] = true
	}
	return nil
}
