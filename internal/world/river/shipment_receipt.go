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

func (r *ShipmentReceipt) valid(lastPaidDay int) bool {
	if r == nil {
		return true // receipt field is absent in older saves
	}
	if r.PaidDay < 0 || r.PaidDay > lastPaidDay || r.Total <= 0 ||
		len(r.Lines) == 0 || len(r.Lines) >= int(FarmItemCount) {
		return false
	}
	sum := 0
	prior := FarmItem(-1)
	for _, line := range r.Lines {
		// Only product kinds formerly eligible for shipping are valid.
		// Do not require a historical price to equal today's catalog price.
		if line.Item <= prior || !line.Item.valid() || line.Item < produceBase || line.Item == RationItem ||
			line.Quantity <= 0 || line.Quantity > ledgerLimit || line.UnitPrice <= 0 ||
			line.UnitPrice > (r.Total-sum)/line.Quantity {
			return false
		}
		sum += line.Quantity * line.UnitPrice
		prior = line.Item
	}
	return sum == r.Total
}
