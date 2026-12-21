// Package orders implements the optional standard daily Harvest Market Courier
// and conservative combined-delivery previews from the same original state.
package orders

import (
	f "cozyfarm.local/golang/internal/farm"
	w "cozyfarm.local/golang/internal/world"
)

const CoinMax = 1000000000

type Status int

const (
	Unavailable Status = iota
	Claimed
	MissingStock
	PouchFull
	Ready
)

type Offer struct {
	Status                                           Status
	Item, Amount, Base, Reward, Stock, RequiredLevel int
	Coins, Fertilizer                                int
	BagFull, Mixed                                   bool
	day, paid, bagFert, purse                        int
}

func Quote(g *f.State, mix bool) (o Offer) {
	if g == nil || g.Day < 2 || g.Day > f.LastDay {
		return
	}
	c := f.DailyRequestCrop(g.Day)
	r := f.Rule(c)
	if !f.CanPlant(c, g.Day, g.Level) || g.Inv[r.Produce] < 0 {
		o.RequiredLevel = r.Level
		return
	}
	item := r.Produce
	base := f.BaseQuote(item)
	if base <= 0 {
		return
	}
	n := orderAmount(g.Day, item)
	reward := (base*n*5 + 3) / 4
	o = Offer{Item: item, Amount: n, Base: base, Reward: reward, Stock: g.Inv[item], RequiredLevel: r.Level, Coins: reward, Mixed: mix, day: g.Day, paid: g.OrderClaimDay, purse: g.Coins}
	if mix {
		fee := 2 * f.MarketQuote(f.Fertilizer, g.Day)
		if fee <= 0 || fee >= reward {
			return
		}
		o.Coins -= fee
		o.Fertilizer = 2
		o.bagFert = g.Inv[f.Fertilizer]
	}
	switch {
	case g.OrderClaimDay >= g.Day:
		o.Status = Claimed
	case o.Stock < n:
		o.Status = MissingStock
	default:
		o.BagFull = mix && (o.bagFert < 0 || o.bagFert > f.InventoryLimit-o.Fertilizer)
		if g.Coins < 0 || g.Coins > CoinMax-o.Coins {
			o.Status = PouchFull
		} else {
			o.Status = Ready
		}
	}
	return
}
func AtMarket(g *f.State) bool {
	return g != nil && g.Area == f.Town && w.Dist2(g.Player, w.Stalls[3]) <= 130*130
}
func Deliver(g *f.State, q Offer) bool {
	if q.Status != Ready || q.BagFull || !AtMarket(g) || Quote(g, q.Mixed) != q {
		return false
	}
	g.Inv[q.Item] -= q.Amount
	g.Inv[f.Fertilizer] += q.Fertilizer
	g.Coins += q.Coins
	g.OrderClaimDay = g.Day
	return true
}
