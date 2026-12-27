package river

// BuildCost is the common purchase/craft projection. Authored Catalog.Cost
// and the warehouse override stay in base denomination; crafting reuses
// the original half-base material requirement, never scaled currency.
func (s *State) BuildCost(kind Kind, craft bool) int {
	if kind < 0 || kind >= Count {
		return 0
	}
	base := Catalog[kind].Cost
	if kind == Shed {
		base = WarehouseBuildPrice
	}
	if craft {
		return (base + 1) / 2
	}
	return s.CoinScale(base)
}
