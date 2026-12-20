package trade

import (
	f "cozyfarm.local/golang/internal/farm"
	"fmt"
	"strings"
)

type material struct{ item, n int }
type recipe struct {
	key           string
	output, level int
	mats          []material
}

var recipes = []recipe{
	{"craft", f.Bread, 0, []material{{f.Wheat, 2}, {f.Egg, 1}}},
	{"craft", f.Cheese, 2, []material{{f.Milk, 1}, {f.Egg, 1}}},
	{"craft", f.WoolCake, 4, []material{{f.Wool, 1}, {f.Wheat, 2}, {f.Honey, 1}}},
	{"craft", f.BerryTart, 1, []material{{f.Berry, 2}, {f.Egg, 1}}},
	{"craft", f.SunflowerCrunch, 3, []material{{f.Sunflower, 1}, {f.Egg, 1}, {f.Wheat, 1}}},
	{"craft", f.MoonPreserve, 4, []material{{f.MoonPlum, 1}, {f.Pumpkin, 1}}},
	{"keep-seed", f.BerrySeed, 2, []material{{f.Berry, 2}}}, {"keep-seed", f.MelonSeed, 2, []material{{f.Melon, 2}}},
	{"egg-free", f.Cheese, 2, []material{{f.Milk, 2}}},
}
var upgrades = []struct {
	name  string
	coins int
	mats  []material
}{
	{"Creekside Extension", 180, []material{{f.Wheat, 4}, {f.Egg, 2}}},
	{"Pasture Deed", 325, []material{{f.Bread, 2}, {f.DuckEgg, 2}, {f.Fertilizer, 2}}},
	{"Hillside Deed", 520, []material{{f.Cheese, 2}, {f.Milk, 2}, {f.Fertilizer, 4}}},
	{"Hollow Homestead", 790, []material{{f.Cheese, 3}, {f.Wool, 3}, {f.Bread, 3}}},
}
var stockNames = [...]string{"", "Chicken", "Duck", "Cow", "Sheep", "Bee"}
var stockPrice = [...]int{0, 240, 315, 465, 570, 405}
var stockUnlock = [...]int{0, 0, 1, 2, 3, 4}
var stockProduct = [...]int{0, f.Egg, f.DuckEgg, f.Milk, f.Wool, f.Honey}

