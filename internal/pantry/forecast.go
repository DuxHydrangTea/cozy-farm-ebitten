package pantry

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/planner"
	"cozyfarm.local/golang/internal/trade"
)

const PreviewMax = 99
const RecipeCount = 6

type Status uint8

const (
	Unavailable Status = iota
	InvalidCount
	Locked
	OutputFull
	Short
	Ready
)

type Source uint8

const (
	Unknown Source = iota
	Bag
	Harvest
	Growing
	Sow
	WaitSeason
	BuySeed
	FreePlot
	RecoverySeed
	Collect
	Producing
	Feed
	BuyAnimal
	Unlock
	SowWithFertilizer
	FindFeed
	AnimalCoins
	AnimalSpace
	TooLate
)

type Recipe struct {
	Output, Level int
	Ingredients   [3]IngredientSpec
}

// Keep the authored presentation/assignment order but take quantities and
// unlock rules from the same StandardRecipe used by Workshop and paired craft.
var ingredientOrder = [RecipeCount][3]int{
	{farm.Wheat, farm.Egg},
	{farm.Milk, farm.Egg},
	{farm.Wool, farm.Wheat, farm.Honey},
	{farm.Berry, farm.Egg},
	{farm.Sunflower, farm.Egg, farm.Wheat},
	{farm.MoonPlum, farm.Pumpkin},
}

func Standard(index int) (Recipe, bool) {
	if index < 0 || index >= RecipeCount {
		return Recipe{}, false
	}
	core, ok := trade.StandardRecipe(index)
	if !ok {
		return Recipe{}, false
	}
	r := Recipe{Output: core.Output, Level: core.Level}
	left := core.Inputs
	for i, item := range ingredientOrder[index] {
		if item == farm.Hands {
			continue
		}
		if left[item] <= 0 {
			return Recipe{}, false
		}
		r.Ingredients[i] = IngredientSpec{item, left[item]}
		left[item] = 0
	}
	for _, n := range left {
		if n != 0 {
			return Recipe{}, false
		}
	}
	return r, true
}

type Ingredient struct {
	Item, Need, Bag, Missing, Chest, ChestCover, AfterChest   int
	Crop, Species, UnlockLevel, DaysUntilSeason               int
	Ready, Working, WorkingReachable                          int
	Next                                                      planner.Date
	Collectible, CollectNeeded, ProductSpace, FertilizerSpace int
	NewPlots, AmendNeeded                                     int
	AnimalCost, AnimalCoinGap                                 int
	HungryReachable, FeedNeeded, FeedFit, FeedExample         int
	Source                                                    Source
}

type Capacity struct {
	CollectNeed, CollectFit, FertilizerGap                                        int
	PlotNeed, PlotFree, PlotGap                                                   int
	AmendNeed, AmendFit                                                           int
	Livestock, LivestockSpace, LivestockSpaceGap, LivestockCost, LivestockCoinGap int
	Feed                                                                          FeedBudget
}

type Plan struct {
	Recipe, Output, Count, UnlockLevel, MaxBatches, OutputRoom, WorkshopBatch int
	Status                                                                    Status
	Ingredients                                                               [3]Ingredient
	Capacity                                                                  Capacity
}

func usable(g *farm.State) bool {
	return g != nil && g.Day >= 1 && g.Day <= farm.LastDay && g.Level >= 0 && g.Level <= 4 &&
		g.Clock >= 0 && g.Clock <= farm.DayLength && g.Coins >= 0
}
func stock(n int) bool { return n >= 0 && n <= farm.InventoryLimit }

var noDate = planner.Date{Day: -1, Second: -1}
var beastProduct = [farm.Bee + 1]int{0, farm.Egg, farm.DuckEgg, farm.Milk, farm.Wool, farm.Honey}
var beastSeconds = [farm.Bee + 1]float32{0, 64, 76, 92, 108, 85}

