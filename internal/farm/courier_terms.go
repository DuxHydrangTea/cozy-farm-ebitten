package farm

// DailyRequestCrop is fixed by the date, regardless of when the plot or
// counter is visited. The same rule is used by automatic feed reservations.
func DailyRequestCrop(day int) int { return courierCrop(day) }

// BaseQuote is the neutral, non-peak unit price used by the optional Courier.
func BaseQuote(item int) int {
	if item <= 0 || item >= len(marketBase) {
		return 0
	}
	return marketBase[item]
}
