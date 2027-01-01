package river

import (
	"cozyfarm.local/golang/internal/realtime"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var ErrRealtimeState = errors.New("invalid realtime state")
var ErrRealtimeLimit = errors.New("realtime clock at portable limit")

// RealtimeNowUnix returns the latest observed whole-second UTC from the injected
// adapter, never a clock call in gameplay/Draw. AppliedUnix is the fallback
// after loading, before the adapter observes current time.
func (s *State) RealtimeNowUnix() int64 {
	if s == nil || s.Realtime == nil {
		return 0
	}
	return max(s.Realtime.AppliedUnix, s.realtimeNowUnix)
}
func (s *State) ObserveRealtimeUnix(unix int64) {
	if s.Realtime != nil && unix >= s.Realtime.AppliedUnix {
		s.realtimeNowUnix = max(s.realtimeNowUnix, unix)
	}
}

func (s *State) validateRealtimeState() error {
	active := s.Realtime != nil
	if s.UnitEconomy != (s.Version == UnitEconomySaveVersion) || s.LivestockLifecycle != (s.Version == LivestockSaveVersion || s.Version == UnitEconomySaveVersion) {
		return ErrRealtimeState
	}
	if err := s.ValidateUnitEconomy(); err != nil {
		return err
	}
	if s.RealtimeFirstPartialMinute && (!active || s.Minutes != s.Realtime.AnchorMinute || s.Realtime.AppliedUnix <= s.Realtime.AnchorUnix) {
		return ErrRealtimeState
	}
	if active != (s.RealtimeRules != nil) || active != (s.Version == RealtimeSaveVersion || s.Version == LivestockSaveVersion || s.Version == UnitEconomySaveVersion) {
		return ErrRealtimeState
	}
	for _, p := range s.Fields {
		if p.OrchardPicked && (!active || !p.Planted || !p.Crop.Orchard() || p.Growth < orchardFruitingStart) {
			return ErrRealtimeState
		}
		if p.FirstRealtimeGrowthMinute != 0 && (!active || !p.Planted || p.Growth >= 1 || p.FirstRealtimeGrowthMinute <= s.Minutes || p.FirstRealtimeGrowthMinute-s.Minutes > 2) {
			return ErrRealtimeState
		}
	}
	checks := func(q *ProcessingQueue) bool { return q == nil || !q.RealtimeRebased || active }
	for _, o := range s.Objects {
		if !checks(o.Processing) || !active && o.RealtimeWorkDueMinute != 0 || active && (o.Work > 0) != (o.RealtimeWorkDueMinute > 0) || active && o.RealtimeWorkDueMinute > 0 && (o.Kind != Mill && o.Kind != Windmill && o.Kind != Glass || o.RealtimeWorkDueMinute <= s.Minutes || o.RealtimeWorkDueMinute-s.Minutes > legacyBatchTicks*60+1) {
			return ErrRealtimeState
		}
	}
	if s.Economy != nil {
		if p := s.Economy.ResidentOrders; p != nil && p.Book.RealtimeCarry && !active {
			return ErrRealtimeState
		}
		if !checks(s.Economy.Kitchen) {
			return ErrRealtimeState
		}
		if m := s.Economy.PlayerStall; m != nil && m.MigrationSalesThrough != 0 && !active {
			return ErrRealtimeState
		}
		if f := s.Economy.ProduceFair; f != nil {
			for _, x := range f.Instances {
				if x.LegacyClosed && !active {
					return ErrRealtimeState
				}
			}
		}
	}
	if p := s.CommunityGarden; p != nil && p.MigratedFundedMinute != nil && (!active || *p.MigratedFundedMinute < 0 || p.Phase == GardenFunding) {
		return ErrRealtimeState
	}
	if !active {
		return nil
	}
	if e := s.RealtimeRules.Validate(); e != nil {
		return e
	}
	minute, e := s.Realtime.LogicalMinute()
	if e != nil || minute != s.Minutes || minute > s.RealtimeRules.MaxLogicalMinute() {
		return ErrRealtimeState
	}
	return nil
}

func detachedRealtimeState(s *State) (*State, error) {
	if s == nil {
		return nil, ErrRealtimeState
	}
	if s.Version == UnitEconomySaveVersion && s.Realtime != nil && s.UnitEconomyActive() {
		t, e := s.CloneForTransaction()
		if e != nil {
			return nil, e
		}
		if e = t.ValidateLoaded(); e != nil {
			return nil, e
		}
		return t, nil
	}
	b, e := json.Marshal(s)
	if e != nil {
		return nil, e
	}
	var t State
	if e = json.Unmarshal(b, &t); e != nil {
		return nil, e
	}
	t.LegacyEconomyLoaded = s.LegacyEconomyLoaded
	t.SelectedCrop = s.SelectedCrop
	t.DebugGrowth = s.DebugGrowth
	t.realtimeNowUnix = s.realtimeNowUnix
	t.MigrateFarm()
	// This is a detached staging object. Binding a fishing session must occur
	// only on the staged owner, not on a copy of a live owner's binding.
	if s.routeMemoEnabled {
		e = t.ValidateLoadedWithRouteWitness(s.routeValidation)
	} else {
		e = t.ValidateLoaded()
	}
	if e != nil {
		return nil, e
	}
	return &t, nil
}

// StageRealtimeMigration clones first, binds only to a new owner, never writes
// or grants elapsed progress on upgrade. Caller must CAS-save the returned
// snapshot and backup old primary before installing it as authoritative state.
func (s *State) StageRealtimeMigration(now time.Time, zone realtime.FarmZone, rules RealtimeProductionRules) (*State, error) {
	if s == nil || s.Version >= RealtimeSaveVersion || s.Realtime != nil || s.RealtimeRules != nil {
		return nil, ErrRealtimeState
	}
	if err := rules.Validate(); err != nil {
		return nil, err
	}
	t, e := detachedRealtimeState(s)
	if e != nil {
		return nil, e
	}
	oldMinute := t.Minutes
	cursor, migration, e := realtime.NewCursor(oldMinute, now, zone)
	if e != nil {
		return nil, e
	}
	if migration.OldMinute != oldMinute || migration.NewMinute < 0 || migration.NewMinute > rules.MaxLogicalMinute() || migration.CareDayShift < 0 || migration.CareDayShift > 1 {
		return nil, ErrRealtimeState
	}
	t.Minutes = migration.NewMinute
	t.Realtime = &cursor
	t.RealtimeFirstPartialMinute = now.Unix()%60 != 0
	t.RealtimeRules = &rules
	t.realtimeNowUnix = now.Unix()
	t.DebugGrowth = 0
	t.setZoneVersion()
	// Reset detached runtime binding before transforming raw durable Fishing state.
	t.fishingRuntime = fishingLiveBinding{}
	if e = t.rebaseRealtimeLedgers(oldMinute, migration.CareDayShift); e != nil {
		return nil, e
	}
	if e = t.InitializeRealtimePenTimers(oldMinute); e != nil {
		return nil, e
	}
	if e = t.RebaseRealtimeHives(oldMinute); e != nil {
		return nil, e
	}
	if e = t.RebaseRealtimeTrees(oldMinute); e != nil {
		return nil, e
	}
	if e = t.RebaseRealtimeFishing(oldMinute, now.Unix()); e != nil {
		return nil, e
	}
	for id, p := range t.Fields {
		// V1-V9 has no per-plot harvest history. Fruit-phase .8+ is treated as
		// recurring for unripe perennials, preserving exact phase fraction; ready
		// trees stay ready. Subsequent harvest sets the durable marker explicitly.
		if p.Planted && p.Growth < 1 && now.Unix()%60 != 0 {
			p.FirstRealtimeGrowthMinute = t.Minutes + 2
		}
		if p.Planted && p.Crop.Orchard() && p.Growth >= orchardFruitingStart && p.Growth < 1 {
			p.OrchardPicked = true
		}
		t.Fields[id] = p
	}
	if e = t.ValidateLoaded(); e != nil {
		return nil, fmt.Errorf("realtime migration: %w", e)
	}
	return t, nil
}

func (s *State) rebaseRealtimeLedgers(oldMinute, dayShift int) error {
	now := s.Minutes
	shift := now - oldMinute
	e := s.Economy
	// Map consumed daily entitlements rather than settle a phantom dawn.
	e.LastPaidDay += dayShift
	if e.LastForageDay >= -1 {
		e.LastForageDay += dayShift
	}
	if e.LatestReceipt != nil {
		e.LatestReceipt.PaidDay += dayShift
	}
	if p := e.LocalOrders; p != nil {
		p.LastFulfilledDay += dayShift
	}
	if a := e.Affinity; a != nil {
		for id, r := range a.Residents {
			if r.Talked {
				r.LastTalkDay += dayShift
			}
			if r.Gifted {
				r.LastGiftDay += dayShift
			}
			a.Residents[id] = r
		}
	}
	if p := e.ResidentOrders; p != nil && p.Book.Initialized && dayShift != 0 {
		// Only the pre-first-dawn -1→0 migration changes care-day. Keep every
		// offer ID/CycleDay untouched; carry that book into the new day once.
		p.Book.Day += dayShift
		p.Book.RealtimeCarry = true
	}
	for i := range s.ResourceNodeDeltas {
		if s.ResourceNodeDeltas[i].RespawnDay > 0 {
			s.ResourceNodeDeltas[i].RespawnDay += dayShift
		}
	}
	if c := s.Collection; c != nil && c.Cursor != 0 {
		// The legacy journal labels discoveries at midnight, while care-day
		// alignment rolls at 06:00. A pre-dawn event may carry the next
		// display date even though the aligned logical minute is earlier.
		oldDisplayDay := c.LastMinute/Day + 1
		c.LastMinute = max(0, c.LastMinute+shift)
		// Observation budgets remain care-day based. Ensure the rebased
		// event chronology cannot precede a retained observed care-day.
		for id, d := range c.ObservedOn {
			c.ObservedOn[id] = d + dayShift
			if d+dayShift >= 0 {
				c.LastMinute = max(c.LastMinute, (d+dayShift)*Day+360)
			}
		}
		c.LastMinute = min(c.LastMinute, now)
		if oldDisplayDay > c.LastMinute/Day+1 {
			c.HistoricalDisplayDay = oldDisplayDay
		}
	}
	if m := e.PlayerStall; m != nil {
		// Old window closes without an automatic trade. Preserve slot escrow,
		// receipt IDs/minutes, unclaimed coins, revenue and used sale attempts.
		m.IsOpen = false
		if careDay(now) == m.SaleDay && now < oldMinute {
			m.MigrationSalesThrough = oldMinute
		}
		if careDay(now) != m.SaleDay {
			// First-day -1→0 alignment cannot have opened a 09:00 stall or sales.
			if len(m.Sales) != 0 || m.TodayRevenue != 0 || m.TodayCollected != 0 || m.NextSaleIndex != 0 {
				return ErrRealtimeState
			}
			m.SaleDay = careDay(now)
		}
		m.LastSimulatedMinute = now
		bumpMarketRevision(&m.Revision)
	}
	if f := e.ProduceFair; f != nil {
		for day, x := range f.Instances {
			oldPhase := FairPhaseAt(day, oldMinute)
			newPhase := FairPhaseAt(day, now)
			// No reopening a previously closed fair and no automatic escrow return
			// at migration; if active old window conflicts with real calendar, close
			// explicitly and allow manual return/claim with the original ID.
			if (oldPhase == FairOpen && newPhase != FairOpen) || (oldPhase == FairClosed && newPhase != FairClosed) {
				x.LegacyClosed = true
				f.Instances[day] = x
			}
		}
		f.LastMinute = now
		bumpMarketRevision(&f.Revision)
	}
	if p := s.CommunityGarden; p != nil && p.Phase == GardenConstruction {
		oldFunded := p.FundedMinute
		// Construction is scheduled at next dawn, not a generic elapsed timer.
		// Keep the past donation timestamp as provenance when alignment requires
		// a new scheduling anchor. No construction or reward settled on migration.
		next, ok := nextGardenDawn(now)
		if !ok {
			return ErrRealtimeState
		}
		if p.FundedMinute > now || p.ReadyMinute != next {
			p.MigratedFundedMinute = &oldFunded
			p.FundedMinute = now
			p.ReadyMinute = next
		}
	}
	rebaseQ := func(q *ProcessingQueue) error {
		if q == nil {
			return nil
		}
		for i := range q.Jobs {
			j := &q.Jobs[i]
			start, ready := int64(j.StartMinute)+int64(shift), int64(j.ReadyMinute)+int64(shift)
			// A first calendar boundary can be one second after migration. Pending
			// durations must not become ready early; shift the entire not-yet-ready
			// sequential queue conservatively. A currently working job stays working.
			if s.RealtimeFirstPartialMinute && j.ReadyMinute > oldMinute {
				start++
				ready++
				if j.StartMinute <= oldMinute {
					start = min(int64(now), start)
				}
			}
			if start < -Day || ready > int64(s.RealtimeRules.MaxLogicalMinute()+30*Day) {
				return ErrRealtimeLimit
			}
			j.StartMinute = int(start)
			j.ReadyMinute = int(ready)
			if start < 0 {
				q.RealtimeRebased = true
			}
		}
		return nil
	}
	if err := rebaseQ(e.Kitchen); err != nil {
		return err
	}
	for i := range s.Objects {
		if o := &s.Objects[i]; o.Work > 0 {
			if o.Work > legacyBatchTicks {
				return ErrRealtimeState
			}
			o.RealtimeWorkDueMinute = now + o.Work*60 - oldMinute%60 + 1
		}
		if err := rebaseQ(s.Objects[i].Processing); err != nil {
			return err
		}
	}
	return nil
}

// StageRealtimeChunk applies a pure clock plan to a detached copy. The caller
// writes the cursor+state in one observed CAS before adopting it. No user
// actions are allowed between staging and publish; divergent before cursor is rejected.
func (s *State) checkRealtimeChunk(chunk realtime.Chunk) (int, error) {
	if s == nil || s.Realtime == nil || s.RealtimeRules == nil || chunk.Before != *s.Realtime || chunk.Minutes < 0 || chunk.After.AnchorUnix != chunk.Before.AnchorUnix || chunk.After.AnchorMinute != chunk.Before.AnchorMinute || chunk.After.Zone != chunk.Before.Zone || chunk.After.AppliedUnix < chunk.Before.AppliedUnix {
		return 0, ErrRealtimeState
	}
	if err := s.Realtime.ValidateStateMinute(s.Minutes); err != nil {
		return 0, err
	}
	target, e := chunk.After.LogicalMinute()
	if e != nil || target != s.Minutes+chunk.Minutes || target > s.RealtimeRules.MaxLogicalMinute() {
		return 0, ErrRealtimeLimit
	}
	// After must be a valid observed boundary of Before, not a different epoch.
	plan, e := chunk.Before.Plan(time.Unix(chunk.After.AppliedUnix, 0), max(1, chunk.Minutes))
	if e != nil || plan.Minutes != chunk.Minutes || plan.After != chunk.After {
		return 0, ErrRealtimeState
	}
	return target, nil
}
func (s *State) StageRealtimeChunk(chunk realtime.Chunk) (*State, error) {
	target, e := s.checkRealtimeChunk(chunk)
	if e != nil {
		return nil, e
	}
	t, e := detachedRealtimeState(s)
	if e != nil {
		return nil, e
	}
	t.inheritDirtyTrackingFrom(s)
	t.DebugGrowth = 0 // QA acceleration is a separate explicit fixture mode, never persisted catch-up.
	t.Advance(chunk.Minutes)
	if t.Minutes != target {
		return nil, ErrRealtimeLimit
	}
	t.Realtime = &chunk.After
	t.ObserveRealtimeUnix(chunk.After.AppliedUnix)
	if e = t.Validate(); e != nil {
		return nil, e
	}
	return t, nil
}

// ApplyRealtimeLive advances only a fully reconciled live observation of at
// most one minute. Unlike staging a detached offline snapshot, this preserves
// the current State pointer, active fishing/session and runtime tickets.
// Caller exclusively owns the state/input loop and must CAS checkpoint the
// updated cursor + state before publishing a durable economic result. If a
// write fails, block new transactions and recover the last observed snapshot.
func (s *State) ApplyRealtimeLive(chunk realtime.Chunk) error {
	if chunk.RemainingMinutes != 0 || chunk.Minutes > 1 {
		return ErrRealtimeState
	}
	target, e := s.checkRealtimeChunk(chunk)
	if e != nil {
		return e
	}
	s.Advance(chunk.Minutes)
	if s.Minutes != target {
		return ErrRealtimeLimit
	}
	s.Realtime = &chunk.After
	s.ObserveRealtimeUnix(chunk.After.AppliedUnix)
	return nil
}
