package pantry

import (
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/planner"
	"cozyfarm.local/golang/internal/quests"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
)

func TestCompostR25ExactQuoteAndWorkAtEstablishedAnchor(t *testing.T) {
	g := farm.New()
	g.Player = world.ProcessPos
	g.Inv[farm.Wheat], g.Inv[farm.Berry], g.Inv[farm.Fertilizer] = 1, 2, farm.InventoryLimit-1
	before := g
	q := QuoteCompost(&g, CompostRequest{Batches: 5})
	if q.Status != CompostShort || q.Lines[0].Short != 4 || q.Lines[1].Short != 3 || q.RoomRequired != 9 ||
		q.FirstMissing != farm.Wheat || MakeCompost(&g, q) || g != before {
		t.Fatalf("exact short + room, no spend: %+v", q)
	}
	g.Inv[farm.Wheat], g.Inv[farm.Berry], g.Inv[farm.Fertilizer] = 2, 2, farm.InventoryLimit-4
	before = g
	q = QuoteCompost(&g, CompostRequest{Batches: 2})
	if !q.CanMake() || q.MaxBatches != 2 || q.Out != 4 || !q.Lines[0].Depleted || !q.Lines[1].Depleted ||
		q.InputMarket <= q.OutputMarket {
		t.Fatalf("exact R25 quote: %+v", q)
	}
	want := before
	want.Inv[farm.Wheat], want.Inv[farm.Berry], want.Inv[farm.Fertilizer] = 0, 0, farm.InventoryLimit
	if !MakeCompost(&g, q) || MakeCompost(&g, q) || g != want {
		t.Fatal("one atomic bag-only result expected")
	}
	g = before
	g.Player.X += 86
	if q = QuoteCompost(&g, CompostRequest{Batches: 2}); q.Status != CompostReady || q.AtWorkshop || MakeCompost(&g, q) {
		t.Fatal("can preview but never make away from original workshop")
	}
	g.Player = world.ProcessPos
	q = QuoteCompost(&g, CompostRequest{Batches: 1})
	g.Inv[farm.Berry]++
	after := g
	if MakeCompost(&g, q) || g != after {
		t.Fatal("changed relevant stock makes the displayed quote stale")
	}
	for _, n := range []int{-1, 0, 100, 1 << 30} {
		if q = QuoteCompost(&g, CompostRequest{Batches: n}); q.Status != CompostCount {
			t.Fatal("invalid batch", q)
		}
	}
}

func TestR25PreparedScrapsAndMarketEstimatesNeverSell(t *testing.T) {
	g := farm.New()
	g.Player = world.ProcessPos
	for day := 1; day <= 28; day++ {
		g.Day = day
		for i, b := range Blends() {
			for _, m := range b.Materials {
				g.Inv[m.Item] = 10
			}
			q := QuoteCompost(&g, CompostRequest{Blend: i, Batches: 1})
			if !q.CanMake() || q.Out != b.Fertilizer || q.InputMarket <= q.OutputMarket {
				t.Fatal("false gross comparison", day, i, q)
			}
		}
		for i := 0; i < RecipeCount; i++ {
			r, ok := Standard(i)
			if !ok {
				t.Fatal(i)
			}
			g.Inv[r.Output] = 1
			q := QuoteCompost(&g, CompostRequest{Dish: r.Output, Batches: 1})
			if !q.CanMake() || q.InputMarket <= q.OutputMarket || q.MaxBatches != 1 {
				t.Fatal(day, r.Output, q)
			}
		}
	}
	g.Inv[farm.Bread] = 0
	g.Stash[farm.Bread] = 8
	before := g
	q := QuoteCompost(&g, CompostRequest{Dish: farm.Bread, Batches: 1})
	if q.Status != CompostShort || MakeCompost(&g, q) || g != before {
		t.Fatal("Chest dishes never qualify")
	}
	g.Inv[farm.MoonPreserve], g.Inv[farm.Fertilizer] = 1, farm.InventoryLimit-2
	if q = QuoteCompost(&g, CompostRequest{Dish: farm.MoonPreserve, Batches: 1}); q.Status != CompostFull || q.RoomRequired != 1 || MakeCompost(&g, q) {
		t.Fatal("three-unit batch cannot be truncated")
	}
	g.Inv[farm.Fertilizer]--
	q = QuoteCompost(&g, CompostRequest{Dish: farm.MoonPreserve, Batches: 1})
	if !MakeCompost(&g, q) || g.Inv[farm.Fertilizer] != farm.InventoryLimit || g.Inv[farm.MoonPreserve] != 0 ||
		g.Stash != before.Stash || g.Coins != before.Coins {
		t.Fatal("scraps give exact fertilizer only")
	}
	if QuoteCompost(&g, CompostRequest{Dish: farm.Wheat, Batches: 1}).Status != CompostInvalid {
		t.Fatal("raw product is not a prepared dish")
	}
}

