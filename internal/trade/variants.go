package trade

import (
	"fmt"

	f "cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/world"
)

type MarketFilter int

const (
	MarketAll MarketFilter = iota
	MarketHarvest
	MarketPen
	MarketPrepared
)

func MarketCategory(item int) MarketFilter {
	switch item {
	case f.Wheat, f.Berry, f.Melon, f.Pumpkin, f.SnowTurnip, f.Sunflower, f.MoonPlum:
		return MarketHarvest
	case f.Egg, f.DuckEgg, f.Milk, f.Wool, f.Honey, f.Fertilizer:
		return MarketPen
	case f.Bread, f.Cheese, f.WoolCake, f.BerryTart, f.SunflowerCrunch, f.MoonPreserve:
		return MarketPrepared
	}
	return MarketAll
}

type Keep struct{ Deed, Recipe, Starter, Courier, Spare int }

func MarketKeep(g *f.State, item int) (r Keep) {
	if g == nil || item <= 0 || item >= f.NumItems || g.Inv[item] < 0 {
		return
	}
	if mats, _, ok := NextDeedMaterials(g.Level); ok {
		for _, m := range mats {
			if m.Item == item {
				r.Deed += m.Amount
			}
		}
	}
	for _, rec := range recipes {
		if rec.key != "craft" || g.Level < rec.level {
			continue
		}
		for _, m := range rec.mats {
			if m.item == item {
				r.Recipe = max(r.Recipe, m.n)
			}
		}
	}
	if g.Level == 0 && item == f.Wheat {
		r.Starter = 1
	}
	q := orders.Quote(g, false)
	if q.Item == item && q.Status != orders.Claimed && q.Status != orders.Unavailable {
		r.Courier = q.Amount
	}
	r.Spare = max(0, g.Inv[item]-r.Deed-r.Recipe-r.Starter-r.Courier)
	return
}

type Variants struct {
	Filter  MarketFilter
	Surplus bool
	Buyback Buyback
}

func (v *Variants) Options(g *f.State, c int, batch bool) []Offer {
	if g == nil {
		return nil
	}
	rows := Rows(g, c, batch)
	if c == Land {
		if p := CourierDeedQuote(g); p.Item != 0 {
			rows = append(rows, p.offer())
		}
		return rows
	}
	if c != Market || v == nil || v.Filter == MarketAll && !v.Surplus {
		return rows
	}
	keep := make([]Offer, 0, len(rows))
	for _, o := range rows {
		if v.Filter != MarketAll && (o.Key != "sell" || MarketCategory(o.Item) != v.Filter) {
			continue
		}
		if o.Key == "sell" && v.Surplus {
			r := MarketKeep(g, o.Item)
			o.Count = max(1, min(o.Count, r.Spare))
			o.Total = o.Count * o.Unit
			if r.Spare == 0 {
				o.Reason = "No unreserved stock"
			}
			o.Detail = fmt.Sprintf("Spare %d | Hold %d | %d g each | Bag %d", r.Spare, r.Deed+r.Recipe+r.Starter+r.Courier, o.Unit, g.Inv[o.Item])
		}
		keep = append(keep, o)
	}
	return keep
}

