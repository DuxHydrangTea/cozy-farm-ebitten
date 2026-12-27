package river

import (
	"math"
	"sort"
)

// State-specific bounds for recipe snapshots and preview. The central state
// economy remains authoritative for actual inventory/transaction capacity.
func recipeUnitState(states []*State) *State {
	if len(states) > 0 {
		return states[0]
	}
	return nil
}
func recipeItemFactor(s *State, item FarmItem) int {
	if s == nil {
		return 1
	}
	return s.ItemYield(item)
}
func recipeStackLimit(s *State, item FarmItem) int {
	if s == nil {
		return StackLimit
	}
	return s.ItemStackLimit(item)
}
func recipeSlotCount(s *State, item FarmItem, n int) int {
	if n <= 0 {
		return 0
	}
	limit := recipeStackLimit(s, item)
	if limit <= 0 {
		return BagSlots + 1
	}
	return 1 + (n-1)/limit
}
func recipeUsedSlots(s *State, m map[FarmItem]int) int {
	total := 0
	for item, n := range m {
		total += recipeSlotCount(s, item, n)
		if total > BagSlots {
			return total
		}
	}
	return total
}
func recipeAggregateAmounts(s *State, lines []ItemAmount) ([]ItemAmount, error) {
	if s == nil || !s.UnitEconomyActive() {
		return aggregateAmounts(lines)
	}
	m := make(map[FarmItem]int64)
	for _, a := range lines {
		if !a.Item.valid() || a.Quantity <= 0 {
			return nil, ErrEconomyInvalid
		}
		n := m[a.Item] + int64(a.Quantity)
		limit := int64(recipeStackLimit(s, a.Item)) * BagSlots
		if n <= 0 || n > limit || n > math.MaxInt32 {
			return nil, ErrEconomyInvalid
		}
		m[a.Item] = n
	}
	out := make([]ItemAmount, 0, len(m))
	for item, n := range m {
		out = append(out, ItemAmount{item, int(n)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Item < out[j].Item })
	return out, nil
}

func (s *State) unitRecipeDefinition(d RecipeDefinition) RecipeDefinition {
	if s == nil || !s.UnitEconomyActive() {
		return d
	}
	d.UnitEconomy = true
	for i, a := range d.Inputs {
		d.Inputs[i] = s.AmountUnits(a)
	}
	for i, a := range d.Outputs {
		d.Outputs[i] = s.AmountUnits(a)
	}
	return d
}
