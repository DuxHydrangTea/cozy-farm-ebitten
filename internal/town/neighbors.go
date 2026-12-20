// Package town supplies merchant/NPC positions and interaction rules. It imports
// geometry only so renderers, farm and trade can share the same snapshot.
// Ported from npc.odin, npc_evening_route.odin, map_neighbor_schedule.odin,
// npc_character_sprite.odin, festival_schedule.odin and quest_progression.odin.
package town

import (
	"cozyfarm.local/golang/internal/world"
	"math"
)

const (
	Mira          = 0
	Theo          = 1
	LastDay       = 1000000
	DayLength     = 600
	FestivalOpen  = 120.
	FestivalClose = 420.
	EveningStart  = 438.
	EveningArrive = 494.
)

type Schedule int

const (
	Unknown Schedule = iota
	Patrol
	ToEvening
	Evening
	Fair
)

func valid(day int, clock float64) bool {
	return day >= 1 && day <= LastDay && clock >= 0 && clock <= DayLength
}
func Phase(day int, clock float64) Schedule {
	if !valid(day, clock) {
		return Unknown
	}
	if day%7 == 0 && clock >= FestivalOpen && clock < FestivalClose {
		return Fair
	}
	if clock >= EveningArrive {
		return Evening
	}
	if clock >= EveningStart {
		return ToEvening
	}
	return Patrol
}

// NextFairDay is today until the fair ends, then the next season's final day.
// No fake date is advertised beyond the last playable day.
func NextFairDay(day int, clock float64) (int, bool) {
	if !valid(day, clock) {
		return 0, false
	}
	n := 7 - day%7
	if day%7 == 0 && clock < FestivalClose {
		n = 0
	}
	if day+n > LastDay {
		return 0, false
	}
	return day + n, true
}
func Name(index int) string {
	switch index {
	case Mira:
		return "Mira"
	case Theo:
		return "Theo"
	}
	return ""
}
func PhaseLabel(day int, clock float64, index int, vi bool) string {
	if index < 0 || index > 1 {
		return ""
	}
	text := func(en, v string) string {
		if vi {
			return v
		}
		return en
	}
	switch Phase(day, clock) {
	case Patrol:
		return text("Walking around town", "Đang đi quanh phố")
	case ToEvening:
		return text("Heading to evening spot", "Đang đến điểm hẹn")
	case Evening:
		if index == Mira {
			return text("West side of plaza", "Phía tây quảng trường")
		}
		return text("East end of town", "Phía đông thị trấn")
	case Fair:
		return text("At the plaza fair", "Ở hội quảng trường")
	}
	return ""
}

var eveningSpots = [2]world.Vec{{X: 736, Y: 502}, {X: 1248, Y: 498}}

func roam(clock float64, i int) world.Vec {
	t := clock*0.058 + float64(i)*1.54
	var p world.Vec
	if i == Mira {
		p = world.Vec{X: 600 + 140*math.Sin(t), Y: 475 + 28*math.Cos(t)}
	} else {
		p = world.Vec{X: 1140 + 178*math.Sin(t), Y: 508 + 38*math.Cos(t)}
	}
	if clock >= EveningArrive {
		return eveningSpots[i]
	}
	if clock >= EveningStart {
		a := (clock - EveningStart) / (EveningArrive - EveningStart)
		return p.Add(eveningSpots[i].Sub(p).Scale(a * a * (3 - 2*a)))
	}
	return p
}
func Positions(day int, clock float64) [2]world.Vec {
	if !valid(day, clock) {
		return [2]world.Vec{}
	}
	if Phase(day, clock) == Fair {
		return [2]world.Vec{world.FountainPos.Add(world.Vec{X: -70, Y: 15}), world.FountainPos.Add(world.Vec{X: 70, Y: 15})}
	}
	return [2]world.Vec{roam(clock, Mira), roam(clock, Theo)}
}

type Pose struct {
	Facing string
	Moving bool
	Column int
}

func facing(v world.Vec) string {
	if math.Abs(v.X) >= math.Abs(v.Y) && v.X != 0 {
		if v.X > 0 {
			return "east"
		}
		return "west"
	}
	if v.Y < 0 {
		return "north"
	}
	return "south"
}
func PoseAt(day int, clock float64, index int, player world.Vec, talking, panelOpen bool) Pose {
	pose := Pose{Facing: "south"}
	if index < 0 || index > 1 || !valid(day, clock) {
		return pose
	}
	if talking {
		pose.Facing = facing(player.Sub(Positions(day, clock)[index]))
	} else if Phase(day, clock) != Fair {
		d := roam(clock+0.05, index).Sub(roam(clock, index))
		pose.Facing = facing(d)
		pose.Moving = !panelOpen && clock < DayLength && world.Dist2(d, world.Vec{}) > 0.000001
	}
	rate := 4.
	if pose.Moving {
		rate = 7
	}
	pose.Column = (int(clock*rate) + index) % 6
	return pose
}

// KeyboardTarget uses the source ordering gate/stalls > either NPC > bulletin.
// Call only in Town; these are not Farm interactions.
func KeyboardTarget(player world.Vec, day int, clock float64) world.Target {
	if !valid(day, clock) {
		return world.Target{}
	}
	pos := Positions(day, clock)
	return world.TargetAt(world.Town, player, nil, 0, false, pos[:]...)
}

// PointerTarget selects using the last presented NPC points when available,
// then checks reach against their LIVE positions, not the stale capture. A
// nonempty target with false reach is a hint only and must never open a panel.
func PointerTarget(player, point world.Vec, day int, clock float64, presented *[2]world.Vec) (world.Target, bool) {
	if !valid(day, clock) {
		return world.Target{}, false
	}
	live := Positions(day, clock)
	if presented == nil {
		presented = &live
	}
	hit := world.TargetAt(world.Town, point, nil, 0, true, presented[:]...)
	var center world.Vec
	var r float64
	switch hit.Kind {
	case world.KindGate:
		center = world.GateTown
		r = 105
	case world.KindStall:
		center = world.Stalls[hit.Index]
		r = 105
	case world.KindNPC:
		center = live[hit.Index]
		r = 92
	case world.KindFestivalBoard:
		center = world.FestivalPos
		r = 42
	default:
		return hit, false
	}
	return hit, world.Dist2(center, player) <= r*r
}
func CounterAt(player world.Vec) (int, bool) {
	t := world.TargetAt(world.Town, player, nil, 0, false)
	if t.Kind != world.KindStall {
		return -1, false
	}
	return t.Index, true
}
