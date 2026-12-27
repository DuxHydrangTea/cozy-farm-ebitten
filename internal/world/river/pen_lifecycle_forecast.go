package river

// PenEventKind distinguishes scheduled care and expiry. ProductionAttempt
// is a due boundary, not a promise of output: full storage or hunger may
// cause it to advance without consuming a ration.
type PenEventKind uint8

const (
	PenEventNone PenEventKind = iota
	PenEventGrowth
	PenEventProductionAttempt
	PenEventExpiry
)

// AnimalScheduleView keeps deadlines separate. NextProductAttemptMinute
// cannot be at or after expiry; a juvenile has no promised product timer.
// NextGrowthMinute is only the next juvenile meal attempt, not maturity.
type AnimalScheduleView struct {
	ID                                                                            int
	Stage                                                                         AnimalLifeStage
	NextEventKind                                                                 PenEventKind
	NextEventMinute, NextGrowthMinute, NextProductAttemptMinute, NextExpiryMinute int
}

// PenLifecycleSchedule is a value-only projection. The earliest event
// forecast is the canonical L1 planner, including intervening events in
// other pens and rotating shared-silo allocation. The fixed array follows
// the herd ordering, and Count determines which entries are meaningful.
type PenLifecycleSchedule struct {
	Animals                                                                       [MaxPenHerd]AnimalScheduleView
	Count, Juvenile, Adult, Retired                                               int
	NextEventMinute, NextGrowthMinute, NextProductAttemptMinute, NextExpiryMinute int
	Forecast                                                                      PenDawnForecast
	Silo                                                                          PenSiloForecast
}

func earlierPenEvent(current, candidate int) int {
	if candidate > 0 && (current == 0 || candidate < current) {
		return candidate
	}
	return current
}

func animalScheduleAt(a Animal, minute int, lifecycle bool) AnimalScheduleView {
	v := AnimalScheduleView{ID: a.ID, Stage: a.LifeStage}
	if !lifecycle || v.Stage == AnimalLegacy {
		v.Stage = AnimalAdult
	}
	if v.Stage == AnimalRetired {
		return v
	}
	ready := a.NextReadyMinute
	if ready <= minute {
		ready = 0
	}
	if v.Stage == AnimalJuvenile {
		v.NextGrowthMinute = ready
		if ready > 0 {
			v.NextEventKind = PenEventGrowth
			v.NextEventMinute = ready
		}
		return v
	}
	if lifecycle && a.RetireMinute > minute {
		v.NextExpiryMinute = a.RetireMinute
	}
	if v.NextExpiryMinute > 0 && (ready == 0 || v.NextExpiryMinute <= ready) {
		v.NextEventKind, v.NextEventMinute = PenEventExpiry, v.NextExpiryMinute
		return v
	}
	if ready > 0 {
		v.NextEventKind, v.NextEventMinute = PenEventProductionAttempt, ready
		v.NextProductAttemptMinute = ready
	}
	return v
}

// PenLifecycleSchedule returns a nonmutating snapshot for the current pen.
// It does not fabricate dates for legacy dawn-only fixtures.
func (s *State) PenLifecycleSchedule(i int) PenLifecycleSchedule {
	var out PenLifecycleSchedule
	if s == nil || i < 0 || i >= len(s.Objects) || !s.Objects[i].Kind.Pen() {
		return out
	}
	o := s.Objects[i]
	if len(o.Herd) > MaxPenHerd {
		return out
	}
	out.Count = len(o.Herd)
	for j, a := range o.Herd {
		v := animalScheduleAt(a, s.Minutes, s.Version >= LivestockSaveVersion && s.RealtimeRules != nil)
		out.Animals[j] = v
		switch v.Stage {
		case AnimalJuvenile:
			out.Juvenile++
		case AnimalAdult:
			out.Adult++
		case AnimalRetired:
			out.Retired++
		}
		out.NextEventMinute = earlierPenEvent(out.NextEventMinute, v.NextEventMinute)
		out.NextGrowthMinute = earlierPenEvent(out.NextGrowthMinute, v.NextGrowthMinute)
		out.NextProductAttemptMinute = earlierPenEvent(out.NextProductAttemptMinute, v.NextProductAttemptMinute)
		out.NextExpiryMinute = earlierPenEvent(out.NextExpiryMinute, v.NextExpiryMinute)
	}
	if s.RealtimeRules != nil {
		out.Forecast, out.Silo = s.realtimePenForecast(i)
	} else {
		out.Forecast = s.NextPenDawn(i)
		out.Silo = s.PenSiloForecast(i)
	}
	return out
}
