package river

import c "cozyfarm.local/golang/content/river"

func waterYardPose(a *c.YardAnimal, l *c.YardLook, tick int) (YardPose, bool) {
	if a.Water == nil {
		return YardPose{}, false
	}
	return stationaryYardPose(a, l, tick, a.Water.Anchor, a.Water.Sequence, true)
}

func landYardPose(a *c.YardAnimal, l *c.YardLook, tick int) (YardPose, bool) {
	if a.Land == nil {
		return YardPose{}, false
	}
	return stationaryYardPose(a, l, tick, a.Land.Anchor, a.Land.Sequence, false)
}

func stationaryYardPose(a *c.YardAnimal, l *c.YardLook, tick int, anchor [2]int, sequence []c.YardWaterBeat, water bool) (YardPose, bool) {
	return stationaryYardPoseAt(a, l, tick, TownLifeTicksPerMinute, anchor, sequence, water)
}
func stationaryYardPoseAt(a *c.YardAnimal, l *c.YardLook, tick, perMinute int, anchor [2]int, sequence []c.YardWaterBeat, water bool) (YardPose, bool) {
	if len(sequence) == 0 {
		return YardPose{}, false
	}
	open, close := a.Visibility()
	start, end := open*perMinute, close*perMinute
	if tick < start || tick >= end {
		return YardPose{}, false
	}
	p := YardPose{ID: a.ID, Look: a.LookIndex(), WaterStatic: water, LandStatic: !water, X: float64(anchor[1]*Tile + 8), Y: float64(anchor[0]*Tile + 8)}
	period := 0
	for _, b := range sequence {
		clip := l.Clips[b.Clip]
		period += b.Repeats * clip.Count * clip.Ticks
	}
	if period <= 0 {
		return YardPose{}, false
	}
	// Only complete sequence laps, then hold the initial clip. No abruptly
	// truncated dive/emerge sequence at dusk, movement or new saved state.
	aligned := start + a.Delay
	elapsed := tick - aligned
	first := sequence[0].Clip
	if elapsed < 0 || elapsed >= (end-aligned)/period*period {
		p.Clip = first
		clip := l.Clips[first]
		p.Column = (tick / clip.Ticks) % clip.Count
		return p, true
	}
	phase := elapsed % period
	for _, b := range sequence {
		clip := l.Clips[b.Clip]
		dur := b.Repeats * clip.Count * clip.Ticks
		if phase >= dur {
			phase -= dur
			continue
		}
		p.Clip = b.Clip
		p.Column = (phase / clip.Ticks) % clip.Count
		return p, true
	}
	return p, false
}
