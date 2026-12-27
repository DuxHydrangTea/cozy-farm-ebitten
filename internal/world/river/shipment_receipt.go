package river

// ShipmentLine records the price actually paid. Historical figures are not
// recalculated if future game updates rebalance the catalog.
type ShipmentLine struct {
	Item                FarmItem
	Quantity, UnitPrice int
}

type ShipmentReceipt struct {
	PaidDay, Total int
	Lines          []ShipmentLine
	LegacyLot      bool `json:"legacyLot,omitempty"`
}

func makeShipmentReceipt(day, total int, shipping map[FarmItem]int) *ShipmentReceipt {
	receipt := &ShipmentReceipt{PaidDay: day, Total: total}
	for id := FarmItem(0); id < FarmItemCount; id++ {
		if qty, price := shipping[id], id.Price(); qty > 0 && price > 0 {
			receipt.Lines = append(receipt.Lines, ShipmentLine{Item: id, Quantity: qty, UnitPrice: price})
		}
	}
	return receipt
}

func (s *State) makeShipmentReceipt(day, total int, shipping map[FarmItem]int) *ShipmentReceipt {
	receipt := &ShipmentReceipt{PaidDay: day, Total: total}
	for id := FarmItem(0); id < FarmItemCount; id++ {
		if qty, price := shipping[id], s.ItemPrice(id); qty > 0 && price > 0 {
			receipt.Lines = append(receipt.Lines, ShipmentLine{Item: id, Quantity: qty, UnitPrice: price})
		}
	}
	return receipt
}

func (r *ShipmentReceipt) validFor(s *State, lastPaidDay int) bool {
	if r != nil && r.LegacyLot && !s.UnitEconomyActive() {
		return false
	}
	return r.validate(lastPaidDay, s)
}
func (s *State) validShipmentReceipt(receipt *ShipmentReceipt, lastPaidDay int) bool {
	return receipt.validFor(s, lastPaidDay)
}
func (r *ShipmentReceipt) valid(lastPaidDay int) bool { return r.validate(lastPaidDay, nil) }
func (r *ShipmentReceipt) validate(lastPaidDay int, s *State) bool {
	if r == nil {
		return true // receipt field is absent in older saves
	}
	if r.PaidDay < 0 || r.PaidDay > lastPaidDay || r.Total <= 0 ||
		len(r.Lines) == 0 || len(r.Lines) >= int(FarmItemCount) {
		return false
	}
	unit := s != nil && s.UnitEconomyActive()
	if unit && r.Total > s.CoinBalanceLimit() {
		return false
	}
	sum := 0
	prior := FarmItem(-1)
	for _, line := range r.Lines {
		if line.Item <= prior || !line.Item.valid() || line.Item < produceBase || line.Item == RationItem {
			return false
		}
		limit := ledgerLimit
		if unit && !r.LegacyLot {
			// V11 paid receipts can legitimately convert an entire old
			// ledger to a larger quantity even if a future shipping cap is
			// lower. Historical receipt validation must preserve that.
			limit = max(s.ItemLedgerLimit(line.Item), ledgerLimit*s.ItemYield(line.Item))
		}
		// Only product kinds formerly eligible for shipping are valid.
		// Do not require a historical price to equal today's catalog price.
		if line.Quantity <= 0 || line.Quantity > limit || line.UnitPrice <= 0 || r.LegacyLot && line.UnitPrice%100 != 0 {
			return false
		}
		amount, ok := checkedCommerceProduct(line.Quantity, line.UnitPrice, r.Total-sum)
		if !ok {
			return false
		}
		sum += amount
		prior = line.Item
	}
	return sum == r.Total
}
