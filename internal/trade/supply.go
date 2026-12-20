package trade

import (
	f "cozyfarm.local/golang/internal/farm"
	"fmt"
)

func dailySupply(g *f.State, batch bool) []Offer {
	if !onSite(g, Market) || g.Level < 1 || g.Day < 1 || g.Day > f.LastDay {
		return nil
	}
	b := 1 + (g.Day-1)%5
	if g.Level < stockUnlock[b] {
		return nil
	}
	n := 0
	for _, a := range g.Animals {
		if a.Kind == b {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	item := stockProduct[b]
	p := f.MarketQuote(item, g.Day)
	price := p + (p+3)/4
	o := base(g, Market, batch)
	o.Key = "supply"
	o.Item = item
	o.Unit = price
	o.Total = price
	o.Count = 1
	o.Label = "Daily supply: " + f.ItemName(item)
	o.Detail = fmt.Sprintf("Producer: %s | One purchase per day", stockNames[b])
	o.watched[item] = g.Inv[item]
	o.beasts[b] = n
	switch {
	case g.MarketSupplyDay >= g.Day:
		o.Reason = "Daily supply already bought"
	case g.Inv[item] < 0 || g.Inv[item] >= f.InventoryLimit:
		o.Reason = "Bag is full"
	case g.Coins < price || g.Coins > CoinLimit:
		o.Reason = "Not enough coins"
	}
	return []Offer{o}
}
