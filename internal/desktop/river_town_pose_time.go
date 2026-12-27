package desktop

import r "cozyfarm.local/golang/internal/world/river"

// The integration lane supplies realtimeVisualSecond from Update's cached
// settled time. The fallback permits standalone legacy and QA builds.
// No draw or input path reads wall time or mutates the clock.
func (g *riverGame) townPoseTime() r.TownPoseTime {
	if source, ok := any(g).(interface{ realtimeVisualSecond() (bool, float64) }); ok {
		if active, second := source.realtimeVisualSecond(); active {
			return r.RealtimeTownPoseTime(second)
		}
	}
	return r.LegacyTownPoseTime(g.frame % r.TownLifeTicksPerMinute)
}
