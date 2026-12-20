package outlook

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/quests"
	"cozyfarm.local/golang/internal/trade"
)

type Need struct{ Item, Required, Bag, Chest, Seek, Held, KeepGap int }
type LandView struct {
	Valid, Achieved, Next                                                                              bool
	Target, CoinCost, CoinGap, PlotsNow, PlotsTarget, AnimalsNow, AnimalsTarget, WheatNow, WheatTarget int
	PensNow, PensTarget                                                                                [6]int
	Direct, Raw                                                                                        [farm.NumItems]int
	Needs                                                                                              [3]Need
	Goal                                                                                               string
}

func caps(g *farm.State, lev int) (p [6]int, sum int) {
	for b := farm.Chicken; b <= farm.Bee; b++ {
		if b-1 > lev {
			continue
		}
		p[b] = min(farm.BeastCapacity(lev), len(g.Animals))
		sum += p[b]
	}
	return p, min(sum, len(g.Animals))
}
func ingredients(item, n, depth int, stock, raw *[farm.NumItems]int) {
	used := min(n, max(0, stock[item]))
	stock[item] -= used
	n -= used
	if n == 0 {
		return
	}
	if depth < 6 {
		if mats, ok := trade.StandardMaterialsFor(item, 4); ok {
			for _, m := range mats {
				if m.Item > 0 && m.Amount > 0 {
					ingredients(m.Item, m.Amount*n, depth+1, stock, raw)
				}
			}
			return
		}
	}
	raw[item] += n
}
func Land(g *farm.State, target int) (v LandView) {
	if g == nil || g.Level < 0 || g.Level > 4 || target < 1 || target > 4 {
		return
	}
	v.Valid, v.Achieved, v.Next, v.Target = true, target <= g.Level, target == g.Level+1, target
	v.PlotsNow, v.PlotsTarget = farm.PlotCapacity(g.Level), farm.PlotCapacity(target)
	v.WheatNow, v.WheatTarget = farm.WheatDaylightSeconds(g.Level), farm.WheatDaylightSeconds(target)
	v.PensNow, v.AnimalsNow = caps(g, g.Level)
	v.PensTarget, v.AnimalsTarget = caps(g, target)
	for k := g.Level; k < target; k++ {
		m, coins, _ := trade.NextDeedMaterials(k)
		v.CoinCost += coins
		for _, q := range m {
			if q.Item > 0 {
				v.Direct[q.Item] += q.Amount
			}
		}
	}
	v.CoinGap = max(0, v.CoinCost-g.Coins)
	stock := g.Inv
	short := v.Direct
	for i, n := range short {
		u := min(max(0, stock[i]), n)
		stock[i] -= u
		short[i] -= u
	}
	for i, n := range short {
		if n > 0 {
			ingredients(i, n, 0, &stock, &v.Raw)
		}
	}
	var reserve [farm.NumItems]int
	if v.Next {
		for _, slots := range g.Quests {
			for _, q := range slots {
				if q.Status == quests.Active && q.PlayableDeadline() == g.Day && q.Item > 0 && q.Item < farm.NumItems && q.Qty > 0 {
					reserve[q.Item] = min(g.Inv[q.Item], reserve[q.Item]+q.Qty)
				}
			}
		}
		if q := orders.Quote(g, false); q.Status == orders.Ready {
			reserve[q.Item] += min(q.Amount, max(0, g.Inv[q.Item]-reserve[q.Item]))
		}
	}
	materials, _, _ := trade.NextDeedMaterials(target - 1)
	for i, m := range materials {
		if m.Item == 0 {
			continue
		}
		bag := max(0, g.Inv[m.Item])
		gap := max(0, m.Amount-bag)
		chest := min(gap, max(0, g.Stash[m.Item]))
		held := reserve[m.Item]
		v.Needs[i] = Need{m.Item, m.Amount, bag, chest, gap - chest, held, max(0, m.Amount-max(0, bag-held))}
	}
	if g.Level == 4 {
		v.Goal = endGoal(g)
	}
	return
}
func endGoal(g *farm.State) string {
	if g.Inv[farm.WoolCake] > 0 {
		if g.Coins > trade.CoinLimit-farm.MarketQuote(farm.WoolCake, g.Day) {
			return "pouch"
		}
		return "sell-cake"
	}
	if g.Stash[farm.WoolCake] > 0 {
		return "fetch-cake"
	}
	for _, p := range []struct {
		item, beast int
		key         string
	}{{farm.Honey, farm.Bee, "bee"}, {farm.Wool, farm.Sheep, "sheep"}} {
		if g.Inv[p.item] > 0 {
			continue
		}
		if g.Stash[p.item] > 0 {
			return "fetch-" + p.key
		}
		ready, hungry, busy := false, false, false
		for _, a := range g.Animals {
			if a.Kind != p.beast {
				continue
			}
			if a.Progress >= 1 {
				ready = true
			} else if a.Feed <= 0 && a.Progress <= .999 {
				hungry = true
			} else {
				busy = true
			}
		}
		if ready {
			if g.Inv[farm.Fertilizer] >= farm.InventoryLimit {
				return "space-" + p.key
			}
			return "collect-" + p.key
		}
		if hungry && farm.HasAnimalRation(g, p.beast) {
			return "feed-" + p.key
		}
		if busy {
			return "wait-" + p.key
		}
		if hungry {
			return "find-feed-" + p.key
		}
		clone := *g
		if !clone.AddAnimal(p.beast) {
			return "no-room-" + p.key
		}
		cost := trade.AnimalCost(p.beast)
		if g.Coins < cost {
			return "save-" + p.key
		}
		return "buy-" + p.key
	}
	if g.Inv[farm.Wheat] < 2 {
		if g.Stash[farm.Wheat] >= 2-g.Inv[farm.Wheat] {
			return "fetch-wheat"
		}
		return "grow-wheat"
	}
	return "craft-cake"
}
