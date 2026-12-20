package farm

import (
	"cozyfarm.local/golang/internal/world"
	"fmt"
)

type CropRule struct {
	Seed, Produce        int
	Seconds              float64
	Season, Level, Price int
}

var cropRules = [...]CropRule{{}, {WheatSeed, Wheat, 84, -1, 0, 5}, {BerrySeed, Berry, 102, 0, 0, 9}, {MelonSeed, Melon, 114, 1, 0, 12}, {PumpkinSeed, Pumpkin, 110, 2, 1, 15}, {SnowTurnipSeed, SnowTurnip, 96, 3, 2, 19}, {SunflowerSeed, Sunflower, 112, 1, 3, 28}, {MoonPlumSeed, MoonPlum, 118, 2, 4, 34}}

func Rule(c int) CropRule {
	if c <= 0 || c >= len(cropRules) {
		return CropRule{}
	}
	return cropRules[c]
}
func SeedCrop(item int) int {
	if item <= 0 {
		return 0
	}
	for i, r := range cropRules {
		if r.Seed == item {
			return i
		}
	}
	return 0
}
func produceCrop(item int) int {
	if item <= 0 {
		return 0
	}
	for i, r := range cropRules {
		if r.Produce == item {
			return i
		}
	}
	return 0
}
func CanPlant(c, day, level int) bool {
	r := Rule(c)
	return c > 0 && r.Seed != 0 && level >= r.Level && (r.Season < 0 || r.Season == Season(day))
}
func growRate(level int, fert bool) float64 {
	r := 1 + .04*float64(level)
	if fert {
		r *= 1.45
	}
	return r
}

var marketBase = [NumItems]int{Wheat: 11, Berry: 20, Melon: 27, Pumpkin: 33, Egg: 21, DuckEgg: 28, Milk: 39, Wool: 47, Honey: 54, Fertilizer: 5, Bread: 49, Cheese: 78, WoolCake: 152, SnowTurnip: 41, Sunflower: 60, MoonPlum: 76, BerryTart: 76, SunflowerCrunch: 116, MoonPreserve: 136}

func MarketQuote(item, day int) int {
	if item <= 0 || item >= NumItems {
		return 0
	}
	d := [...]int{0, 5, -5, 10, 0, -10, 5}[(max(1, day)-1)%7]
	peak := -1
	switch item {
	case Wheat, SnowTurnip:
		peak = 3
	case Berry:
		peak = 0
	case Melon, Sunflower:
		peak = 1
	case Pumpkin, MoonPlum:
		peak = 2
	}
	if peak == Season(day) {
		d += 10
	}
	return (marketBase[item]*(100+d) + 50) / 100
}
func (g *State) EmergencySeed() bool {
	need := 5 - g.Coins
	if need <= 0 {
		return false
	}
	for i, n := range g.Inv {
		need -= n * MarketQuote(i, g.Day)
		if need <= 0 {
			return false
		}
	}
	for i := 1; i < len(cropRules); i++ {
		if CanPlant(i, g.Day, g.Level) && (g.Inv[cropRules[i].Seed] > 0 || g.Stash[cropRules[i].Seed] > 0) {
			return false
		}
	}
	for _, p := range g.Plots[:PlotCapacity(g.Level)] {
		if p.Crop != 0 {
			return false
		}
	}
	return true
}

var deltaCell = [5][2]int{{0, -1}, {-1, 0}, {0, 0}, {1, 0}, {0, 1}}

func neighbors(id int) (out [5]int) {
	x, y := world.FieldCell(id)
	for j, d := range deltaCell {
		out[j] = world.FieldID(x+d[0], y+d[1])
	}
	return
}
func findCell(layout *[36]int, id, capacity int) int {
	if id < 0 {
		return -1
	}
	for i := 0; i < capacity; i++ {
		if world.FieldSlotID(layout, i) == id {
			return i
		}
	}
	return -1
}