func base(g *f.State, c int, batch bool) Offer {
	return Offer{Counter: c, day: g.Day, level: g.Level, coins: g.Coins, batch: batch}
}
func costText(o *Offer, g *f.State, mats []material, n int) string {
	var parts []string
	for _, m := range mats {
		o.watched[m.item] = g.Inv[m.item]
		o.delta[m.item] -= m.n * n
		parts = append(parts, fmt.Sprintf("%s %d/%d", f.ItemName(m.item), g.Inv[m.item], m.n*n))
	}
	return strings.Join(parts, ", ")
}
func advancedRows(g *f.State, c int, batch bool) []Offer {
	var rows []Offer
	want := 1
	if batch {
		want = 5
	}
	switch c {
	case Market:
		return dailySupply(g, batch)
	case Livestock:
		var counts [6]int
		for _, a := range g.Animals {
			if a.Kind >= 0 && a.Kind < len(counts) {
				counts[a.Kind]++
			}
		}
		for b := 1; b <= f.Bee; b++ {
			o := base(g, c, batch)
			o.Key = "buy-animal"
			o.Item = b
			o.Count = 1
			o.Unit = stockPrice[b]
			o.Total = o.Unit
			o.Label = stockNames[b]
			o.Detail = fmt.Sprintf("Lv.%d | Pen %d/%d", stockUnlock[b], counts[b], f.BeastCapacity(g.Level))
			o.beasts = counts
			switch {
			case g.Level < stockUnlock[b]:
				o.Reason = "Upgrade your farm first"
			case counts[b] >= f.BeastCapacity(g.Level):
				o.Reason = "No room in the enclosure"
			case counts[0] == 0:
				o.Reason = "Farm animal cap reached (20)"
			case g.Coins < o.Total:
				o.Reason = "Not enough coins"
			}
			rows = append(rows, o)
		}
	case Land:
		if g.Level < 0 || g.Level >= len(upgrades) {
			return nil
		}
		r := upgrades[g.Level]
		o := base(g, c, batch)
		o.Key = "upgrade"
		o.Count = 1
		o.Total = r.coins
		o.Unit = r.coins
		o.Label = r.name
		o.Detail = costText(&o, g, r.mats, 1)
		if g.Coins < r.coins {
			o.Reason = "Not enough coins"
		} else {
			for _, m := range r.mats {
				if g.Inv[m.item] < m.n {
					o.Reason = "Missing materials"
					break
				}
			}
		}
		rows = append(rows, o)
	case Workshop, Cookbook:
		if c == Cookbook {
			n := 1
			if g.Level >= 2 {
				n = 2
			}
			if g.Level >= 4 {
				n = 3
			}
			item := recipes[(max(1, g.Day)-1)%n].output
			o := base(g, c, batch)
			o.Key = "faye-sale"
			o.Item = item
			o.watched[item] = g.Inv[item]
			normal := f.MarketQuote(item, g.Day)
			o.Unit = normal + min(6, max(1, normal/10))
			room := max(0, CoinLimit-g.Coins) / o.Unit
			o.Count = max(1, min(want, g.Inv[item], room))
			o.Total = o.Count * o.Unit
			o.Label = "Today's special: " + f.ItemName(item)
			o.Detail = fmt.Sprintf("Faye %d g / Market %d g | Bag: %d", o.Unit, normal, g.Inv[item])
			if g.Inv[item] < o.Count {
				o.Reason = "You do not have that amount to sell"
			} else if g.Coins < 0 || g.Coins > CoinLimit-o.Total {
				o.Reason = "Your coin pouch is full"
			}
			rows = append(rows, o)
		}
		for _, r := range recipes {
			if c == Cookbook && r.key != "craft" {
				continue
			}
			o := base(g, c, batch)
			o.Key = r.key
			o.Item = r.output
			o.Label = f.ItemName(r.output)
			if r.key == "keep-seed" {
				o.Label = "Keep " + o.Label
			}
			if r.key == "egg-free" {
				o.Label = "Cheese without eggs"
			}
			o.watched[o.Item] = g.Inv[o.Item]
			supply := f.InventoryLimit
			for _, m := range r.mats {
				supply = min(supply, g.Inv[m.item]/m.n)
			}
			o.Count = max(1, min(want, supply, f.InventoryLimit-g.Inv[o.Item]))
			if c == Cookbook {
				o.Count = 1
			}
			o.delta[o.Item] += o.Count
			o.Detail = costText(&o, g, r.mats, o.Count)
			switch {
			case g.Level < r.level:
				o.Reason = "Upgrade your farm first"
			case c == Cookbook:
				o.Reason = "Workshop only"
			case g.Inv[o.Item] > f.InventoryLimit-o.Count:
				o.Reason = "Bag is full"
			case supply < o.Count:
				o.Reason = "Missing materials"
			}
			rows = append(rows, o)
		}
	}
	return rows
}
func applyAdvanced(g *f.State, o Offer) (string, bool) {
	switch o.Key {
	case "supply":
		g.Inv[o.Item]++
		g.Coins -= o.Total
		g.MarketSupplyDay = g.Day
		return "Bought today's one Market supply item.", true
	case "buy-animal":
		if !g.AddAnimal(o.Item) {
			return "No room in the enclosure", false
		}
		g.Coins -= o.Total
		return "Your new animal is waiting at the farm.", true
	case "faye-sale":
		g.Coins += o.Total
		g.Inv[o.Item] -= o.Count
		return "Faye bought today's prepared special.", true
	case "upgrade", "craft", "egg-free", "keep-seed":
		for i, v := range o.delta {
			if v != 0 && (g.Inv[i]+v < 0 || g.Inv[i]+v > f.InventoryLimit) {
				return "The offer changed. Review it again.", false
			}
		}
		for i, v := range o.delta {
			g.Inv[i] += v
		}
		if o.Key == "upgrade" {
			g.Level++
			g.Coins -= o.Total
			return "Farm upgraded! New land and stock are unlocked.", true
		}
		return "Your batch is ready.", true
	}
	return "Not a supported transaction.", false
}
