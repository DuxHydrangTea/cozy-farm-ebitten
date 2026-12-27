package river

import (
	"fmt"
)

// L2 and L3 publish module-specific migration methods on State. Requiring
// every module prevents a standalone development lane from creating a
// partially scaled V12 save. In the integrated candidate all are present.
type unitEconomyModuleMigrations interface {
	MigrateUnitAnimalGoods() error
	MigrateUnitCommerce() error
	MigrateUnitEconomyRecipesAndOrders() error
	MigrateUnitCollection() error
}

// StageUnitEconomyMigration upgrades only a reconciled V11 snapshot.
// Called once by desktop startup, before observed CAS publication. No
// separate wallet mutation or intermediate save is allowed.
func (s *State) StageUnitEconomyMigration() (*State, error) {
	if s == nil || s.Version != LivestockSaveVersion || !s.LivestockLifecycle || s.UnitEconomy || s.Realtime == nil || s.RealtimeRules == nil {
		return nil, ErrUnitEconomyMigration
	}
	t, err := detachedRealtimeState(s)
	if err != nil {
		return nil, err
	}
	t.UnitEconomy, t.Version = true, UnitEconomySaveVersion
	modules, ok := any(t).(unitEconomyModuleMigrations)
	if !ok {
		return nil, fmt.Errorf("%w: incomplete V12 module integration", ErrUnitEconomyMigration)
	}
	if err = t.migrateUnitCore(); err != nil {
		return nil, err
	}
	if err = modules.MigrateUnitAnimalGoods(); err != nil {
		return nil, fmt.Errorf("V12 animal goods: %w", err)
	}
	if err = modules.MigrateUnitCommerce(); err != nil {
		return nil, fmt.Errorf("V12 commerce: %w", err)
	}
	if err = modules.MigrateUnitEconomyRecipesAndOrders(); err != nil {
		return nil, fmt.Errorf("V12 recipes and orders: %w", err)
	}
	if err = modules.MigrateUnitCollection(); err != nil {
		return nil, fmt.Errorf("V12 collection: %w", err)
	}
	if err = t.ValidateLoaded(); err != nil {
		return nil, fmt.Errorf("V12 validation: %w", err)
	}
	return t, nil
}

// Core owns only wallet, last payment, bag, shipping, warehouse.
// Other modules own every escrow/receipt/reward and collection field.
func (s *State) migrateUnitCore() error {
	if !s.UnitEconomyActive() || s.Economy == nil {
		return ErrUnitEconomyMigration
	}
	var err error
	s.Coins, err = s.ScaleCoinChecked(s.Coins)
	if err != nil {
		return err
	}
	s.Economy.LastPayment, err = s.ScaleCoinChecked(s.Economy.LastPayment)
	if err != nil {
		return err
	}
	if s.Economy.Bag, err = s.scaleUnitMap(s.Economy.Bag); err != nil {
		return err
	}
	if s.Economy.Shipping, err = s.scaleUnitMap(s.Economy.Shipping); err != nil {
		return err
	}
	if s.Warehouse != nil {
		if s.Warehouse.Goods, err = s.scaleUnitMap(s.Warehouse.Goods); err != nil {
			return err
		}
	}
	return nil
}
func (s *State) scaleUnitMap(in map[FarmItem]int) (map[FarmItem]int, error) {
	if in == nil {
		return nil, nil
	}
	out := make(map[FarmItem]int, len(in))
	for item, qty := range in {
		a, err := s.ScaleAmountChecked(ItemAmount{Item: item, Quantity: qty})
		if err != nil {
			return nil, fmt.Errorf("V12 item %d: %w", item, err)
		}
		out[item] = a.Quantity
	}
	return out, nil
}
