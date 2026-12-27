package river

import (
	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	"math"
)

// This projection belongs to the current world's clock, not the animation loop
// or an NPC save slot. Sampling twice has no effects on economy, pathing,
// weather RNG, time, visitors, or real interaction focus.
const TownLifeTicksPerMinute = c.TownLifeTicksPerMinute
const townLifeWalkCellTicks = c.TownLifeWalkCellTicks // 16 native px in ~0.67s at 60 Hz, never a diagonal shortcut
const townLifeSpeechTicks = 150                       // at most 2.5s in each 30s window; one nearby idle voice
type TownLifeActor struct {
	ID, Name     string
	Look, Motion string
	PoseTick     int
	Skin         int
	Pos          world.Vec
	Facing       string
	Moving       bool
	Column       int
	Line         string
	Merchant     bool
	Opacity      float64
}
type TownLifeFrame struct {
	Actors  [c.TownLifeMaxActors]TownLifeActor
	Count   int
	Enabled bool // false for a legacy town with no authored life: keep its original static art
}

func lifeIDOffset(id string) int {
	h := uint32(2166136261)
	for i := 0; i < len(id); i++ {
		h = (h ^ uint32(id[i])) * 16777619
	}
	return int(h % 1021)
}

// Integrate only the assigned third of every nine-minute world cycle. All
// residents use the same clock grid even when their shifts begin at different
// times. A shared bounded window guarantees at most two moving at once.
func lifeActive(t, slot int) int {
	return c.TownLifeActive(t, slot)
}
func routinePose(n c.TownResident, r *c.TownRoutine, minute, subtick int) TownLifeActor {
	return routinePoseAt(n, r, minute, LegacyTownPoseTime(subtick))
}
func routinePoseAt(n c.TownResident, r *c.TownRoutine, minute int, clock TownPoseTime) TownLifeActor {
	home := townCell(n.Cell).Center()
	perMinute := clock.ticksPerMinute()
	t := clock.tick(minute)
	a := TownLifeActor{ID: n.ID, Name: n.Name, Skin: n.Skin, Merchant: r.Role == "merchant", Pos: home, Facing: r.Facing, Opacity: 1,
		Column: (t/36 + lifeIDOffset(n.ID)) % 6}
	w := r.Walk
	if w == nil {
		return a
	}
	if minute < w.Open || minute >= w.Close {
		if w.Retire {
			a.Opacity = 0
		}
		return a
	}
	since, until := t-w.Open*perMinute, w.Close*perMinute-t
	const fade = c.TownLifeFadeTicks // doorway only; no snap or fade out in the middle of a route
	if w.Retire {
		a.Opacity = float64(min(fade, min(since+1, until))) / fade
	}
	if len(w.Phases) != 0 {
		return townPhasedPoseAt(a, w, minute, t, perMinute, home)
	}
	// The first/last minute is always at the home door.
	start, end := (w.Open+1)*perMinute, (w.Close-1)*perMinute
	if t <= start || t >= end {
		return a
	}
	elapsed := lifeActive(t, w.Slot) - lifeActive(start, w.Slot)
	budget := lifeActive(end, w.Slot) - lifeActive(start, w.Slot)
	offset := func(index int) world.Vec {
		if index < 0 || index >= len(w.Stops) {
			return home
		}
		p := w.Stops[index]
		return world.Vec{X: home.X + float64(p[1]*Tile), Y: home.Y + float64(p[0]*Tile)}
	}
	// Complete full tours only. Waiting when a shift closes, save/reopen,
	// changing zones or a fast-forward never jump a villager across a block.
	dwell := 48 + lifeIDOffset(n.ID)%37
	var durations, dwells [16]int
	period := 0
	for i := 0; i <= len(w.Stops); i++ {
		p, q := offset(i-1), offset(i)
		ticks := int((math.Abs(p.X-q.X)+math.Abs(p.Y-q.Y))/Tile) * townLifeWalkCellTicks
		durations[i] = ticks
		dwells[i] = dwell
		for _, w := range r.Work {
			if q == townCell(w.At).Center() {
				dwells[i] = max(dwells[i], w.Dwell)
			}
		}
		period += ticks + dwells[i]
	}
	if period == 0 || elapsed >= budget/period*period {
		return a
	}
	phase := elapsed % period
	for i := 0; i <= len(w.Stops); i++ {
		duration := durations[i]
		dwell := dwells[i]
		if phase >= duration+dwell {
			phase -= duration + dwell
			continue
		}
		from, to := offset(i-1), offset(i)
		if phase >= duration {
			a.Pos = to
			return a
		}
		dx, dy := to.X-from.X, to.Y-from.Y
		progress := float64(phase) / float64(duration)
		a.Pos = world.Vec{X: from.X + dx*progress, Y: from.Y + dy*progress}
		active := (t/(c.TownLifeSlotMinutes*TownLifeTicksPerMinute))%3 == w.Slot
		a.Moving = active
		if active {
			a.Column = (phase / 7) % 6
		}
		switch {
		case dx < 0:
			a.Facing = "west"
		case dx > 0:
			a.Facing = "east"
		case dy < 0:
			a.Facing = "north"
		default:
			a.Facing = "south"
		}
		return a
	}
	return a
}
func (s *State) TownLife(subtick int, allowSpeech bool) TownLifeFrame {
	return s.TownLifeAt(LegacyTownPoseTime(subtick), allowSpeech)
}
func (s *State) TownLifeRealtime(secondWithinMinute float64, allowSpeech bool) TownLifeFrame {
	return s.TownLifeAt(RealtimeTownPoseTime(secondWithinMinute), allowSpeech)
}
func (s *State) TownLifeAt(clock TownPoseTime, allowSpeech bool) TownLifeFrame {
	var f TownLifeFrame
	if !s.InTown() {
		return f
	}
	reg := c.Active()
	if s.TownVisit.Zone != reg.Town.ID || len(reg.TownLife.Routines) == 0 {
		return f
	}
	f.Enabled = true
	minute := townMinuteOfDay(s.Minutes)
	speech := allowSpeech && minute >= 360 && minute < 1200 && (minute%15)*clock.ticksPerMinute()+clock.subtick < townLifeSpeechTicks
	best := -1
	var chosen *c.TownRoutine
	bestDist := math.Inf(1)
	for i := range reg.TownLife.Routines {
		r := &reg.TownLife.Routines[i]
		n := reg.Town.Residents[reg.TownLife.ResidentIndex(i)]
		a := routinePoseAt(n, r, minute, clock)
		if a.Opacity <= 0 {
			continue
		}
		a.Look = r.Look
		a.Motion = "idle"
		if a.Moving {
			a.Motion = "walk"
		}
		a.PoseTick = clock.tick(minute) + lifeIDOffset(a.ID)
		if r.Night != nil && (minute >= 1080 || minute < 360) {
			if a.Moving {
				a.Motion = r.Night.Walk
			} else {
				a.Motion = r.Night.Idle
			}
		}
		if !a.Moving && a.Opacity == 1 {
			for _, w := range r.Work {
				if minute >= w.Hours[0] && minute < w.Hours[1] && a.Pos == townCell(w.At).Center() {
					a.Motion = w.Motion
					switch {
					case w.Target[1] < w.At[1]:
						a.Facing = "west"
					case w.Target[1] > w.At[1]:
						a.Facing = "east"
					case w.Target[0] < w.At[0]:
						a.Facing = "north"
					default:
						a.Facing = "south"
					}
					break
				}
			}
		}
		d := world.Dist2(s.Player, a.Pos)
		if a.Merchant && d <= 32*32 {
			dx, dy := s.Player.X-a.Pos.X, s.Player.Y-a.Pos.Y
			if math.Abs(dx) > math.Abs(dy) {
				if dx < 0 {
					a.Facing = "west"
				} else {
					a.Facing = "east"
				}
			}
		}
		if speech && a.Opacity == 1 && !a.Moving && d <= 48*48 && (d < bestDist || d == bestDist && best >= 0 && a.ID < f.Actors[best].ID) && townSweep(a.Pos, s.Player) {
			bestDist = d
			best = f.Count
			chosen = r
		}
		f.Actors[f.Count] = a
		f.Count++
	}
	if best >= 0 {
		a := &f.Actors[best]
		r := chosen
		// At most one line; preserve the same selection on save/reopen and freeze
		// on pause. No choices, popups, audio, or other input side effects.
		bucket := s.Minutes / 15
		ix := (bucket%len(r.Lines) + lifeIDOffset(a.ID)) % len(r.Lines)
		a.Line = r.Lines[ix]
	}
	return f
}
