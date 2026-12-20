package errands

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/trade"
)

// CounterNote describes a one-unit alternative; it neither reserves stock nor
// uses the transaction API. A chest amount means available there, never on hand.
type CounterNote struct {
	Status                                      string
	Kind                                        string
	Ready, CoinsGap                             int
	Item, Beast, Missing, Chest, Price, Balance int
}

func gap(g *farm.State, mats [3]trade.MaterialQuote, n *CounterNote) bool {
	for _, m := range mats {
		if m.Item <= 0 || g.Inv[m.Item] >= m.Amount {
			continue
		}
		n.Item = m.Item
		n.Missing = m.Amount - g.Inv[m.Item]
		n.Chest = min(n.Missing, max(0, g.Stash[m.Item]))
		return true
	}
	return false
}
func Counter(g *farm.State, s Stop) (n CounterNote) {
	if g == nil || !s.Valid() {
		return
	}
	n.Status = "no stock"
	rows := trade.Rows(g, int(s)-1, false)
	switch s {
	case Seeds, Animals:
		role := "buy-seed"
		if s == Animals {
			role = "buy-animal"
			full := true
			for _, a := range g.Animals {
				if a.Kind == 0 {
					full = false
					break
				}
			}
			if full {
				n.Status = "herd full"
				return
			}
		}
		least := -1
		for _, o := range rows {
			if o.Key != role {
				continue
			}
			if o.Reason == "Not enough coins" {
				d := max(0, o.Total-g.Coins)
				if least < 0 || d < least {
					least = d
				}
			}
			if o.Reason != "" {
				continue
			}
			n.Ready++
			if n.Kind == "" || o.Total < n.Price {
				n.Kind = role
				n.Price = o.Total
				n.Balance = g.Coins - o.Total
				if s == Seeds {
					n.Item = o.Item
				} else {
					n.Beast = o.Item
				}
			}
		}
		if n.Ready > 0 {
			n.Status = "ready"
		} else if least >= 0 {
			n.Status = "coins"
			n.CoinsGap = least
		} else if s == Seeds {
			n.Status = "seed space"
		} else {
			n.Status = "pens full"
		}
	case Tools:
		mats, coins, ok := trade.NextDeedMaterials(g.Level)
		if !ok {
			n.Status = "all deeds"
			return
		}
		n.Price, n.Balance = coins, g.Coins-coins
		n.CoinsGap = max(0, coins-g.Coins)
		if gap(g, mats, &n) {
			n.Kind = "deed material"
			n.Status = "materials"
			if n.CoinsGap > 0 {
				n.Status = "coins and materials"
			}
		} else if n.CoinsGap > 0 {
			n.Kind = "deed coins"
			n.Status = "coins"
		} else {
			n.Kind = "deed ready"
			n.Status = "ready"
			n.Ready = 1
		}
	case Market:
		quote := orders.Quote(g, false)
		keep := quote.Item != 0 && quote.Status != orders.Claimed && quote.Status != orders.Unavailable
		owned, held := false, false
		for _, o := range rows {
			if o.Key != "sell" {
				continue
			}
			owned = true
			if o.Reason != "" {
				continue
			}
			n.Ready++
			if keep && o.Item == quote.Item && g.Inv[o.Item] <= quote.Amount {
				held = true
				continue
			}
			if n.Kind == "" || o.Unit > n.Price {
				n.Kind = "sell"
				n.Item = o.Item
				n.Price = o.Unit
				n.Balance = g.Coins + o.Unit
			}
		}
		if n.Ready > 0 {
			n.Status = "ready"
		} else if owned {
			n.Status = "pouch full"
		}
		if held && n.Kind == "" {
			n.Kind = "courier only"
			n.Item = quote.Item
		}
	case Recipes:
		var item, price int
		for _, o := range rows {
			if o.Key == "faye-sale" {
				item, price = o.Item, o.Unit
				break
			}
		}
		if item <= 0 {
			return
		}
		n.Item, n.Price = item, price
		n.CoinsGap = max(0, price-(trade.CoinLimit-g.Coins))
		if g.Inv[item] > 0 {
			n.Kind = "special in bag"
			if n.CoinsGap > 0 {
				n.Status = "pouch full"
			} else {
				n.Status = "ready"
				n.Ready = 1
			}
			return
		}
		if g.Stash[item] > 0 {
			n.Kind = "special in chest"
			n.Status = "in chest"
			return
		}
		if mats, ok := trade.StandardMaterialsFor(item, g.Level); ok {
			if gap(g, mats, &n) {
				n.Kind = "special material"
			} else {
				n.Kind = "special cook"
			}
		}
	}
	return
}
