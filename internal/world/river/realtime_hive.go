package river

import (
	"fmt"
	"math"
)

// HiveCycleMinutes is the single canonical cycle accessor for new and legacy
// saves. New invalid configs are rejected by the save-level validator.
func (s *State) HiveCycleMinutes() int {
	if s == nil || s.RealtimeRules == nil || s.RealtimeRules.HiveCycleMinutes <= 0 {
		return Day
	}
	return s.RealtimeRules.HiveCycleMinutes
}

// First placement is conservatively rounded to the next whole minute in
// REALTIME because the durable clock does not carry sub-minute phase.
func (s *State) hiveFirstCycleMinutes() int {
	if s.RealtimeRules != nil {
		return s.HiveCycleMinutes() + 1
	}
	return Day
}

// RebaseRealtimeHives is called once during explicit legacy conversion, after
// assigning rules and before granting write capability. Round up remaining
// fraction so migration cannot grant an early yield. Preserve full honey and
// timer phase; never settle production or create IDs.
func (s *State) RebaseRealtimeHives(oldMinute int) error {
	if s.RealtimeRules == nil {
		return nil
	}
	cycle := s.HiveCycleMinutes()
	extra := int64(0)
	if s.Realtime != nil && s.Realtime.AppliedUnix%60 != 0 {
		extra = 1
	}
	for _, o := range s.Objects {
		if o.Hive == nil {
			continue
		}
		remain := int64(o.Hive.NextReadyMinute) - int64(oldMinute)
		if remain <= 0 || remain > Day || int64(s.Minutes)+(remain*int64(cycle)+Day-1)/Day+extra > math.MaxInt32 {
			return fmt.Errorf("invalid hive migration timer")
		}
	}
	for i := range s.Objects {
		o := &s.Objects[i]
		if o.Hive == nil {
			continue
		}
		h := *o.Hive
		remain := int64(h.NextReadyMinute) - int64(oldMinute)
		h.NextReadyMinute = s.Minutes + int((remain*int64(cycle)+Day-1)/Day+extra)
		o.Hive = &h
	}
	return nil
}
