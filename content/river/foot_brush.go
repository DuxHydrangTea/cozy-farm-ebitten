package rivercontent

import "fmt"

// Brush profiles are local presentation parameters; they are not part of a saved farm.
type BrushProfile struct {
	Tip    int `json:"tip_px"`
	Settle int `json:"settle_ms"`
	Width  int `json:"half_width_px"`
	Depth  int `json:"half_depth_px"`
}
type BrushSpec struct {
	Enabled     bool         `json:"enabled"`
	Grass       BrushProfile `json:"grass"`
	Flower      BrushProfile `json:"flower"`
	Young       BrushProfile `json:"young_crop"`
	Mature      BrushProfile `json:"mature_crop"`
	TownFlowers []string     `json:"town_flowers"`
}

func (b *BrushSpec) validate() error {
	if b == nil {
		return nil
	} // Packs predating this optional visual feature remain unchanged.
	for _, p := range []BrushProfile{b.Grass, b.Flower, b.Young, b.Mature} {
		if p.Tip < 0 || p.Tip > 4 || p.Settle < 100 || p.Settle > 400 || p.Width < 1 || p.Width > 8 || p.Depth < 1 || p.Depth > 6 {
			return fmt.Errorf("terrain.foot_brush: invalid tip (0..4), duration (100..400 ms) or root extents (1..8 by 1..6)")
		}
	}
	if len(b.TownFlowers) > 64 {
		return fmt.Errorf("terrain.foot_brush: too many town flower registrations")
	}
	seen := map[string]bool{}
	for _, s := range b.TownFlowers {
		if !validID(s) || seen[s] {
			return fmt.Errorf("terrain.foot_brush: invalid or duplicate sprite %q", s)
		}
		seen[s] = true
	}
	return nil
}