func pantryCrop(item int) int {
	for c := 1; c < planner.CropCount; c++ {
		if farm.Rule(c).Produce == item {
			return c
		}
	}
	return farm.CropNone
}
func pantryBeast(item int) int {
	for b := 1; b <= farm.Bee; b++ {
		if beastProduct[b] == item {
			return b
		}
	}
	return farm.BeastNone
}
func workLeft(g *farm.State, p farm.Plot) float32 {
	rate := float32(1) + .04*float32(g.Level)
	if p.Fertilized {
		rate *= 1.45
	}
	return max(0, 1-float32(p.Growth)) * float32(farm.Rule(p.Crop).Seconds) / rate
}
func markEarliest(s *farm.State, q *Ingredient, remaining float32) {
	at := planner.Maturity(s.Day, float32(s.Clock), remaining)
	if at.Day < 0 {
		return
	}
	q.WorkingReachable++
	if q.Next.Day < 0 || at.Day < q.Next.Day || at.Day == q.Next.Day && at.Second < q.Next.Second {
		q.Next = at
	}
}
func cropSource(g *farm.State, q *Ingredient, c int, s planner.CalendarRow) {
	q.Crop, q.UnlockLevel, q.DaysUntilSeason = c, s.Unlock, s.DaysUntilSeason
	for _, p := range g.Plots[:farm.PlotCapacity(g.Level)] {
		if p.Crop != c {
			continue
		}
		if p.Growth >= 1 {
			q.Ready++
		} else {
			q.Working++
			markEarliest(g, q, workLeft(g, p))
		}
	}
	now := farm.CanPlant(c, g.Day, g.Level)
	plain := planner.Maturity(g.Day, float32(g.Clock), workLeft(g, farm.Plot{Crop: c}))
	amend := planner.Maturity(g.Day, float32(g.Clock), workLeft(g, farm.Plot{Crop: c, Fertilized: true}))
	canAmend := g.Inv[farm.Fertilizer] > 0 && amend.Day > 0
	if now && (plain.Day > 0 || amend.Day > 0) {
		need := max(0, q.AfterChest-q.Ready-q.WorkingReachable)
		if plain.Day < 0 {
			q.AmendNeeded = need
		}
		if plain.Day > 0 || canAmend {
			q.NewPlots = need
		}
	}
	switch {
	case q.Ready > 0:
		q.Source = Harvest
		return
	case q.WorkingReachable > 0:
		q.Source = Growing
		return
	case s.Status != planner.Locked && (s.Status == planner.NoFutureSeason || now && plain.Day < 0 && !canAmend):
		q.Source = TooLate
		return
	}
	q.Next = s.Harvest
	switch s.Status {
	case planner.Locked:
		q.Source = Unlock
	case planner.OutOfSeason:
		q.Source = WaitSeason
	case planner.NoFutureSeason:
		q.Source = TooLate
	case planner.NoSeed:
		q.Source = BuySeed
	case planner.NoPlot:
		q.Source = FreePlot
	case planner.RecoverySeed:
		q.Source = RecoverySeed
	case planner.PlantNow:
		q.Source = Sow
		if plain.Day > 0 {
			q.Next = plain
		} else if canAmend {
			q.Source = SowWithFertilizer
			q.Next = amend
		}
	}
}
func paid(a farm.Animal) bool { return a.Progress < 1 && (a.Feed > 0 || a.Progress > .999) }
func hungryReachable(g *farm.State, a farm.Animal) bool {
	return planner.Maturity(g.Day, float32(g.Clock), (1-float32(a.Progress))*beastSeconds[a.Kind]).Day > 0
}

func beastSource(g *farm.State, q *Ingredient, b int, livestock [farm.Bee + 1]int) {
	q.Species, q.UnlockLevel = b, b-1
	owned, space := 0, 0
	for _, a := range g.Animals {
		if a.Kind == farm.BeastNone {
			space++
		}
		if a.Kind != b {
			continue
		}
		owned++
		switch {
		case a.Progress >= 1:
			q.Ready++
		case paid(a):
			q.Working++
			left := float32(a.Feed)
			if left <= 0 {
				left = .001
			}
			markEarliest(g, q, left)
		case hungryReachable(g, a):
			q.HungryReachable++
		}
	}
	q.FeedNeeded = min(q.HungryReachable, max(0, q.AfterChest-q.Ready-q.WorkingReachable))
	switch {
	case q.Ready > 0:
		q.ProductSpace = max(0, farm.InventoryLimit-g.Inv[q.Item]-q.ChestCover)
		q.FertilizerSpace = max(0, farm.InventoryLimit-g.Inv[farm.Fertilizer])
		q.CollectNeeded = min(q.Ready, q.AfterChest)
		q.Collectible = min(q.Ready, q.ProductSpace, q.FertilizerSpace)
		q.Source = Collect
	case q.WorkingReachable > 0:
		q.Source = Producing
	case g.Level < q.UnlockLevel:
		q.Source = Unlock
	case owned > 0:
		switch {
		case q.HungryReachable == 0:
			q.Source = TooLate
		case hasAnyFeed(g, b):
			q.Source = Feed
		default:
			q.Source = FindFeed
		}
	default:
		if planner.Maturity(g.Day, float32(g.Clock), beastSeconds[b]).Day < 0 {
			q.Source = TooLate
			return
		}
		q.AnimalCost = livestock[b]
		q.AnimalCoinGap = max(0, q.AnimalCost-g.Coins)
		switch {
		case space == 0 || owned >= farm.BeastCapacity(g.Level):
			q.Source = AnimalSpace
		case q.AnimalCoinGap > 0:
			q.Source = AnimalCoins
		default:
			q.Source = BuyAnimal
		}
	}
}

