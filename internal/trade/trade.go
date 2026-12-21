// Package trade ports the actual counter transactions from Cozy Farm's shop.odin.
// It never opens a profile, mutates a chest or reads input. Offer is the exact
// offer last presented: changed dates, selected stock, purse or quantity must be
// presented again before a transaction can commit.
package trade

import (
	"cozyfarm.local/golang/internal/farm"
	"fmt"
)

const (
	Seeds     = 0
	Livestock = 1
	Land      = 2
	Market    = 3
	Cookbook  = 4
	Workshop  = 5
	CoinLimit = 1000000000
)

type Offer struct {
	delta                             [farm.NumItems]int
	beasts                            [6]int
	Counter, Item, Count, Unit, Total int
	Key, Label, Reason, Detail        string
	day, level, coins                 int
	batch                             bool
	watched                           [farm.NumItems]int
}
type Receipt struct {
	Label, Message          string
	Item, Count, DeltaCoins int
	BlockedSpecies          int
}

func onSite(g *farm.State, c int) bool {
	if g == nil {
		return false
	}
	t := g.Target()
	if c == Workshop {
		return g.Area == farm.Farm && t.Kind == "processor"
	}
	return g.Area == farm.Town && t.Kind == "stall" && t.Index == c
}

// Rows is also safe for read-only previews away from the counter. Apply requires real reach.
func Rows(g *farm.State, c int, batch bool) []Offer {
	if g == nil {
		return nil
	}
	var rows []Offer
	want := 1
	if batch {
		want = 5
	}
	makeO := func(item, n, unit, total int, key, label, reason, detail string, watch ...int) Offer {
		o := Offer{Counter: c, Item: item, Count: n, Unit: unit, Total: total, Key: key, Label: label, Reason: reason, Detail: detail, day: g.Day, level: g.Level, coins: g.Coins, batch: batch}
		for _, k := range watch {
			if k > 0 && k < farm.NumItems {
				o.watched[k] = g.Inv[k]
			}
		}
		return o
	}
	switch c {
	case Seeds:
		for k := farm.CropWheat; k <= farm.CropMoonPlum; k++ {
			r := farm.Rule(k)
			stock := g.Inv[r.Seed]
			n := max(1, min(want, g.Coins/r.Price, farm.InventoryLimit-stock))
			reason := ""
			switch {
			case g.Level < r.Level:
				reason = "Upgrade your farm first"
			case !farm.CanPlant(k, g.Day, g.Level):
				reason = "Out of season"
			case stock < 0 || stock > farm.InventoryLimit-n:
				reason = "Bag is full"
			case g.Coins < r.Price*n:
				reason = "Not enough coins"
			}
			rows = append(rows, makeO(r.Seed, n, r.Price, n*r.Price, "buy-seed", farm.ItemName(r.Seed), reason, fmt.Sprintf("%d g each | Bag: %d | Lv.%d", r.Price, stock, r.Level), r.Seed))
		}
		crop := [...]int{farm.CropBerry, farm.CropMelon, farm.CropPumpkin, farm.CropSnowTurnip}[farm.Season(g.Day)]
		r := farm.Rule(crop)
		cost := 3*farm.Rule(farm.CropWheat).Price + 2*r.Price
		reason := ""
		switch {
		case g.Level < r.Level:
			reason = "Upgrade your farm first"
		case g.Inv[farm.WheatSeed] < 0 || g.Inv[r.Seed] < 0 || g.Inv[farm.WheatSeed] > farm.InventoryLimit-3 || g.Inv[r.Seed] > farm.InventoryLimit-2:
			reason = "Bag is full"
		case g.Coins < cost:
			reason = "Not enough coins"
		}
		rows = append(rows, makeO(r.Seed, 5, 0, cost, "seed-basket", "Seasonal seed basket", reason, fmt.Sprintf("3 wheat seed + 2 %s", farm.ItemName(r.Seed)), farm.WheatSeed, r.Seed))
		reason = ""
		if g.Inv[farm.Wheat] < 2 {
			reason = "Need two wheat in bag"
		} else if g.Inv[farm.WheatSeed] < 0 || g.Inv[farm.WheatSeed] >= farm.InventoryLimit {
			reason = "Bag is full"
		}
		rows = append(rows, makeO(farm.WheatSeed, 1, 0, 0, "seed-barter", "Wheat seed exchange", reason, "2 wheat for 1 wheat seed", farm.Wheat, farm.WheatSeed))
	case Market:
		for i, stock := range g.Inv {
			unit := farm.MarketQuote(i, g.Day)
			if unit <= 0 || stock <= 0 {
				continue
			}
			room := max(0, CoinLimit-g.Coins) / unit
			n := max(1, min(stock, room, want))
			reason := ""
			if g.Coins < 0 || g.Coins > CoinLimit || unit > (CoinLimit-g.Coins)/n {
				reason = "Your coin pouch is full"
			}
			rows = append(rows, makeO(i, n, unit, unit*n, "sell", farm.ItemName(i), reason, fmt.Sprintf("%d g each | Bag: %d", unit, stock), i))
		}
	}
	return append(rows, advancedRows(g, c, batch)...)
}

// Apply repeats the source affordability, season, item/quantity and space checks.
// Its failure paths leave all authoritative game state unchanged.
func Apply(g *farm.State, shown Offer) (Receipt, bool) {
	if !onSite(g, shown.Counter) {
		return Receipt{Message: "Move closer to the counter."}, false
	}
	var o Offer
	found := false
	for _, cur := range Rows(g, shown.Counter, shown.batch) {
		if cur.Key == shown.Key && cur.Item == shown.Item {
			found = true
			o = cur
			break
		}
	}
	if !found || o != shown {
		return Receipt{Message: "The offer changed. Review it again."}, false
	}
	if o.Reason != "" {
		return Receipt{Message: o.Reason}, false
	}
	before := g.Coins
	message := ""
	switch o.Key {
	case "buy-seed":
		g.Inv[o.Item] += o.Count
		g.Coins -= o.Total
		message = "Seeds added to your bag."
	case "seed-basket":
		g.Inv[farm.WheatSeed] += 3
		g.Inv[o.Item] += 2
		g.Coins -= o.Total
		message = "Seasonal seed basket added to your bag."
	case "seed-barter":
		g.Inv[farm.Wheat] -= 2
		g.Inv[farm.WheatSeed]++
		message = "Exchanged two wheat for one wheat seed."
	case "sell":
		g.Inv[o.Item] -= o.Count
		g.Coins += o.Total
		message = "Goods sold at today's market rate."
	default:
		var ok bool
		message, ok = applyAdvanced(g, o)
		if !ok {
			return Receipt{Message: message}, false
		}
	}
	return Receipt{Label: o.Label, Message: message, Item: o.Item, Count: o.Count, DeltaCoins: g.Coins - before, BlockedSpecies: LastSlotWarning(o)}, true
}
