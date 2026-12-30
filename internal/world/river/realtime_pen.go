package river

import (
	"errors"
	"math"
	"sort"
)

var errRealtimePenTimer = errors.New("invalid realtime animal production timer")

func (s *State) realtimePenCycle(k Kind) int {
	if s.RealtimeRules == nil {
		return 0
	}
	switch k {
	case Coop:
		return s.RealtimeRules.HenCycleMinutes
	case Barn:
		return s.RealtimeRules.CowCycleMinutes
	default:
		return 0
	}
}

// Reserve a whole cycle of portable integer headroom at the clock layer.
func realtimePenDue(now, cycle int) (int, bool) {
	if now < 0 || cycle <= 0 || int64(now)+int64(cycle) > math.MaxInt32 {
		return 0, false
	}
	return now + cycle, true
}

// InitializeRealtimePenTimers preserves fraction remaining before the old
// dawn, even when the clock layer realigns the new logical minute.
// Migration/purchase conservatively skip the partial first real minute:
// a timer may be up to one minute late, never early. Later exact due
// boundaries advance by the cycle itself.
// Validate every prospective timer before modifying any animal.
func (s *State) InitializeRealtimePenTimers(oldMinute int) error {
	if s.RealtimeRules == nil || oldMinute < 0 {
		return errRealtimePenTimer
	}
	remaining := Day - ((oldMinute%Day + Day - 360) % Day)
	for _, o := range s.Objects {
		for _, a := range o.Herd {
			cycle := s.realtimePenCycle(o.Kind)
			if cycle <= 0 || cycle > math.MaxInt32 || a.NextReadyMinute != 0 {
				return errRealtimePenTimer
			}
			delta := int((int64(remaining)*int64(cycle)+Day-1)/Day) + 1
			if _, ok := realtimePenDue(s.Minutes, delta); !ok {
				return errRealtimePenTimer
			}
		}
	}
	for i := range s.Objects {
		o := &s.Objects[i]
		cycle := s.realtimePenCycle(o.Kind)
		delta := int((int64(remaining)*int64(cycle)+Day-1)/Day) + 1
		for j := range o.Herd {
			o.Herd[j].NextReadyMinute = s.Minutes + delta
		}
	}
	return nil
}

func (s *State) ValidateRealtimePenTimers() error {
	for _, o := range s.Objects {
		for _, a := range o.Herd {
			if s.Version < LivestockSaveVersion {
				if a.LifeStage != 0 || a.GrowthMeals != 0 || a.MatureMinute != 0 || a.RetireMinute != 0 {
					return errRealtimePenTimer
				}
				if s.RealtimeRules == nil {
					if a.NextReadyMinute != 0 {
						return errRealtimePenTimer
					}
					continue
				}
			} else {
				required, life := animalGrowthRequired(o.Kind), animalLifespanMinutes(o.Kind)
				if s.RealtimeRules == nil || required <= 0 || life <= 0 {
					return errRealtimePenTimer
				}
				switch a.LifeStage {
				case AnimalJuvenile:
					if a.GrowthMeals < 0 || a.GrowthMeals >= required || a.MatureMinute != 0 || a.RetireMinute != 0 || a.Goods != 0 {
						return errRealtimePenTimer
					}
				case AnimalAdult, AnimalRetired:
					expiry, ok := realtimePenDue(a.MatureMinute, life)
					if !ok || a.MatureMinute > s.Minutes || a.GrowthMeals != required || a.RetireMinute != expiry {
						return errRealtimePenTimer
					}
					if a.LifeStage == AnimalRetired {
						if a.NextReadyMinute != 0 || a.RetireMinute > s.Minutes {
							return errRealtimePenTimer
						}
						continue
					}
					if a.RetireMinute <= s.Minutes {
						return errRealtimePenTimer
					}
				default:
					return errRealtimePenTimer
				}
			}
			cycle := s.realtimePenCycle(o.Kind)
			if cycle <= 0 || a.NextReadyMinute <= s.Minutes || int64(a.NextReadyMinute) > math.MaxInt32 || int64(a.NextReadyMinute)-int64(s.Minutes) > int64(cycle)+1 {
				return errRealtimePenTimer
			}
		}
	}
	return nil
}

type realtimePenEntry struct {
	index     int
	door      Cell
	id        uint64
	cycle     int
	forecast  PenDawnForecast
	missing   []int
	delivered int
	covered   bool
}

func (s *State) realtimePenCovered(o Object) bool {
	if !o.Door().Valid() {
		return false
	}
	d := o.Door()
	for _, v := range s.Objects {
		if v.Kind == Silo && v.Door().Valid() && abs(v.Door().Row-d.Row)+abs(v.Door().Col-d.Col) <= SiloRange {
			return true
		}
	}
	return false
}

