package orders

import f "cozyfarm.local/golang/internal/farm"

// CourierKind indexes the same two-or-three choices as Odin's order board.
type CourierKind int

const (
	CropOrder CourierKind = iota
	Breakfast
	Specialty
)
const BreakfastLevel = 2
const SpecialtyLevel = 4

func CourierChoices(level int) int {
	if level >= SpecialtyLevel {
		return 3
	}
	return 2
}
func NextCourier(level int, from CourierKind, delta int) CourierKind {
	n := CourierChoices(level)
	i := max(0, min(int(from), n-1))
	d := max(-1, min(delta, 1))
	return CourierKind((i + n + d) % n)
}
func (k CourierKind) Level() int {
	switch k {
	case Breakfast:
		return BreakfastLevel
	case Specialty:
		return SpecialtyLevel
	}
	return 0
}

type Parcel struct {
	Kind                            CourierKind
	Status                          Status
	Goods, Stock                    [2]int
	Separate, Reward, RequiredLevel int
	purse, day, level, claim        int
}
type ParcelReceipt struct {
	Kind            CourierKind
	Goods           [2]int
	Qty, Coins, Day int
}

func QuoteParcel(g *f.State, k CourierKind) (p Parcel) {
	p.Kind = k
	p.RequiredLevel = k.Level()
	if g == nil || k < Breakfast || k > Specialty || g.Day < 2 || g.Day > f.LastDay || g.Level < p.RequiredLevel {
		return
	}
	p.purse, p.day, p.level, p.claim = g.Coins, g.Day, g.Level, g.OrderClaimDay
	if k == Breakfast {
		p.Goods = [2]int{f.Bread, f.Milk}
	} else if g.Day%2 == 1 {
		p.Goods = [2]int{f.SunflowerCrunch, f.Honey}
	} else {
		p.Goods = [2]int{f.MoonPreserve, f.Wool}
	}
	for i, item := range p.Goods {
		p.Stock[i] = g.Inv[item]
		p.Separate += f.MarketQuote(item, g.Day)
	}
	if k == Breakfast {
		p.Reward = p.Separate + (p.Separate+9)/10
	} else {
		p.Reward = p.Separate + (p.Separate*8+99)/100
	}
	// Pouch is only a blocker if both bag stacks can fulfill the parcel.
	// The farmhouse Chest is never included in the handoff.
	switch {
	case g.OrderClaimDay >= g.Day:
		p.Status = Claimed
	case p.Stock[0] < 1 || p.Stock[1] < 1:
		p.Status = MissingStock
	case p.purse < 0 || p.purse > CoinMax-p.Reward:
		p.Status = PouchFull
	default:
		p.Status = Ready
	}
	return
}

// DeliverParcel has no mixed-payment switch by design. Only the ordinary
// crop offer may redirect cash to two units of fertilizer.
func DeliverParcel(g *f.State, shown Parcel) (ParcelReceipt, bool) {
	if shown.Kind < Breakfast || shown.Kind > Specialty || shown.Status != Ready || shown.Reward <= 0 ||
		!AtMarket(g) || QuoteParcel(g, shown.Kind) != shown {
		return ParcelReceipt{}, false
	}
	inv := g.Inv
	for _, i := range shown.Goods {
		inv[i]--
	}
	g.Inv = inv
	g.Coins += shown.Reward
	g.OrderClaimDay = g.Day
	return ParcelReceipt{shown.Kind, shown.Goods, 2, shown.Reward, g.Day}, true
}
