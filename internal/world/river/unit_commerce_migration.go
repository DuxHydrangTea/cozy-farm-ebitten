package river

import "fmt"

// MigrateUnitCommerce scales the legacy commerce records on a detached V12
// candidate after the unit-economy marker is set. No payouts are replayed.
// The caller migrates wallet, pending shipping and LastPayment independently.
// Fair entries reserve one legacy lot each, so their implicit quantity is
// interpreted in current units; claims and return bits are untouched.
func (s *State) MigrateUnitCommerce() error {
	if s == nil || !s.UnitEconomyActive() || s.Economy == nil {
		return fmt.Errorf("unit commerce: invalid migration candidate")
	}
	e := s.Economy
	var stall *PlayerStall
	var receipt *ShipmentReceipt
	scale := func(n, factor int) (int, error) {
		// Divide before multiplication to avoid overflow even on native int64
		// and keep saved integers representable in WASM (int32).
		const maxPortable = int64(1<<31 - 1)
		if n < 0 || factor <= 0 || int64(n) > maxPortable/int64(factor) {
			return 0, fmt.Errorf("unit commerce: quantity/coin overflow")
		}
		return int(int64(n) * int64(factor)), nil
	}
	if old := e.PlayerStall; old != nil {
		if old.UnitEconomy || !old.Valid() {
			return fmt.Errorf("unit commerce: invalid legacy stall")
		}
		m := *old
		m.Sales = append([]StallSale(nil), old.Sales...)
		m.IsOpen = false
		m.UnitEconomy = true
		for i := range m.Slots {
			x := &m.Slots[i]
			if *x == (StallSlot{}) {
				continue
			}
			factor := s.ItemYield(x.Item)
			var err error
			if x.Quantity, err = scale(x.Quantity, factor); err != nil {
				return err
			}
			if x.Sold, err = scale(x.Sold, factor); err != nil {
				return err
			}
			x.BasePrice = s.ItemPrice(x.Item)
			p, ok := s.StallUnitPrice(x.Item, x.Percent)
			if !ok {
				return fmt.Errorf("unit commerce: stall repricing failed")
			}
			x.UnitPrice = p
		}
		for i := range m.Sales {
			x := &m.Sales[i]
			var err error
			// Historical receipts keep old lot quantity and exact rounding.
			x.LegacyLot = true
			if x.BasePrice, err = scale(x.BasePrice, 100); err != nil {
				return err
			}
			if x.UnitPrice, err = scale(x.UnitPrice, 100); err != nil {
				return err
			}
		}
		for _, n := range []*int{&m.TodayRevenue, &m.TodayCollected, &m.UnclaimedCoins} {
			value, err := scale(*n, 100)
			if err != nil {
				return err
			}
			*n = value
		}
		bumpMarketRevision(&m.Revision)
		if !m.Valid() {
			return fmt.Errorf("unit commerce: converted stall invalid")
		}
		stall = &m
	}
	if old := e.LatestReceipt; old != nil {
		if old.LegacyLot || !old.valid(e.LastPaidDay) {
			return fmt.Errorf("unit commerce: invalid legacy shipment receipt")
		}
		r := *old
		r.Lines = append([]ShipmentLine(nil), old.Lines...)
		var err error
		if r.Total, err = scale(r.Total, 100); err != nil {
			return err
		}
		// A receipt is one displayed unit system. Convert every line when
		// exact, otherwise retain every historical lot and label the receipt.
		for _, line := range r.Lines {
			price, err := scale(line.UnitPrice, 100)
			if err != nil {
				return err
			}
			if price%s.ItemYield(line.Item) != 0 {
				r.LegacyLot = true
			}
		}
		for i := range r.Lines {
			line := &r.Lines[i]
			if line.UnitPrice, err = scale(line.UnitPrice, 100); err != nil {
				return err
			}
			if !r.LegacyLot {
				factor := s.ItemYield(line.Item)
				if line.Quantity, err = scale(line.Quantity, factor); err != nil {
					return err
				}
				line.UnitPrice /= factor
			}
		}
		if !r.validFor(s, e.LastPaidDay) {
			return fmt.Errorf("unit commerce: converted shipment receipt invalid")
		}
		receipt = &r
	}
	e.PlayerStall = stall
	e.LatestReceipt = receipt
	return nil
}
