package river

import (
	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
)

// The old projection remains the default for every unphased content pack.
// Each authored phase has a closed tour in active-slot time. At a pause
// boundary the sampled foot is exactly a waypoint, never halfway along a leg.
func townPhasedPose(a TownLifeActor, w *c.TownWalk, minute, t int, home world.Vec) TownLifeActor {
	for i := range w.Phases {
		p := &w.Phases[i]
		if minute < p.Hours[0] || minute >= p.Hours[1] {
			continue
		}
		start := c.TownPhaseStart((p.Hours[0]+1)*TownLifeTicksPerMinute, w.Slot)
		end := c.TownLifeActive((p.Hours[1]-1)*TownLifeTicksPerMinute, w.Slot)
		elapsed := c.TownLifeActive(t, w.Slot) - start
		period := p.Period()
		if period <= 0 || elapsed < 0 || elapsed >= (end-start)/period*period {
			return a
		}
		phase := elapsed % period
		seg, ok := p.SegmentAt(phase)
		if !ok {
			return a
		}
		f := float64(phase-seg.Start) / float64(seg.End-seg.Start)
		a.Pos = world.Vec{X: home.X + (float64(seg.From[1])+float64(seg.To[1]-seg.From[1])*f)*Tile, Y: home.Y + (float64(seg.From[0])+float64(seg.To[0]-seg.From[0])*f)*Tile}
		a.Facing = seg.Facing
		a.Moving = seg.From != seg.To && t/c.TownLifeSlotTicks%3 == w.Slot
		if a.Moving {
			a.Column = ((phase - seg.Start) / 7) % 6
		}
		return a
	}
	return a
}
