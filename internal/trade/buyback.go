package trade

import f "cozyfarm.local/golang/internal/farm"

type lot struct{ day, item, count, unit, total int }

func (l lot) usable(g *f.State) bool {
	return g != nil && l.day == g.Day && MarketCategory(l.item) != MarketAll && l.count > 0 && l.count <= 5 && l.unit > 0 && l.unit <= CoinLimit/f.InventoryLimit && l.total == l.count*l.unit
}

type BuybackQuote struct {
	Item, Count, Unit, Total, Bag, BagAfter, Coins, CoinsAfter int
	Reason                                                     string
	Day                                                        int
}
type Buyback struct {
	origin lot
	review BuybackQuote
	armed  bool
}

func (v *Buyback) Cancel() {
	if v != nil {
		v.review = BuybackQuote{}
		v.armed = false
	}
}
func (v *Buyback) Armed() bool { return v != nil && v.armed }
func (v *Buyback) Quote(g *f.State) (q BuybackQuote) {
	if v == nil || !v.origin.usable(g) || !onSite(g, Market) {
		return
	}
	a := v.origin
	q = BuybackQuote{Item: a.item, Count: a.count, Unit: a.unit, Total: a.total, Bag: g.Inv[a.item], Coins: g.Coins, Day: g.Day}
	q.BagAfter = q.Bag + a.count
	q.CoinsAfter = q.Coins - a.total
	switch {
	case q.Coins < a.total || q.Coins > CoinLimit:
		q.Reason = "Not enough coins"
	case q.Bag < 0 || q.Bag > f.InventoryLimit-a.count:
		q.Reason = "Bag is full"
	}
	return
}

// Press consumes at most one reviewed same-day sale. The desktop owns
// fresh press/release and disjoint pointer gates, as for other reviews.
func (v *Buyback) Press(g *f.State, shown BuybackQuote) (r Receipt, committed bool) {
	if v == nil || shown.Item == 0 || shown != v.Quote(g) {
		v.Cancel()
		return Receipt{Message: "The offer changed. Review it again."}, false
	}
	if shown.Reason != "" {
		v.Cancel()
		return Receipt{Message: shown.Reason}, false
	}
	if !v.armed {
		v.review = shown
		v.armed = true
		return Receipt{Message: "Review the last sale before buying it back."}, false
	}
	if v.review != shown {
		v.Cancel()
		return Receipt{Message: "The offer changed. Review it again."}, false
	}
	g.Inv[shown.Item], g.Coins = shown.BagAfter, shown.CoinsAfter
	*v = Buyback{}
	return Receipt{Label: "Buyback", Message: "Last Market sale bought back.", Item: shown.Item, Count: shown.Count, DeltaCoins: -shown.Total}, true
}
