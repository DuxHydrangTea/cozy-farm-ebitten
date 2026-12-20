package trade

// AnimalCost returns the exact Livestock counter price without needing a mock sale.
func AnimalCost(species int) int {
	if species <= 0 || species >= len(stockPrice) {
		return 0
	}
	return stockPrice[species]
}
