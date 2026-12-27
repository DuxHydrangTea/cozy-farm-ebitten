package river

import "math"

// The old simulation advanced one game minute per two real seconds at 60TPS.
// Existing cooldowns retain that remaining real time during one-way conversion.
const legacyFishingSecondsPerMinute int64 = 2

func (s *State) fishingCooldownClockValid(spot FishingSpot) bool {
	if s.RealtimeRules == nil {
		return s.Minutes <= math.MaxInt-spot.CooldownMinutes
	}
	now := s.RealtimeNowUnix()
	seconds := int64(s.RealtimeRules.FishingCooldownSeconds)
	return now > 0 && seconds > 0 && seconds < math.MaxInt64 && now <= math.MaxInt64-seconds-1
}
func (p FishingProgress) hasCooldownProof(s *State, spot string) bool {
	if s.RealtimeRules == nil {
		return p.CooldownUntil[spot] > 0
	}
	return p.CooldownUntilUTC[spot] > 0
}
func (p FishingProgress) coolingDown(s *State, spot string) bool {
	if s.RealtimeRules == nil {
		return s.Minutes < p.CooldownUntil[spot]
	}
	return s.RealtimeNowUnix() < p.CooldownUntilUTC[spot]
}
func (p *FishingProgress) setCooldown(s *State, spot FishingSpot) {
	if s.RealtimeRules == nil {
		p.CooldownUntil[spot.ID] = s.Minutes + spot.CooldownMinutes
		return
	}
	if p.CooldownUntilUTC == nil {
		p.CooldownUntilUTC = make(map[string]int64)
	}
	p.CooldownUntilUTC[spot.ID] = s.RealtimeNowUnix() + int64(s.RealtimeRules.FishingCooldownSeconds) + 1
}
func (s *State) validateRealtimeFishingCooldowns(p FishingProgress) error {
	if s.RealtimeRules == nil {
		if len(p.CooldownUntilUTC) != 0 {
			return ErrFishingConfig
		}
		return nil
	}
	if len(p.CooldownUntil) != 0 {
		return ErrFishingConfig
	}
	now := s.RealtimeNowUnix()
	seconds := int64(s.RealtimeRules.FishingCooldownSeconds)
	if now <= 0 || seconds <= 0 {
		return ErrFishingConfig
	}
	// Legacy validator accepted at most ten logical minutes; migration can
	// therefore retain up to 20 seconds even when new catches use 14 seconds.
	if seconds == math.MaxInt64 {
		return ErrFishingConfig
	}
	maxAhead := max(10*legacyFishingSecondsPerMinute, seconds+1)
	for _, until := range p.CooldownUntilUTC {
		if until <= 0 || until > now && until-now > maxAhead {
			return ErrFishingConfig
		}
	}
	return nil
}

// RebaseRealtimeFishing must be called on raw decoded, unbound legacy state
// during explicit conversion, after assigning realtime rules and before
// ValidateLoaded binds the single fishing authority. Never change the
// consumed cast serial, discoveries, pending catch, seed, or bag.
func (s *State) RebaseRealtimeFishing(oldMinute int, nowUnix int64) error {
	if s == nil || s.RealtimeRules == nil || s.Fishing == nil {
		return nil
	}
	if s.fishingRuntime.live != nil || oldMinute < 0 || nowUnix <= 0 || nowUnix > math.MaxInt64-20 {
		return ErrFishingConfig
	}
	old := s.Fishing.Progress
	if len(old.CooldownUntilUTC) != 0 {
		return ErrFishingConfig
	}
	next := cloneFishingSave(s.Fishing)
	next.Progress.CooldownUntil = nil
	next.Progress.CooldownUntilUTC = nil
	if len(old.CooldownUntil) > 0 {
		next.Progress.CooldownUntilUTC = make(map[string]int64, len(old.CooldownUntil))
	}
	for spot, until := range old.CooldownUntil {
		if until <= 0 {
			return ErrFishingConfig
		}
		remaining := max(0, int64(until)-int64(oldMinute))
		if remaining > 10 {
			return ErrFishingConfig
		}
		// Even expired entries are retained at the current UTC instant because
		// a pending caught fish needs durable proof of its landed cooldown.
		next.Progress.CooldownUntilUTC[spot] = nowUnix + remaining*legacyFishingSecondsPerMinute
	}
	if next.Progress.Pending != nil && next.Progress.CooldownUntilUTC[next.Progress.Pending.Spot] == 0 {
		return ErrFishingConfig
	}
	s.Fishing = next
	return nil
}
