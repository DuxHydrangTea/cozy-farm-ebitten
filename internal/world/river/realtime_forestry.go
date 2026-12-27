package river

import (
	"fmt"
	"math"
)

// TreeGrowMinutes is the full ideal logical-minute cycle. Legacy entries are
// dawn-based, so this legacy value is descriptive only (not an ETA).
func (s *State) TreeGrowMinutes(species string) int {
	sp, ok := treeSpecies(species)
	if !ok {
		return 0
	}
	if s.RealtimeRules == nil {
		return sp.GrowDays * Day
	}
	switch species {
	case "tree.oak":
		return s.RealtimeRules.OakGrowMinutes
	case "tree.birch":
		return s.RealtimeRules.BirchGrowMinutes
	case "tree.spruce":
		return s.RealtimeRules.SpruceGrowMinutes
	}
	return 0
}
func (s *State) canPlantTreeTimer(sp TreeSpecies) bool {
	if s.RealtimeRules == nil {
		return careDay(s.Minutes) <= careDay(math.MaxInt32)-sp.GrowDays
	}
	total := s.TreeGrowMinutes(sp.ID)
	return total >= 2 && int64(s.Minutes)+int64(total)+1 <= math.MaxInt32
}

// RebaseRealtimeTrees converts old absolute dawn milestones to minute
// milestones while retaining initial/canopy/mature phase and phase-local
// elapsed proportion. Rounding remaining time up never grants an early
// transition. Preserve IDs, old dawn provenance and damage, and rebase the
// planting timestamp to the newly aligned logical clock.
func (s *State) RebaseRealtimeTrees(oldMinute int) error {
	if s.RealtimeRules == nil {
		return nil
	}
	type change struct {
		i    int
		meta PlantedTreeMeta
	}
	var changes []change
	now := int64(s.Minutes)
	old := int64(oldMinute)
	for i, o := range s.Objects {
		if o.PlantedTree == nil {
			continue
		}
		p := *o.PlantedTree
		total := int64(s.TreeGrowMinutes(o.TypeID))
		if total < 2 {
			return fmt.Errorf("invalid tree migration duration")
		}
		first := (total + 1) / 2
		second := total - first
		oldMid := int64(p.MidDawn)*Day + 360
		oldMature := int64(p.MatureDawn)*Day + 360
		if oldMid <= int64(p.PlantedMinute) || oldMature <= oldMid || old < int64(p.PlantedMinute) {
			return fmt.Errorf("invalid tree migration milestones")
		}
		remain := func(oldRemaining, oldDuration, newDuration int64) int64 {
			return (oldRemaining*newDuration + oldDuration - 1) / oldDuration
		}
		var mid, mature int64
		switch {
		case old < oldMid:
			mid = now + remain(oldMid-old, oldMid-int64(p.PlantedMinute), first)
			mature = mid + second
		case old < oldMature:
			left := remain(oldMature-old, oldMature-oldMid, second)
			mid = max(1, now-(second-left))
			mature = now + left
		default:
			mature = now
			mid = max(1, mature-second)
		}
		if s.Realtime != nil && s.Realtime.AppliedUnix%60 != 0 {
			if old < oldMid {
				mid++
			}
			if old < oldMature {
				mature++
			}
		}
		if mid <= 0 || mature <= mid || mature > math.MaxInt32 {
			return fmt.Errorf("unrepresentable tree migration thresholds")
		}
		planted := max(0, now-(old-int64(p.PlantedMinute)))
		// A previously nonreturnable tree cannot become returnable by alignment.
		if careDay(oldMinute) == careDay(p.PlantedMinute) && careDay(int(planted)) != careDay(s.Minutes) {
			planted = max(0, int64(careDay(s.Minutes))*Day+360)
		} else if careDay(oldMinute) != careDay(p.PlantedMinute) && careDay(int(planted)) == careDay(s.Minutes) {
			planted = max(0, int64(careDay(s.Minutes))*Day+359)
		}
		// Mature milestones are canonical; the old planted minute is only an
		// aligned provenance and must not lie exactly at/after the mature time.
		planted = min(planted, mature-1)
		p.PlantedMinute = int(planted)
		p.MidMinute, p.MatureMinute = int(mid), int(mature)
		changes = append(changes, change{i, p})
	}
	for _, ch := range changes {
		p := ch.meta
		s.Objects[ch.i].PlantedTree = &p
	}
	return nil
}
