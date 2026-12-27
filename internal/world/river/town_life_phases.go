package river

import (
	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
)

// The old projection remains the default for every unphased content pack.
// Each authored phase has a closed tour in active-slot time. At a pause
// boundary the sampled foot is exactly a waypoint, never halfway along a leg.
func townPhasedPose(a TownLifeActor, w *c.TownWalk, minute, t int, home world.Vec) TownLifeActor {
	return townPhasedPoseAt(a, w, minute, t, TownLifeTicksPerMinute, home)
}

func townPhasedPoseAt(a TownLifeActor, w *c.TownWalk, minute, t, perMinute int, home world.Vec) TownLifeActor {
	for i := range w.Phases {
		p := &w.Phases[i]
		if minute < p.Hours[0] || minute >= p.Hours[1] {
			continue
		}
		// Same authored closed tours and 6s slot schedule; only the
		// real-time bounds expand from 2s to 60s per farm minute.
		start := c.TownPhaseStart((p.Hours[0]+1)*perMinute, w.Slot)
		end := c.TownLifeActive((p.Hours[1]-1)*perMinute, w.Slot)
		elapsed := c.TownLifeActive(t, w.Slot) - start
		if p.Period() <= 0 || elapsed < 0 || elapsed >= (end-start)/p.Period()*p.Period() {
			return a
		}
		phase := elapsed % p.Period()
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
