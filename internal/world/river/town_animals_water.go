package river

import c "cozyfarm.local/golang/content/river"

func waterYardPose(a *c.YardAnimal, l *c.YardLook, tick int) (YardPose, bool) {
	if a.Water == nil || len(a.Water.Sequence) == 0 {
		return YardPose{}, false
	}
	open, close := a.Visibility()
	start, end := open*TownLifeTicksPerMinute, close*TownLifeTicksPerMinute
	if tick < start || tick >= end {
		return YardPose{}, false
	}
	p := YardPose{ID: a.ID, Look: a.LookIndex(), WaterStatic: true, X: float64(a.Water.Anchor[1]*Tile + 8), Y: float64(a.Water.Anchor[0]*Tile + 8)}
	period := 0
	for _, b := range a.Water.Sequence {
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
	first := a.Water.Sequence[0].Clip
	if elapsed < 0 || elapsed >= (end-aligned)/period*period {
		p.Clip = first
		clip := l.Clips[first]
		p.Column = (tick / clip.Ticks) % clip.Count
		return p, true
	}
	phase := elapsed % period
	for _, b := range a.Water.Sequence {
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