func Forecast(g *farm.State, index, count int) (p Plan) {
	p.Recipe, p.Count = index, count
	r, ok := Standard(index)
	if !ok || !usable(g) || !stock(g.Inv[r.Output]) || !stock(g.Inv[farm.Fertilizer]) {
		return
	}
	p.Output, p.UnlockLevel = r.Output, r.Level
	p.OutputRoom = farm.InventoryLimit - g.Inv[r.Output]
	supply := p.OutputRoom
	for _, m := range r.Ingredients {
		if m.Item == farm.Hands {
			continue
		}
		if !stock(g.Inv[m.Item]) || !stock(g.Stash[m.Item]) {
			return
		}
		supply = min(supply, g.Inv[m.Item]/m.Count)
	}
	if g.Level >= r.Level {
		p.MaxBatches, p.WorkshopBatch = supply, min(5, supply)
	}
	if count < 1 || count > farm.InventoryLimit {
		p.Status = InvalidCount
		return
	}
	cal := planner.Calendar(g)
	var costs [farm.Bee + 1]int
	for _, o := range trade.Rows(g, trade.Livestock, false) {
		if o.Item > 0 && o.Item <= farm.Bee && o.Key == "buy-animal" {
			costs[o.Item] = o.Unit
		}
	}
	short := false
	for i, m := range r.Ingredients {
		q := &p.Ingredients[i]
		if m.Item == farm.Hands {
			continue
		}
		q.Item, q.Need, q.Bag, q.Chest = m.Item, m.Count*count, g.Inv[m.Item], g.Stash[m.Item]
		q.Next, q.DaysUntilSeason = noDate, -1
		q.Missing = max(0, q.Need-q.Bag)
		q.ChestCover = min(q.Missing, q.Chest)
		q.AfterChest = q.Missing - q.ChestCover
		if q.Missing == 0 {
			q.Source = Bag
			continue
		}
		short = true
		if c := pantryCrop(m.Item); c != farm.CropNone {
			cropSource(g, q, c, cal.Rows[c])
		} else if b := pantryBeast(m.Item); b != farm.BeastNone {
			beastSource(g, q, b, costs)
		}
	}
	p.Capacity = capacity(g, p.Ingredients, cal.Free)
	p.Capacity.Feed = feedBudget(g, &p.Ingredients)
	switch {
	case g.Level < r.Level:
		p.Status = Locked
	case count > p.OutputRoom:
		p.Status = OutputFull
	case short:
		p.Status = Short
	default:
		p.Status = Ready
	}
	return
}

func capacity(g *farm.State, rows [3]Ingredient, open int) (v Capacity) {
	v.PlotFree = max(0, open)
	for _, a := range g.Animals {
		if a.Kind == farm.BeastNone {
			v.LivestockSpace++
		}
	}
	room := max(0, farm.InventoryLimit-g.Inv[farm.Fertilizer])
	all := 0
	var seen [farm.Bee + 1]bool
	for _, q := range rows {
		if q.AfterChest <= 0 {
			continue
		}
		if q.CollectNeeded > 0 {
			v.CollectNeed += q.CollectNeeded
			all += min(q.CollectNeeded, q.ProductSpace)
		}
		v.PlotNeed += q.NewPlots
		v.AmendNeed += q.AmendNeeded
		if q.Species > 0 && q.AnimalCost > 0 && !seen[q.Species] {
			v.Livestock++
			v.LivestockCost += q.AnimalCost
			seen[q.Species] = true
		}
	}
	v.CollectFit = min(room, all)
	v.FertilizerGap = max(0, all-room)
	v.PlotGap = max(0, v.PlotNeed-v.PlotFree)
	v.AmendFit = min(v.AmendNeed, max(0, g.Inv[farm.Fertilizer]))
	v.LivestockSpaceGap = max(0, v.Livestock-v.LivestockSpace)
	v.LivestockCoinGap = max(0, v.LivestockCost-g.Coins)
	return
}