func gcdPen(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// A ration is consumed once whether it produces an adult product or
// advances juvenile growth. Forecast totals are separate to prevent using
// the adult-only product count as a feed debit.
func (s *State) selectRealtimePenMeal(e *realtimePenEntry, j int, a Animal, k Kind) {
	e.forecast.Fed++
	if s.Version >= LivestockSaveVersion && a.LifeStage == AnimalJuvenile {
		e.forecast.Growing++
		if a.GrowthMeals+1 == animalGrowthRequired(k) {
			e.forecast.Status[j] = PenWillMature
			e.forecast.Maturing++
		} else {
			e.forecast.Status[j] = PenWillGrow
		}
	} else {
		e.forecast.Status[j] = PenWillProduce
		e.forecast.Producing++
	}
}

// Each exact due minute: local trough first, followed by one ration per
// covered pen per round from the shared reserve. Full storage consumes
// nothing; failed attempts still advance their timer. Ordering is stable
// by animal ID and door/pen identity, never Objects slice order.
func (s *State) planRealtimePens(minute int) []realtimePenEntry {
	var entries []realtimePenEntry
	for i, o := range s.Objects {
		if !o.Kind.Pen() || len(o.Herd) == 0 {
			continue
		}
		cycle := s.realtimePenCycle(o.Kind)
		if cycle <= 0 || len(o.Herd) > MaxPenHerd {
			continue
		}
		var due []int
		e := realtimePenEntry{index: i, door: o.Door(), cycle: cycle}
		if o.Pen != nil {
			e.id = o.Pen.ID
		}
		e.forecast.Minute = minute
		for j, a := range o.Herd {
			e.forecast.Status[j] = PenNotDue
			if s.Version >= LivestockSaveVersion {
				if a.LifeStage == AnimalRetired {
					e.forecast.Status[j] = PenRetired
					continue
				}
				// Expiry is itself a scheduled event and wins over a product due
				// at the same minute; do not even include this animal in feeding.
				if a.LifeStage == AnimalAdult && a.RetireMinute == minute {
					e.forecast.Status[j] = PenWillRetire
					e.forecast.Retiring++
					continue
				}
			}
			if a.NextReadyMinute == minute {
				due = append(due, j)
			}
		}
		if len(due) == 0 && e.forecast.Retiring == 0 {
			continue
		}
		sort.Slice(due, func(a, b int) bool { return o.Herd[due[a]].ID < o.Herd[due[b]].ID })
		// Exclude full animals from the rotating feed priority.
		eligible := due[:0]
		for _, j := range due {
			if o.Herd[j].Goods > s.PenGoodsCapacity(o.Kind)-s.PenGoodsYield(o.Kind) && !(s.Version >= LivestockSaveVersion && o.Herd[j].LifeStage == AnimalJuvenile) {
				e.forecast.Status[j] = PenStorageFull
				e.forecast.Full++
			} else {
				eligible = append(eligible, j)
			}
		}
		e.forecast.Due = len(due) + e.forecast.Retiring
		if len(eligible) > 0 {
			start := (minute / cycle) % len(eligible)
			for j := range eligible {
				pos := eligible[(start+j)%len(eligible)]
				if e.forecast.Fed < o.Feed {
					s.selectRealtimePenMeal(&e, pos, o.Herd[pos], o.Kind)
				} else {
					e.forecast.Status[pos] = PenNeedsFeed
					e.forecast.NeedsFeed++
					e.missing = append(e.missing, pos)
				}
			}
		}
		e.covered = s.realtimePenCovered(o)
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.door.Row != b.door.Row {
			return a.door.Row < b.door.Row
		}
		if a.door.Col != b.door.Col {
			return a.door.Col < b.door.Col
		}
		return a.id < b.id
	})
	if s.Silo == nil || !s.Silo.Auto || s.Silo.Rations <= 0 {
		return entries
	}
	var eligible []int
	period := int64(1)
	for j, e := range entries {
		if e.covered && len(e.missing) > 0 {
			eligible = append(eligible, j)
			// Mixed simultaneous cycles rotate by their common period; homogeneous
			// shortages rotate by the respective species cycle.
			if period <= math.MaxInt32 {
				period = period * int64(e.cycle/gcdPen(int(period), e.cycle))
			}
		}
	}
	if len(eligible) == 0 {
		return entries
	}
	ordinal := int(int64(minute) / period)
	start := ordinal % len(eligible)
	// Mixed-radix rotation prevents a pen served every N cycles from
	// repeatedly feeding the same subset of its stable animal IDs.
	for _, j := range eligible {
		e := &entries[j]
		h := s.Objects[e.index].Herd
		sort.Slice(e.missing, func(a, b int) bool { return h[e.missing[a]].ID < h[e.missing[b]].ID })
		shift := (ordinal / len(eligible)) % len(e.missing)
		e.missing = append(append([]int(nil), e.missing[shift:]...), e.missing[:shift]...)
	}
	remaining := min(s.Silo.Rations, s.SiloCapacity())
	for pass := 0; pass < MaxPenHerd && remaining > 0; pass++ {
		for j := range eligible {
			if remaining <= 0 {
				break
			}
			e := &entries[eligible[(start+j)%len(eligible)]]
			if e.delivered >= len(e.missing) {
				continue
			}
			pos := e.missing[e.delivered]
			o := s.Objects[e.index]
			s.selectRealtimePenMeal(e, pos, o.Herd[pos], o.Kind)
			e.forecast.NeedsFeed--
			e.delivered++
			remaining--
		}
	}
	return entries
}