// Apply commits only the exactly shown variant under the current display mode.
func (v *Variants) Apply(g *f.State, shown Offer) (Receipt, bool) {
	if shown.Key == "courier-deed" {
		q := CourierDeedQuote(g)
		if q.Item == 0 || q.offer() != shown {
			return Receipt{Message: "The offer changed. Review it again."}, false
		}
		return CourierDeedApply(g, q)
	}
	if v == nil || shown.Counter != Market {
		return Apply(g, shown)
	}
	if !onSite(g, Market) {
		return Receipt{Message: "Move closer to the counter."}, false
	}
	var o Offer
	found := false
	for _, cur := range v.Options(g, Market, shown.batch) {
		if cur.Key == shown.Key && cur.Item == shown.Item {
			o = cur
			found = true
			break
		}
	}
	if !found || o != shown {
		v.Buyback.Cancel()
		return Receipt{Message: "The offer changed. Review it again."}, false
	}
	if o.Reason != "" {
		v.Buyback.Cancel()
		return Receipt{Message: o.Reason}, false
	}
	var receipt Receipt
	var success bool
	if o.Key == "sell" && v.Surplus {
		if o.Item <= 0 || o.Item >= f.NumItems || o.Count < 1 || o.Count > MarketKeep(g, o.Item).Spare ||
			g.Inv[o.Item] < o.Count || g.Coins < 0 || g.Coins > CoinLimit-o.Total {
			return Receipt{Message: "No unreserved stock"}, false
		}
		g.Inv[o.Item] -= o.Count
		g.Coins += o.Total
		receipt = Receipt{Label: o.Label, Message: "Goods sold at today's market rate.", Item: o.Item, Count: o.Count, DeltaCoins: o.Total}
		success = true
	} else {
		receipt, success = Apply(g, o)
	}
	if success {
		v.Buyback = Buyback{}
		if o.Key == "sell" && receipt.Count == o.Count && receipt.DeltaCoins == o.Total {
			v.Buyback.origin = lot{day: g.Day, item: o.Item, count: o.Count, unit: o.Unit, total: o.Total}
		}
	}
	return receipt, success
}

const DeedClaimed = "Courier delivery already used today"

type CourierDeed struct {
	Item, OrderUnits, Price, Discount int
	Needs                             [f.NumItems]int
	Reason                            string
	purse, day, level, claim          int
	watch                             [f.NumItems]int
}

func CourierDeedQuote(g *f.State) (q CourierDeed) {
	if g == nil || g.Area != f.Town || !(world.Dist2(g.Player, world.Stalls[Land]) <= 130*130) {
		return
	}
	mats, base, ok := NextDeedMaterials(g.Level)
	if !ok {
		return
	}
	o := orders.Quote(g, false)
	if o.Item == 0 || o.Status == orders.Unavailable {
		return
	}
	q.Item, q.OrderUnits = o.Item, o.Amount
	q.Discount = min(base/5, o.Reward*11/10)
	q.Price = base - q.Discount
	q.Needs[o.Item] = o.Amount
	for _, m := range mats {
		if m.Item > 0 {
			q.Needs[m.Item] += m.Amount
		}
	}
	q.purse, q.day, q.level, q.claim = g.Coins, g.Day, g.Level, g.OrderClaimDay
	for i, n := range q.Needs {
		if n > 0 {
			q.watch[i] = g.Inv[i]
		}
	}
	switch {
	case o.Status == orders.Claimed:
		q.Reason = DeedClaimed
	case g.Coins < q.Price || g.Coins > CoinLimit:
		q.Reason = "Not enough coins"
	default:
		for i, n := range q.Needs {
			if n > 0 && (g.Inv[i] < n || g.Inv[i] > f.InventoryLimit) {
				q.Reason = "Missing materials"
				break
			}
		}
	}
	return
}
func (q CourierDeed) offer() Offer {
	label := fmt.Sprintf("Deed + Courier | Save %d g", q.Discount)
	detail := ""
	var delta [f.NumItems]int
	for i, n := range q.Needs {
		if n <= 0 {
			continue
		}
		if detail != "" {
			detail += ", "
		}
		detail += fmt.Sprintf("%d %s", n, f.ItemName(i))
		delta[i] = -n
	}
	return Offer{Counter: Land, Item: q.Item, Count: 1, Unit: q.Price, Total: q.Price, Key: "courier-deed", Label: label, Reason: q.Reason, Detail: detail, day: q.day, level: q.level, coins: q.purse, watched: q.watch, delta: delta}
}
func CourierDeedApply(g *f.State, shown CourierDeed) (Receipt, bool) {
	if shown.Item <= 0 || shown.Price <= 0 || CourierDeedQuote(g) != shown {
		return Receipt{Message: "The offer changed. Review it again."}, false
	}
	if shown.Reason != "" {
		return Receipt{Message: shown.Reason}, false
	}
	next := g.Inv
	for i, n := range shown.Needs {
		next[i] -= n
	}
	g.Inv = next
	g.Coins -= shown.Price
	g.Level++
	g.OrderClaimDay = g.Day
	return Receipt{Label: shown.offer().Label, Message: "Deed upgraded with today's Courier delivery.", Item: shown.Item, Count: 1, DeltaCoins: -shown.Price}, true
}