func TestPantryR25RecipeSourcesAndReadOnlyCaps(t *testing.T) {
	g := farm.New()
	before := g
	p := Forecast(&g, 0, 2)
	w, e := p.Ingredients[0], p.Ingredients[1]
	if p.Status != Short || p.MaxBatches != 0 || w.Need != 4 || w.Missing != 4 || w.Source != Sow ||
		w.Next != (planner.Date{Day: 1, Second: 84}) || e.Need != 2 || e.Source != AnimalCoins || g != before {
		t.Fatalf("authored starter Bread fixture: %+v", p)
	}
	g.Clock = 474
	g.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: .5, Fertilized: true}
	g.Plots[1] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	g.Animals[0] = farm.Animal{Kind: farm.Chicken, Feed: 9, Progress: .85}
	p = Forecast(&g, 0, 2)
	if w, e = p.Ingredients[0], p.Ingredients[1]; w.Source != Harvest || w.Ready != 1 || w.Working != 1 ||
		w.Next != (planner.Date{Day: 2, Second: 23}) || e.Source != Producing || e.Next != (planner.Date{Day: 2, Second: 3}) {
		t.Fatalf("maturity carries only incomplete daylight: %+v", p)
	}
	g.Level = 4
	g.Inv[farm.Wheat], g.Stash[farm.Wheat], g.Stash[farm.Egg] = 3, 14, 2
	g.Inv[farm.Bread] = farm.InventoryLimit
	g.Inv[farm.Egg] = 0
	before = g
	p = Forecast(&g, 0, 5)
	w, e = p.Ingredients[0], p.Ingredients[1]
	if p.Status != OutputFull || p.MaxBatches != 0 || w.Missing != 7 || w.Chest != 14 || w.ChestCover != 7 || e.ChestCover != 2 ||
		e.AfterChest != 3 || g != before {
		t.Fatalf("bag and chest have separate capacity: %+v", p)
	}
	g.Inv[farm.Bread], g.Inv[farm.Wheat], g.Inv[farm.Egg] = farm.InventoryLimit-2, 10, 5
	if got := Forecast(&g, 0, 2); got.Status != Ready || got.MaxBatches != 2 || got.WorkshopBatch != 2 || got.OutputRoom != 2 {
		t.Fatalf("same exact workshop capacity: %+v", got)
	}
	for i := 0; i < RecipeCount; i++ {
		r, ok := Standard(i)
		core, also := trade.StandardRecipe(i)
		if !ok || !also || r.Output != core.Output || r.Level != core.Level || Forecast(&g, i, 1).UnlockLevel != core.Level {
			t.Fatal("recipe drift", i)
		}
	}
}

func TestPantrySharedCollectionPlotsFertilizerAndAnimalPurse(t *testing.T) {
	g := farm.New()
	g.Level, g.Day, g.Inv[farm.Fertilizer] = 2, 9, farm.InventoryLimit-1
	g.Animals[0], g.Animals[1] = farm.Animal{Kind: farm.Cow, Progress: 1}, farm.Animal{Kind: farm.Chicken, Progress: 1}
	p := Forecast(&g, 1, 1)
	if p.Capacity.CollectNeed != 2 || p.Capacity.CollectFit != 1 || p.Capacity.FertilizerGap != 1 {
		t.Fatal("can't spend the same last fertilizer room on milk and egg", p)
	}
	g.Stash[farm.Milk] = 1
	if p = Forecast(&g, 1, 1); p.Capacity.CollectNeed != 1 || p.Capacity.FertilizerGap != 0 {
		t.Fatal("chest-covered path does not consume fertilizer", p)
	}
	g.Animals = [20]farm.Animal{}
	g.Stash = [farm.NumItems]int{}
	g.Coins = 465
	p = Forecast(&g, 1, 1)
	if p.Capacity.Livestock != 2 || p.Capacity.LivestockCost != 705 || p.Capacity.LivestockCoinGap != 240 {
		t.Fatal("shared purse must not double spend", p)
	}
	g.Level = 3
	g.Inv[farm.Egg], g.Inv[farm.WheatSeed], g.Inv[farm.SunflowerSeed] = 1, 1, 1
	for i := 0; i < farm.PlotCapacity(g.Level)-1; i++ {
		g.Plots[i] = farm.Plot{Crop: farm.CropBerry, Growth: .25}
	}
	if p = Forecast(&g, 4, 1); p.Capacity.PlotNeed != 2 || p.Capacity.PlotFree != 1 || p.Capacity.PlotGap != 1 {
		t.Fatal("shared last plot counted only once", p)
	}
	g.Day, g.Clock = farm.LastDay, farm.Dusk-70
	g.Plots = [36]farm.Plot{}
	g.Inv[farm.Fertilizer] = 1
	if p = Forecast(&g, 4, 1); p.Capacity.AmendNeed != 2 || p.Capacity.AmendFit != 1 ||
		p.Ingredients[0].Source != SowWithFertilizer || p.Ingredients[2].Source != SowWithFertilizer {
		t.Fatal("shared last fertilizer counted once", p)
	}
	g.Inv[farm.Fertilizer] = 0
	if p = Forecast(&g, 4, 1); p.Capacity.AmendNeed != 2 || p.Capacity.AmendFit != 0 || p.Ingredients[0].Source != TooLate {
		t.Fatal("terminal crop source must be truthful", p)
	}
}

