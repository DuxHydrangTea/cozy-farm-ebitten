package river

import (
	"errors"
	"math"
)

// RealtimeSaveVersion prevents pre-1:1 clients from rewriting new timers.
const RealtimeSaveVersion = 10

// All values are logical minutes (one minute of real elapsed time in V10).
// Per-farm snapshot avoids rebalancing existing due timers mid-cycle.
// Prices/yield remain separate from duration; these are QA-only provisional values.
type RealtimeProductionRules struct {
	CropMinutes            [28]int `json:"cropMinutes"`
	OrchardRegrowMinutes   [28]int `json:"orchardRegrowMinutes"`
	HenCycleMinutes        int     `json:"henCycleMinutes"`
	CowCycleMinutes        int     `json:"cowCycleMinutes"`
	HiveCycleMinutes       int     `json:"hiveCycleMinutes"`
	OakGrowMinutes         int     `json:"oakGrowMinutes"`
	BirchGrowMinutes       int     `json:"birchGrowMinutes"`
	SpruceGrowMinutes      int     `json:"spruceGrowMinutes"`
	FishingCooldownSeconds int     `json:"fishingCooldownSeconds"`
}

func DefaultRealtimeProductionRules() RealtimeProductionRules {
	v := RealtimeProductionRules{
		CropMinutes:     [28]int{300, 360, 240, 360, 420, 540, 240, 300, 300, 300, 360, 360, 360, 420, 420, 300, 360, 300, 240, 300, 360, 540, 420, 1200, 1200, 1200, 1200, 420},
		HenCycleMinutes: 360, CowCycleMinutes: 480, HiveCycleMinutes: 360,
		OakGrowMinutes: 1080, BirchGrowMinutes: 1440, SpruceGrowMinutes: 1800, FishingCooldownSeconds: 14,
	}
	for c := CropApple; c <= CropPear; c++ {
		v.OrchardRegrowMinutes[c] = 420
	}
	return v
}
func (v RealtimeProductionRules) Validate() error {
	ok := func(n int) bool { return n >= 1 && n <= 30*Day }
	for c := Crop(0); c < cropCount; c++ {
		if !ok(v.CropMinutes[c]) || c.Orchard() && !ok(v.OrchardRegrowMinutes[c]) || !c.Orchard() && v.OrchardRegrowMinutes[c] != 0 {
			return errors.New("invalid realtime crop durations")
		}
	}
	for _, n := range []int{v.HenCycleMinutes, v.CowCycleMinutes, v.HiveCycleMinutes, v.OakGrowMinutes, v.BirchGrowMinutes, v.SpruceGrowMinutes} {
		if !ok(n) {
			return errors.New("invalid realtime duration")
		}
	}
	if v.OakGrowMinutes < 2 || v.BirchGrowMinutes < 2 || v.SpruceGrowMinutes < 2 || v.FishingCooldownSeconds < 1 || v.FishingCooldownSeconds > 600 {
		return errors.New("invalid realtime cycle")
	}
	return nil
}
func (v RealtimeProductionRules) MaxLogicalMinute() int {
	// Preserve portable headroom for recurring timers, queued workshop jobs and next dawn.
	return math.MaxInt32 - (max(30*Day, v.HenCycleMinutes, v.CowCycleMinutes, v.HiveCycleMinutes, v.OakGrowMinutes, v.BirchGrowMinutes, v.SpruceGrowMinutes) + 2)
}
func (s *State) realtimeGrowthAllowed(p *Plot) bool {
	if s.RealtimeRules == nil {
		return true
	}
	if p.FirstRealtimeGrowthMinute == 0 {
		return true
	}
	if s.Minutes+1 < p.FirstRealtimeGrowthMinute {
		return false
	}
	p.FirstRealtimeGrowthMinute = 0
	return true
}
