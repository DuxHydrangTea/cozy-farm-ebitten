package farm

import "fmt"

const (
	BeastNone = iota
	Chicken
	Duck
	Cow
	Sheep
	Bee
)

type beastRule struct {
	product, food, backup int
	seconds               float64
	level                 int
}

var beasts = [...]beastRule{{}, {Egg, Wheat, Berry, 64, 0}, {DuckEgg, Melon, Berry, 76, 1}, {Milk, Wheat, Pumpkin, 92, 2}, {Wool, Pumpkin, Melon, 108, 3}, {Honey, Berry, Melon, 85, 4}}

func BeastCapacity(level int) int { return min(2+max(0, min(4, level)), 5) }
func (g *State) AddAnimal(b int) bool {
	if b < 1 || b >= len(beasts) || g.Level < beasts[b].level {
		return false
	}
	n := 0
	empty := -1
	for i, a := range g.Animals {
		if a.Kind == b {
			n++
		}
		if a.Kind == 0 && empty < 0 {
			empty = i
		}
	}
	if empty < 0 || n >= BeastCapacity(g.Level) {
		return false
	}
	g.Animals[empty] = Animal{Kind: b}
	g.RosterRevision++
	return true
}
func Favorite(b, item int) bool {
	return b > 0 && b < len(beasts) && item != Hands && item != Wheat && beasts[b].food == item
}
func foodChoices(b, choice int) []int {
	r := beasts[b]
	sun := b == Chicken || b == Duck || b == Bee
	moon := b == Sheep || b == Bee
	if produceCrop(choice) != 0 {
		if choice == r.food || choice == r.backup || choice == Wheat || choice == SnowTurnip || (choice == Sunflower && sun) || (choice == MoonPlum && moon) {
			return []int{choice}
		}
		return nil
	}
	out := []int{Wheat}
	if r.food != Wheat {
		out = append(out, r.food)
	}
	out = append(out, r.backup, SnowTurnip)
	if sun {
		out = append(out, Sunflower)
	}
	if moon {
		out = append(out, MoonPlum)
	}
	return out
}
func courierCrop(day int) int {
	wd := (max(1, day)-1)%7 + 1
	if day <= 3 || wd == 1 || wd == 4 {
		return CropWheat
	}
	switch Season(day) {
	case 0:
		return CropBerry
	case 1:
		if wd == 7 {
			return CropSunflower
		}
		return CropMelon
	case 2:
		if wd == 7 {
			return CropMoonPlum
		}
		return CropPumpkin
	case 3:
		if wd%2 == 1 {
			return CropSnowTurnip
		}
	}
	return CropWheat
}
func (g *State) reservedFeed(choice int) (int, int) {
	if produceCrop(choice) != 0 || g.Day < 2 || g.OrderClaimDay >= g.Day {
		return 0, 0
	}
	c := courierCrop(g.Day)
	if !CanPlant(c, g.Day, g.Level) {
		return 0, 0
	}
	item := Rule(c).Produce
	n := 2 + (g.Day+item)%3
	reward := (marketBase[item]*n*5 + 3) / 4
	if g.Inv[item] < n || g.Coins < 0 || g.Coins > 1_000_000_000-reward {
		return 0, 0
	}
	return item, n
}
func (g *State) newRation(a *Animal, choice int) {
	base := beasts[a.Kind].seconds
	a.Feed = (1 - a.Progress) * base
	if Favorite(a.Kind, choice) {
		a.Feed *= .85
		a.Progress = min(.99999994, 1-a.Feed/base)
	}
}
func pending(a Animal) bool { return a.Progress < 1 && (a.Feed > 0 || a.Progress > .999) }
func (g *State) WorkPen(b, item int, batch bool) string {
	if b <= 0 || b >= len(beasts) || g.Level < beasts[b].level {
		return "Upgrade the farm to open this enclosure."
	}
	var ready, hungry []int
	busy := false
	closest := -1
	for j, a := range g.Animals {
		if a.Kind != b {
			continue
		}
		switch {
		case a.Progress >= 1:
			ready = append(ready, j)
		case pending(a):
			busy = true
			if a.Feed > 0 && (closest < 0 || a.Feed < g.Animals[closest].Feed) {
				closest = j
			}
		default:
			hungry = append(hungry, j)
		}
	}
	if len(ready) > 0 {
		r := beasts[b]
		n := 1
		if batch {
			n = len(ready)
		}
		if g.Inv[r.product]+n > InventoryLimit || g.Inv[Fertilizer]+n > InventoryLimit {
			if n > 1 {
				return "Not enough bag space for all produce and fertilizer. Use E for one."
			}
			if g.Inv[r.product] >= InventoryLimit {
				return "No bag space. The product will wait."
			}
			return "Make room for the product and fertilizer."
		}
		g.Inv[r.product] += n
		g.Inv[Fertilizer] += n
		for _, j := range ready[:n] {
			g.Animals[j] = Animal{Kind: b}
		}
		if n > 1 {
			return "Collected all the ready produce and fertilizer here."
		}
		return "Collected one product and one fertilizer."
	}
	if len(hungry) > 0 {
		n := 1
		if batch {
			n = len(hungry)
		}
		left := n
		foods := foodChoices(b, item)
		reserved, held := g.reservedFeed(item)
		var cost [NumItems]int
		for _, f := range foods {
			limit := 0
			if f == reserved {
				limit = held
			}
			take := min(left, max(0, g.Inv[f]-limit-cost[f]))
			cost[f] += take
			left -= take
		}
		if reserved != 0 && left > 0 {
			for _, f := range foods {
				if f == reserved {
					take := min(left, max(0, g.Inv[f]-cost[f]))
					cost[f] += take
					left -= take
					break
				}
			}
		}
		if left > 0 {
			if n > 1 {
				return "Not enough suitable food for the pen. Use E for one animal."
			}
			if produceCrop(item) != 0 {
				return "Selected crop unavailable or unsuitable. Try wheat."
			}
			return "No suitable feed. Wheat feeds every animal."
		}
		for i, k := range cost {
			g.Inv[i] -= k
		}
		for _, j := range hungry[:n] {
			g.newRation(&g.Animals[j], item)
		}
		if n > 1 {
			if Favorite(b, item) {
				return "Favorite feed for the pen: 15% less remaining work."
			}
			return "Fed the hungry animals in this enclosure."
		}
		if Favorite(b, item) {
			return "Favorite feed: 15% less remaining work."
		}
		return "Fed one animal. Check again after some daylight."
	}
	if busy {
		if !batch && closest >= 0 && g.Clock < Dusk && Favorite(b, item) && g.Spend(item, 1) {
			a := &g.Animals[closest]
			saved := min(a.Feed, .2*beasts[b].seconds)
			a.Feed -= saved
			if a.Feed <= 0 {
				a.Progress = 1
				return "Added a favorite ration. The product is now ready."
			}
			a.Progress = min(.99999994, max(a.Progress, 1-a.Feed/beasts[b].seconds))
			return fmt.Sprintf("Added a favorite ration, saving %.1f seconds.", saved)
		}
		return "Animals are fed. No products are ready yet."
	}
	return "Empty enclosure. Visit the town animal shop."
}