func TestPantryExactSharedFeedMatchingReservationsAndTerminalOrder(t *testing.T) {
	g := farm.New()
	g.Day, g.Level = 2, 2
	g.Animals[0], g.Animals[1] = farm.Animal{Kind: farm.Chicken}, farm.Animal{Kind: farm.Cow}
	g.Inv[farm.Wheat] = 1
	p := Forecast(&g, 1, 1)
	if p.Capacity.Feed.Need != 2 || p.Capacity.Feed.Fit != 1 {
		t.Fatal("one Wheat cannot feed both", p)
	}
	g.Inv[farm.Berry] = 1
	p = Forecast(&g, 1, 1)
	if p.Capacity.Feed.Fit != 2 || p.Ingredients[0].FeedExample != farm.Wheat || p.Ingredients[1].FeedExample != farm.Berry {
		t.Fatal("must reassign flexible feed", p)
	}
	rows := [3]Ingredient{p.Ingredients[1], p.Ingredients[0], {}}
	rows[0].FeedFit, rows[0].FeedExample, rows[1].FeedFit, rows[1].FeedExample = 0, 0, 0, 0
	if v := feedBudget(&g, &rows); v.Fit != 2 || rows[0].FeedExample != farm.Berry || rows[1].FeedExample != farm.Wheat {
		t.Fatal("augmenting path must undo the greedy choice", v, rows)
	}
	g.Inv[farm.Berry] = 0
	g.Quests[0][0] = quests.Record{Status: quests.Active, Item: farm.Wheat, Qty: 2, Reward: 30, OfferDay: 1, Deadline: g.Day}
	p = Forecast(&g, 1, 1)
	if p.Capacity.Feed.Fit != 0 || p.Capacity.Feed.HeldForOrders != 1 {
		t.Fatal("partial accepted order holds its only ration", p)
	}
	g.Quests[0][0].Deadline = g.Day + 1
	if p = Forecast(&g, 1, 1); p.Capacity.Feed.Fit != 1 {
		t.Fatal("future order not reserved today", p)
	}
	g.Quests = quests.Book{}
	g.Inv[farm.Wheat] = 2
	if p = Forecast(&g, 0, 1); p.Capacity.Feed.HeldForRecipe != 2 || p.Capacity.Feed.Fit != 0 {
		t.Fatal("recipe and feed cannot both use the Wheat", p)
	}
	g.Day, g.Clock = farm.LastDay, farm.Dusk-40
	g.Animals[1] = farm.Animal{Kind: farm.Chicken, Progress: .5}
	g.Inv[farm.Wheat] = 3
	if p = Forecast(&g, 0, 1); p.Capacity.Feed.Need != 1 || p.Capacity.Feed.Fit != 0 || p.Ingredients[1].Source != FindFeed {
		t.Fatal("cannot skip an earlier hungry animal to reach a half-completed later animal", p)
	}
	g.Inv[farm.Wheat] = 4
	before := g
	if p = Forecast(&g, 0, 1); p.Capacity.Feed.Fit != 1 || p.Capacity.Feed.EarlierRations != 1 || p.Ingredients[1].Source != Feed || g != before {
		t.Fatal("two available rations reach later animal without allocating either", p)
	}
}

func TestPantryFodderTableMatchesActualSingleAnimalRules(t *testing.T) {
	for kind := farm.Chicken; kind <= farm.Bee; kind++ {
		for item := 1; item < farm.NumItems; item++ {
			g := farm.New()
			g.Level, g.Player = 4, world.PenPos(kind)
			g.Inv = [farm.NumItems]int{}
			g.Inv[item] = 1
			g.Animals[0] = farm.Animal{Kind: kind}
			want := hasAnyFeed(&g, kind)
			_ = g.WorkPen(kind, farm.Hands, false)
			if got := g.Inv[item] == 0; got != want {
				t.Fatalf("species=%d item=%d: WorkPen consumed=%v planner=%v", kind, item, got, want)
			}
		}
	}
}