func (s *State) applyRealtimePenPlan(entries []realtimePenEntry) {
	used := 0
	for _, e := range entries {
		o := &s.Objects[e.index]
		changed := false
		for j := range o.Herd {
			a := &o.Herd[j]
			if e.forecast.Status[j] == PenWillRetire {
				a.LifeStage = AnimalRetired
				a.NextReadyMinute = 0
				changed = true
				continue
			}
			if a.NextReadyMinute != e.forecast.Minute {
				continue
			}
			next, ok := realtimePenDue(e.forecast.Minute, e.cycle)
			if !ok {
				panic("realtime pen clock overflow: clock must bound Advance")
			}
			a.NextReadyMinute = next
			changed = true
			switch e.forecast.Status[j] {
			case PenWillProduce:
				a.Goods += s.PenGoodsYield(o.Kind)
			case PenWillGrow:
				a.GrowthMeals++
			case PenWillMature:
				expiry, ok := realtimePenDue(e.forecast.Minute, animalLifespanMinutes(o.Kind))
				if !ok {
					panic("realtime livestock lifespan overflow: clock must bound Advance")
				}
				a.GrowthMeals++
				a.LifeStage = AnimalAdult
				a.MatureMinute = e.forecast.Minute
				a.RetireMinute = expiry
			}
		}
		feedDelta := e.forecast.Fed - e.delivered
		if feedDelta != 0 {
			o.Feed -= feedDelta
			changed = true
		}
		if changed {
			s.markObjectDirty(e.index)
		}
		used += e.delivered
	}
	if used > 0 {
		next := *s.Silo
		next.Rations -= used
		s.Silo = &next
	}
}

func (s *State) settleRealtimePensMinute() {
	if s.RealtimeRules == nil {
		return
	}
	s.applyRealtimePenPlan(s.planRealtimePens(s.Minutes))
}

// NextPenProductionMinute returns the earliest absolute due of any owned
// animal, including full or hungry animals. Zero means no scheduled herd.
func (s *State) NextPenProductionMinute(i int) int {
	if s.RealtimeRules == nil || i < 0 || i >= len(s.Objects) || !s.Objects[i].Kind.Pen() {
		return 0
	}
	next := 0
	for _, a := range s.Objects[i].Herd {
		due := a.NextReadyMinute
		if s.Version >= LivestockSaveVersion {
			if a.LifeStage == AnimalRetired {
				continue
			}
			if a.LifeStage == AnimalAdult && a.RetireMinute > 0 && a.RetireMinute < due {
				due = a.RetireMinute
			}
		}
		if due > s.Minutes && (next == 0 || due < next) {
			next = due
		}
	}
	return next
}

// Project intervening exact production events using a private herd/reserve
// copy. This makes coverage and feeding previews exact for staggered timers
// without mutating player state or looping through every minute.
func (s *State) realtimePenProjection(target int) []realtimePenEntry {
	if target <= s.Minutes {
		return nil
	}
	copyState := *s
	copyState.Objects = append([]Object(nil), s.Objects...)
	for i := range copyState.Objects {
		if copyState.Objects[i].Kind.Pen() {
			copyState.Objects[i].Herd = append([]Animal(nil), s.Objects[i].Herd...)
		}
	}
	if s.Silo != nil {
		v := *s.Silo
		copyState.Silo = &v
	}
	for {
		next := target
		for i := range copyState.Objects {
			if due := copyState.NextPenProductionMinute(i); due != 0 && due < next {
				next = due
			}
		}
		entries := copyState.planRealtimePens(next)
		if next == target {
			return entries
		}
		copyState.Minutes = next
		copyState.applyRealtimePenPlan(entries)
	}
}

func (s *State) realtimePenForecast(i int) (PenDawnForecast, PenSiloForecast) {
	next := s.NextPenProductionMinute(i)
	v := PenSiloForecast{Covered: s.realtimePenCovered(s.Objects[i]), Auto: s.Silo != nil && s.Silo.Auto, Minute: next}
	var f PenDawnForecast
	if s.Version >= LivestockSaveVersion && next == 0 {
		for j, a := range s.Objects[i].Herd {
			if j >= len(f.Status) {
				break
			}
			if a.LifeStage == AnimalRetired {
				f.Status[j] = PenRetired
			}
		}
	}
	for _, e := range s.realtimePenProjection(next) {
		if e.index == i {
			f = e.forecast
			v.Need = len(e.missing)
			v.Delivery = e.delivered
			v.Unmet = f.NeedsFeed
			break
		}
	}
	return f, v
}
