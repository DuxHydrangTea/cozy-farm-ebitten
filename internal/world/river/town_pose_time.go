package river

import "math"

// TownPoseTime is a read-only visual sample of the settled farm clock.
// Legacy minutes contain 120 animation ticks; realtime uses 60 ticks per
// actual second (3600 per wall minute). Route/clip/slot durations stay in
// animation ticks; authored opening hours remain farm clock minutes.
type TownPoseTime struct {
	subtick  int
	realtime bool
}

func LegacyTownPoseTime(subtick int) TownPoseTime {
	return TownPoseTime{subtick: min(max(subtick, 0), TownLifeTicksPerMinute-1)}
}
func RealtimeTownPoseTime(secondWithinMinute float64) TownPoseTime {
	if math.IsNaN(secondWithinMinute) || secondWithinMinute < 0 {
		secondWithinMinute = 0
	}
	// Clamp rather than wrapping to a minute the settled state hasn't reached.
	if secondWithinMinute >= 60 {
		secondWithinMinute = math.Nextafter(60, 0)
	}
	return TownPoseTime{subtick: min(int(secondWithinMinute*60), 3599), realtime: true}
}

// RealtimeTownCosmeticPoseTime is only for noninteractive yard sprites.
// Unlike TownPoseTime used by NPC reach and journal, the elapsed local phase
// can cross a minute while the accepted snapshot stays unchanged.
func RealtimeTownCosmeticPoseTime(secondsSinceMinute float64) TownPoseTime {
	if math.IsNaN(secondsSinceMinute) || secondsSinceMinute < 0 {
		secondsSinceMinute = 0
	}
	return TownPoseTime{subtick: int(min(float64(Day*60), secondsSinceMinute) * 60), realtime: true}
}

func (p TownPoseTime) ticksPerMinute() int {
	if p.realtime {
		return 3600
	}
	return TownLifeTicksPerMinute
}
func (p TownPoseTime) tick(minute int) int {
	return minute*p.ticksPerMinute() + p.subtick
}
func townMinuteOfDay(minute int) int {
	return (minute%Day + Day) % Day
}
