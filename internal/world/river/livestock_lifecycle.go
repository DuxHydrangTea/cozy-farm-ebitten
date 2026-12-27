package river

import (
	"errors"
	"math"
)

// V11 separates the new durable lifecycle from existing realtime V10 saves.
const LivestockSaveVersion = 11

type AnimalLifeStage uint8

const (
	AnimalLegacy AnimalLifeStage = iota // no lifecycle in V1–V10
	AnimalJuvenile
	AnimalAdult
	AnimalRetired
)

func animalGrowthRequired(kind Kind) int {
	switch kind {
	case Coop:
		return 2
	case Barn:
		return 3
	}
	return 0
}
func animalLifespanMinutes(kind Kind) int {
	switch kind {
	case Coop:
		return 14 * Day
	case Barn:
		return 21 * Day
	}
	return 0
}

// AnimalLifecycleRules is a read-only purchase preview using the same cycle
// and lifetime as the scheduler. Earliest times include the conservative
// extra partial minute on purchase; all subsequent cycles are full minutes.
type AnimalLifecycleRules struct {
	GrowthRequired, CareCycleMinutes, LifeMinutes        int
	EarliestMaturityMinutes, EarliestFirstProductMinutes int
}

func (s *State) PenLifecycleRules(kind Kind) AnimalLifecycleRules {
	if s == nil || s.RealtimeRules == nil || s.Version < LivestockSaveVersion {
		return AnimalLifecycleRules{}
	}
	meals, cycle, life := animalGrowthRequired(kind), s.realtimePenCycle(kind), animalLifespanMinutes(kind)
	if meals == 0 || cycle <= 0 || life <= 0 {
		return AnimalLifecycleRules{}
	}
	return AnimalLifecycleRules{GrowthRequired: meals, CareCycleMinutes: cycle, LifeMinutes: life,
		EarliestMaturityMinutes: meals*cycle + 1, EarliestFirstProductMinutes: (meals+1)*cycle + 1}
}

// InitializeLivestockLifecycle is called on the detached, reconciled V10
// candidate before changing its version to V11. Old animals (and starter
// animals in a fresh farm) are adults granted a full production lifetime.
// It never rewrites IDs, feed, existing products or product deadlines.
func (s *State) InitializeLivestockLifecycle() error {
	bad := errors.New("invalid livestock lifecycle migration")
	if s == nil || s.RealtimeRules == nil || s.Realtime == nil || s.Version != RealtimeSaveVersion || s.Minutes < 0 {
		return bad
	}
	for _, o := range s.Objects {
		if len(o.Herd) == 0 {
			continue
		}
		meals, lifespan := animalGrowthRequired(o.Kind), animalLifespanMinutes(o.Kind)
		if meals <= 0 || lifespan <= 0 || int64(s.Minutes)+int64(lifespan) > math.MaxInt32 {
			return bad
		}
		for _, a := range o.Herd {
			if a.LifeStage != AnimalLegacy || a.GrowthMeals != 0 || a.MatureMinute != 0 || a.RetireMinute != 0 || a.NextReadyMinute <= s.Minutes {
				return bad
			}
		}
	}
	for i := range s.Objects {
		o := &s.Objects[i]
		for j := range o.Herd {
			a := &o.Herd[j]
			a.LifeStage = AnimalAdult
			a.GrowthMeals = animalGrowthRequired(o.Kind)
			a.MatureMinute = s.Minutes
			a.RetireMinute = s.Minutes + animalLifespanMinutes(o.Kind)
		}
	}
	return nil
}

// AnimalLifecycleView is a value-only snapshot; presentation must not
// schedule, tick, or write a save while drawing the pen.
type AnimalLifecycleView struct {
	ID, Goods                                   int
	Stage                                       AnimalLifeStage
	GrowthMeals, GrowthRequired                 int
	NextReadyMinute, MatureMinute, RetireMinute int
	MinutesToNext, MinutesToRetire              int
	NearExpiry                                  bool
}

func (s *State) PenAnimalLifecycle(i int) []AnimalLifecycleView {
	if s == nil || i < 0 || i >= len(s.Objects) || !s.Objects[i].Kind.Pen() {
		return nil
	}
	o := s.Objects[i]
	out := make([]AnimalLifecycleView, 0, len(o.Herd))
	for _, a := range o.Herd {
		stage := a.LifeStage
		v := AnimalLifecycleView{ID: a.ID, Goods: a.Goods, Stage: stage,
			GrowthMeals: a.GrowthMeals, GrowthRequired: animalGrowthRequired(o.Kind),
			NextReadyMinute: a.NextReadyMinute, MatureMinute: a.MatureMinute, RetireMinute: a.RetireMinute}
		if stage == AnimalLegacy { // compatibility for pre-lifecycle fixtures
			v.Stage = AnimalAdult
			v.GrowthMeals = v.GrowthRequired
		}
		if a.NextReadyMinute > s.Minutes {
			v.MinutesToNext = a.NextReadyMinute - s.Minutes
		}
		if stage == AnimalAdult && a.RetireMinute > s.Minutes {
			v.MinutesToRetire = a.RetireMinute - s.Minutes
			v.NearExpiry = v.MinutesToRetire <= Day
			if v.MinutesToNext == 0 || v.MinutesToRetire < v.MinutesToNext {
				v.MinutesToNext = v.MinutesToRetire
			}
		}
		out = append(out, v)
	}
	return out
}