// A slot's durable ID is distinct from its location. Tile 36+n means a field cell without an active slot.
func (g *State) planField(target, item int, batch bool) (layout [36]int, slot int) {
	layout = g.FieldCells
	slot = -1
	cap := PlotCapacity(g.Level)
	if target < 0 || (target >= cap && target < 36) || target >= 36+592 {
		return
	}
	id := world.FieldCellIDForTarget(target, &layout)
	want := neighbors(id)
	single := !batch || SeedCrop(item) == 0 || (target < cap && g.Plots[target].Crop != 0)
	var keep [36]bool
	for _, k := range [...]int{2, 0, 1, 3, 4} {
		if k != 2 && single {
			break
		}
		id = want[k]
		if id < 0 {
			continue
		}
		i := findCell(&layout, id, 36)
		if i < 0 || i >= cap {
			donor := -1
			for pass := 0; pass < 2 && donor < 0; pass++ {
				for j := 0; j < cap; j++ {
					if keep[j] || g.Plots[j].Crop != 0 {
						continue
					}
					if pass == 0 {
						near := false
						at := world.FieldSlotID(&layout, j)
						for _, n := range want {
							if n == at {
								near = true
								break
							}
						}
						if near {
							continue
						}
					}
					donor = j
					break
				}
			}
			if donor < 0 {
				if k == 2 {
					return
				}
				continue
			}
			if i >= 0 {
				world.SetFieldSlotID(&layout, i, world.FieldSlotID(&layout, donor))
			}
			world.SetFieldSlotID(&layout, donor, id)
			i = donor
		}
		keep[i] = true
		if k == 2 {
			slot = i
		}
	}
	return
}
func (g *State) cardinal(i int) (out [5]int) {
	for j, id := range neighbors(world.FieldSlotID(&g.FieldCells, i)) {
		out[j] = findCell(&g.FieldCells, id, PlotCapacity(g.Level))
	}
	return
}
func (g *State) planted(i, c int) Plot {
	p := Plot{Crop: c}
	if g.Level >= 2 && c != CropWheat {
		for _, j := range g.cardinal(i) {
			if j >= 0 && j != i {
				n := g.Plots[j]
				if n.Crop != 0 && n.Crop != c && n.Growth < 1 {
					p.Growth = .1
					break
				}
			}
		}
	}
	return p
}
func (g *State) harvested(i int) bool {
	p := g.Plots[i]
	if p.Crop == CropBerry && p.Fertilized && CanPlant(CropBerry, g.Day, g.Level) {
		g.Plots[i] = Plot{Crop: CropBerry, Growth: .35}
		return true
	}
	g.Plots[i] = Plot{}
	return false
}
func (g *State) wheatBonus(p Plot) bool {
	return g.Level >= 1 && p.Crop == CropWheat && p.Growth >= 1 && p.Fertilized
}
func (g *State) FieldWork(target, item int, batch bool) string {
	layout, i := g.planField(target, item, batch)
	if i < 0 {
		return "Field capacity reached. Harvest or upgrade."
	}
	old := g.FieldCells
	empty := g.Plots[i].Crop == 0
	g.FieldCells = layout
	msg := g.workOne(i, item, batch)
	if empty && g.Plots[i].Crop == 0 {
		g.FieldCells = old
	}
	return msg
}
func plotAction(p Plot, item int) int {
	switch {
	case p.Crop == 0 && SeedCrop(item) != 0:
		return 1
	case p.Crop != 0 && p.Growth >= 1:
		return 2
	case p.Crop != 0 && item == Fertilizer && !p.Fertilized:
		return 3
	}
	return 0
}
func (g *State) workOne(i, item int, batch bool) string {
	if batch {
		if msg, ok := g.workBatch(i, item); ok {
			return msg
		}
	}
	p := &g.Plots[i]
	if p.Crop == 0 {
		c := SeedCrop(item)
		if c == 0 {
			return "Select a seed to plant here."
		}
		if g.Level < Rule(c).Level {
			return "Upgrade the farm before planting this seed."
		}
		if !CanPlant(c, g.Day, g.Level) {
			return "That seed is out of season. Wheat grows all year."
		}
		if !g.Spend(item, 1) {
			if item == WheatSeed && g.EmergencySeed() {
				*p = Plot{Crop: CropWheat}
				return "Planted a community wheat seed. You can start again."
			}
			if g.Stash[item] > 0 {
				return "This seed is in the farmhouse chest."
			}
			return "No seeds of this type in your bag."
		}
		*p = g.planted(i, c)
		if p.Growth > 0 {
			return "Companion planting: crop starts at 10%."
		}
		return "Seed planted."
	}
	if p.Growth >= 1 {
		if !g.Give(Rule(p.Crop).Produce, 1) {
			return "Bag full. The harvest will wait."
		}
		saved := g.wheatBonus(*p) && g.Give(WheatSeed, 1)
		if g.harvested(i) {
			return "Picked a berry. The bush will regrow."
		}
		if saved {
			return "Harvested wheat and saved one seed."
		}
		return "Harvest collected. Sell it, feed an animal, or cook with it."
	}
	if item == Fertilizer {
		if p.Fertilized {
			return "This crop is already fertilized."
		}
		if !g.Spend(Fertilizer, 1) {
			return "Collect fertilizer from your animals."
		}
		p.Fertilized = true
		if g.Day == LastDay && (1-p.Growth)*Rule(p.Crop).Seconds/growRate(g.Level, true) > max(0, Dusk-g.Clock) {
			return "Fertilized, but there is not enough daylight left to ripen."
		}
		return "Fertilized. This crop will grow faster."
	}
	if g.Clock >= Dusk {
		if g.Day == LastDay {
			return "Last day: this crop has no more daylight to grow."
		}
		return "This crop will start growing again at dawn."
	}
	return "Still growing. Fertilizer can help."
}
func (g *State) workBatch(i, item int) (string, bool) {
	action := plotAction(g.Plots[i], item)
	c := SeedCrop(item)
	if action == 0 || (action == 1 && (!CanPlant(c, g.Day, g.Level) || (item == WheatSeed && g.Inv[item] == 0 && g.EmergencySeed()))) {
		return "", false
	}
	filter := action == 2 && c != 0 && c == g.Plots[i].Crop
	var slots [5]int
	count := 0
	for _, j := range g.cardinal(i) {
		if j >= 0 && plotAction(g.Plots[j], item) == action && (!filter || g.Plots[j].Crop == c) {
			slots[count] = j
			count++
		}
	}
	if count < 2 {
		return "", false
	}
	if action != 2 {
		if !g.Spend(item, count) {
			return "Not enough seeds or fertilizer for the batch. Use E for one plot.", true
		}
		for _, j := range slots[:count] {
			if action == 1 {
				g.Plots[j] = g.planted(j, c)
			} else {
				g.Plots[j].Fertilized = true
			}
		}
		if action == 1 {
			return "Nearby plots planted.", true
		}
		return "Nearby crops fertilized.", true
	}
	var yield [NumItems]int
	bonus := 0
	for _, j := range slots[:count] {
		p := g.Plots[j]
		yield[Rule(p.Crop).Produce]++
		if g.wheatBonus(p) {
			bonus++
		}
	}
	for k, n := range yield {
		if n > InventoryLimit-g.Inv[k] {
			return "Not enough bag space for the batch. Use E for one plot.", true
		}
	}
	for k, n := range yield {
		g.Inv[k] += n
	}
	bonus = min(bonus, max(0, InventoryLimit-g.Inv[WheatSeed]))
	g.Inv[WheatSeed] += bonus
	regrew := false
	for _, j := range slots[:count] {
		if g.harvested(j) {
			regrew = true
		}
	}
	switch {
	case bonus > 0 && regrew:
		return fmt.Sprintf("Berry bushes regrow. Saved %d wheat seeds.", bonus), true
	case bonus > 0:
		return fmt.Sprintf("Harvested and saved %d wheat seeds.", bonus), true
	case regrew:
		return "Harvested. Fertilized berry bushes will regrow.", true
	}
	return "Nearby crops harvested.", true
}
