package river

import (
	"cozyfarm.local/golang/internal/world"
	"math"
)

const (
	legacyBatchCost      = 2
	legacyBatchTicks     = 6
	legacyBatchOutput    = 3
	legacyBatchUnitPrice = 4
)

type LegacyBatchState uint8

const (
	LegacyBatchUnavailable LegacyBatchState = iota
	LegacyBatchIdle
	LegacyBatchRunning
	LegacyBatchReady
)

// LegacyBatchPlan reports the old hourly production without advancing the farm.
// FinishMinute is a clock minute between 00:00 and 23:59 on FinishDaysAhead.
type LegacyBatchPlan struct {
	State                                      LegacyBatchState
	Cost, Stored, Value                        int
	MinutesLeft, FinishMinute, FinishDaysAhead int
	Near, CanStart, CanSell                    bool
}

func (s *State) PlanLegacyBatch(i int) LegacyBatchPlan {
	if i < 0 || i >= len(s.Objects) {
		return LegacyBatchPlan{}
	}
	o := s.Objects[i]
	switch o.Kind {
	case Mill, Windmill, Glass:
	default:
		return LegacyBatchPlan{}
	}
	door := o.Door()
	p := LegacyBatchPlan{
		State: LegacyBatchIdle, Cost: legacyBatchCost, Stored: o.Stored,
		Near: !s.InTown() && door.Valid() && world.Dist2(door.Center(), s.Player) <= 25*25,
	}
	maxInt := math.MaxInt
	if s.UnitEconomyActive() {
		maxInt = math.MaxInt32
	}
	if o.Work > 0 {
		p.State = LegacyBatchRunning
		// Work counts clock-hour crossings, not hours elapsed since pressing
		// Start. One tick after 05:59 is already 06:00.
		p.MinutesLeft = min(o.Work, maxInt/60)*60 - s.Minutes%60
		if s.RealtimeRules != nil {
			p.MinutesLeft = max(0, o.RealtimeWorkDueMinute-s.Minutes)
		}
		clock := s.Minutes%Day + p.MinutesLeft%Day
		p.FinishDaysAhead = p.MinutesLeft/Day + clock/Day
		p.FinishMinute = clock % Day
	}
	if o.Stored > 0 {
		p.State = LegacyBatchReady
		price := s.CoinScale(legacyBatchUnitPrice)
		if o.Stored <= maxInt/price {
			p.Value = o.Stored * price
			p.CanSell = p.Near && s.Coins <= maxInt-p.Value
		}
	}
	p.CanStart = p.Near && p.State == LegacyBatchIdle && s.Wood >= p.Cost
	return p
}

// StartLegacyBatch uses the exact nearby station. It cannot sell a ready batch.
func (s *State) StartLegacyBatch(i int) bool {
	p := s.PlanLegacyBatch(i)
	if !p.CanStart {
		return false
	}
	s.Wood -= p.Cost
	s.Objects[i].Work = legacyBatchTicks
	if s.RealtimeRules != nil {
		s.Objects[i].RealtimeWorkDueMinute = s.Minutes + legacyBatchTicks*60 + 1
	}
	s.markObjectDirty(i)
	return true
}

// SellLegacyBatch returns the actual payout, or zero. It cannot start a batch.
func (s *State) SellLegacyBatch(i int) int {
	p := s.PlanLegacyBatch(i)
	if !p.CanSell {
		return 0
	}
	s.Coins += p.Value
	s.Objects[i].Stored = 0
	s.markObjectDirty(i)
	return p.Value
}

// In V10 the due minute is persisted independently of wall-clock hour cuts.
func (s *State) settleRealtimeLegacyWork() {
	for i := range s.Objects {
		o := &s.Objects[i]
		if o.Work > 0 && o.RealtimeWorkDueMinute > 0 && s.Minutes >= o.RealtimeWorkDueMinute {
			o.Work = 0
			o.RealtimeWorkDueMinute = 0
			o.Stored += legacyBatchOutput
			s.markObjectDirty(i)
		}
	}
}
