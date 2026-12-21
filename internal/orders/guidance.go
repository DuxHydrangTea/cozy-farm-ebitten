package orders

import f "cozyfarm.local/golang/internal/farm"

// Guidance projects the currently shown crop offer and tomorrow's posted crop.
// ChestTake is advice only: Chest stock is never counted in a hand-in until
// the player brings it. Balance and MarketValue are projections for this lot
// at the shown payment mode, not guaranteed credits or new trade quotes.
type Guidance struct {
	Missing, ChestTake, Remaining, Balance, CoinSpace, MarketValue, FertSpace int
	NextItem, NextAmount, NextLevel                                           int
}

// Guide mirrors the original courier_plan without running any transaction.
// The caller supplies the current painted order quote (including mixed pay).
func Guide(g *f.State, shown Offer) (p Guidance) {
	if g == nil || g.Day < 1 || g.Day > f.LastDay {
		return
	}
	if shown.Item > 0 && shown.Item < f.NumItems && shown.day == g.Day {
		p.Missing = max(0, shown.Amount-shown.Stock)
		p.ChestTake = min(p.Missing, max(0, g.Stash[shown.Item]))
		p.Remaining = max(0, shown.Stock-shown.Amount)
		p.Balance = g.Coins + shown.Coins
		p.CoinSpace = max(0, p.Balance-CoinMax)
		p.MarketValue = f.MarketQuote(shown.Item, g.Day) * shown.Amount
		if shown.BagFull {
			p.FertSpace = max(0, shown.Fertilizer-(f.InventoryLimit-shown.bagFert))
		}
	}
	if g.Day < f.LastDay {
		next := g.Day + 1
		rule := f.Rule(f.DailyRequestCrop(next))
		p.NextItem = rule.Produce
		p.NextAmount = orderAmount(next, rule.Produce)
		p.NextLevel = rule.Level
	}
	return
}

func orderAmount(day, item int) int { return 2 + (day+item)%3 }
