package river

// MigrateUnitAnimalGoods converts only owned, uncollected production on the
// detached, already marked V12 migration candidate. Timers, identities,
// stages, feed and non-product legacy goods remain unchanged.
func (s *State) MigrateUnitAnimalGoods() error {
	if !s.UnitEconomyActive() {
		return ErrUnitEconomyMigration
	}
	// Validate every prospective conversion before mutating any object.
	for _, o := range s.Objects {
		if o.Kind.Pen() {
			for _, a := range o.Herd {
				if a.Goods < 0 || a.Goods > 3 {
					return ErrUnitEconomyMigration
				}
			}
		}
		if o.Hive != nil && (o.Kind != Hive || o.Hive.Honey < 0 || o.Hive.Honey > HiveCapacity(o.Hive.Level)) {
			return ErrUnitEconomyMigration
		}
	}
	for i := range s.Objects {
		o := &s.Objects[i]
		if o.Kind.Pen() {
			factor := s.PenGoodsYield(o.Kind)
			for j := range o.Herd {
				o.Herd[j].Goods *= factor
			}
		}
		if o.Hive != nil {
			o.Hive.Honey *= s.ItemYield(HoneyItem)
		}
	}
	return nil
}
