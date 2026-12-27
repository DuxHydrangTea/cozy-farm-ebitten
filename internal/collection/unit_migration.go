package collection

// MigrateUnits returns an independent V2 journal. The owning River adapter
// supplies the quantity multiplier for stable IDs whose physical units have
// changed; a factor of one preserves observations, other goods and unknown IDs.
// Discovery counts still mean unique entries, not physical item quantity.
// Claimed reward flags, earned thresholds, dates, and cursor never change.
func (s State) MigrateUnits(factor func(string) uint64) (State, error) {
	if factor == nil || s.Validate() != nil {
		return s, ErrState
	}
	if s.Schema == UnitSchemaVersion {
		return s.clone(), nil
	}
	next := s.clone()
	for id, d := range next.Discoveries {
		f := factor(id)
		if f == 0 || d.Quantity > ^uint64(0)/f {
			return s, ErrQuantity
		}
		d.Quantity *= f
		next.Discoveries[id] = d
	}
	next.Schema = UnitSchemaVersion
	for id, m := range next.Milestones {
		reward, ok := MilestoneRewardForSchema(next.Schema, id)
		if !ok {
			return s, ErrState
		}
		m.Reward = reward
		next.Milestones[id] = m
	}
	if err := next.Validate(); err != nil {
		return s, err
	}
	return next, nil
}
