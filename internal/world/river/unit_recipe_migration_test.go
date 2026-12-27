package river

import (
	"bytes"
	"encoding/json"
	"testing"
)

// Isolated domain fixture marks the candidate active, as the V12 migration
// owner will do before invoking its independent migration helpers. Never a
// claim that an actual serialized save or its backup was migrated here.
func unitRecipeFixture(s *State) *State {
	s.Version = UnitEconomySaveVersion
	s.UnitEconomy = true
	return s
}

func TestUnitRecipeAndLocalOrderQuantities(t *testing.T) {
	s := unitRecipeFixture(New())
	wheat := ProduceItem(CropWheat)
	s.Economy.Bag = map[FarmItem]int{wheat: 200, MilkItem: 20, EggItem: 20, ProduceItem(CropTomato): 100}
	for i, want := range []struct{ need, give int }{{100, 3}, {100, 1}, {20, 1}} {
		p := s.PlanFarmBatch(i, 1)
		if p.Status != FarmBatchReady || p.Need != want.need || p.Give != want.give {
			t.Fatalf("batch %d: %+v", i, p)
		}
		def, ok := s.WorkshopRecipeDefinition(i)
		if !ok || !def.UnitEconomy || def.Inputs[0].Quantity != want.need || def.Outputs[0].Quantity != want.give {
			t.Fatal(def)
		}
	}
	s.Objects = append(s.Objects, Object{Kind: Glass})
	if p := s.PlanGreenhouseSeed(len(s.Objects)-1, CropWheat); p.Need != 100 || p.Give != 2 || p.Status != FarmBatchReady {
		t.Fatal(p)
	}
	if !s.ExtractGreenhouseSeed(len(s.Objects)-1, CropWheat) || s.BagQty(wheat) != 100 || s.BagQty(SeedItem(CropWheat)) != 2 {
		t.Fatal("seed extraction")
	}
	p, err := PlanCookingCandidate(s, CookingOmelette, []FarmItem{EggItem}, 1, CookingUnlocks{MetChef: true})
	if err != nil || !p.CanSupply || len(p.Inputs) != 1 || p.Inputs[0].Need != 20 || p.OutputUnits != 1 || p.ProposedSaleValue != 1300 || p.RawValue != 20*s.ItemPrice(EggItem) {
		t.Fatal(p, err)
	}
	p, err = PlanCookingCandidate(s, CookingSalad, []FarmItem{ProduceItem(CropTomato), ProduceItem(CropTomato)}, 1, CookingUnlocks{MetChef: true})
	if err != nil || !p.CanSupply || len(p.Inputs) != 1 || p.Inputs[0].Need != 100 {
		t.Fatal(p, err)
	}
	o := s.LocalOrder()
	if o.Lines[0].Quantity != 300 || o.Reward != 2200 || s.CanFulfillLocalOrder(o.Sequence) {
		t.Fatal(o)
	}
	s.Economy.Bag[wheat] = 300
	coins := s.Coins
	if !s.FulfillLocalOrder(o.Sequence) || s.Coins != coins+2200 || s.BagQty(wheat) != 0 || s.FulfillLocalOrder(o.Sequence) {
		t.Fatal("exact once local reward")
	}
	old := New()
	if p := old.PlanFarmBatch(0, 1); p.Need != 1 || p.Give != 3 {
		t.Fatal("legacy changed", p)
	}
}

func TestUnitRecipeEscrowAndResidentGardenMigration(t *testing.T) {
	s, i := legacyBatchTestStation(t, Mill)
	berry := ProduceItem(CropPurpleBerry)
	s.Economy.Bag[berry] = 2
	ticket, err := s.PreviewStationStart(i, 0, CropPurpleBerry, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitStationStart(i, ticket); err != nil {
		t.Fatal(err)
	}
	old := s.ProcessingJobs(i)[0]
	start := s.Minutes
	s.Economy.Kitchen = &ProcessingQueue{StationID: KitchenStationID, NextID: 7, Jobs: []ProcessingJob{{ID: 7, RecipeID: string(CookingOmelette), Batch: 2, Inputs: []ItemAmount{{EggItem, 4}}, Outputs: []ItemAmount{{OmeletteItem, 2}}, StartMinute: start, ReadyMinute: start + 40}}}
	template := ResidentOrderTemplate{ID: "fixture", ResidentID: "thao", Requirements: []LocalOrderLine{{EggItem, 2}, {FlourItem, 1}}, Weight: 1, PremiumPercent: 120, BonusCoins: 2}
	offer, err := residentOrderTerms(template, careDay(s.Minutes), residentOrderBasePrice)
	if err != nil {
		t.Fatal(err)
	}
	offer.Pinned = true
	s.Economy.ResidentOrders = &ResidentOrderProgress{RotationSeed: 123, Met: map[string]bool{"thao": true}, Book: ResidentOrderBook{Initialized: true, Day: careDay(s.Minutes), Offers: []ResidentOrderOffer{offer}}}
	s.CommunityGarden = newGarden()
	s.CommunityGarden.Donated = GardenAmounts{Wood: 1, Wheat: 2, Coins: 20}
	seq, coins := s.Economy.TransactionSeq, s.Coins
	unitRecipeFixture(s)
	if err = s.MigrateUnitEconomyRecipesAndOrders(); err != nil {
		t.Fatal(err)
	}
	j := s.ProcessingJobs(i)[0]
	if j.ID != old.ID || j.Batch != old.Batch || j.ReadyMinute != old.ReadyMinute || j.StartMinute != old.StartMinute || j.Inputs[0].Quantity != 160 || j.Outputs[0].Quantity != 1 || !s.Objects[i].Processing.UnitEconomy || s.validateProcessingStations() != nil {
		t.Fatal(j)
	}
	k := s.Economy.Kitchen.Jobs[0]
	if k.ID != 7 || k.Batch != 2 || k.ReadyMinute != start+40 || k.Inputs[0].Quantity != 40 || k.Outputs[0].Quantity != 2 || !validKitchenQueue(s.Economy.Kitchen, s) {
		t.Fatal(k)
	}
	migrated := s.Economy.ResidentOrders.Book.Offers[0]
	if migrated.ID != offer.ID || !migrated.Pinned || migrated.Fulfilled || migrated.RewardCoins != offer.RewardCoins*100 || migrated.BonusCoins != offer.BonusCoins*100 || migrated.Needs[0].Quantity != 20 || migrated.Needs[0].LegacyLotPrice != offer.Needs[0].UnitPrice || s.Economy.ResidentOrders.validate(careDay(s.Minutes), s) != nil {
		t.Fatal(migrated)
	}
	g := s.CommunityGarden
	if !g.UnitEconomy || g.Cost.Wheat != 600 || g.Cost.Coins != 12000 || g.Donated.Wheat != 200 || g.Donated.Coins != 2000 || g.Donated.Wood != 1 || g.Phase != GardenFunding || validateGarden(g, s.Minutes, false, s) != nil {
		t.Fatal(g)
	}
	if s.Economy.TransactionSeq != seq || s.Coins != coins || s.BagQty(berry) != 0 {
		t.Fatal("migration paid or consumed again")
	}
	before, _ := json.Marshal(s)
	if err = s.MigrateUnitEconomyRecipesAndOrders(); err == nil {
		t.Fatal("replayed scaling")
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("failed migration mutated")
	}
	// Old denomination readers and corrupted historical reward/item data fail.
	if validKitchenQueue(s.Economy.Kitchen) || s.Economy.ResidentOrders.Book.Validate(careDay(s.Minutes)) == nil || validateGarden(g, s.Minutes, false) == nil {
		t.Fatal("accepted mixed legacy denomination")
	}
	corrupt := cloneProcessingQueue(s.Economy.Kitchen)
	corrupt.Jobs[0].Inputs[0].Quantity--
	if validKitchenQueue(&corrupt, s) {
		t.Fatal("forged kitchen input quantity")
	}
	book := s.Economy.ResidentOrders.Book
	book.Offers = book.View()
	book.Offers[0].RewardCoins++
	if book.Validate(careDay(s.Minutes), s) == nil {
		t.Fatal("forged reward")
	}
}

func TestUnitLocalOrderWalletLimitNoLoss(t *testing.T) {
	s := unitRecipeFixture(New())
	offer := s.LocalOrder()
	for _, ln := range offer.Lines {
		s.Economy.Bag[ln.Item] = ln.Quantity
	}
	s.Coins = s.CoinBalanceLimit() - offer.Reward + 1
	before, _ := json.Marshal(s.Economy.Bag)
	if s.CanFulfillLocalOrder(offer.Sequence) || s.FulfillLocalOrder(offer.Sequence) {
		t.Fatal("overflow accepted")
	}
	after, _ := json.Marshal(s.Economy.Bag)
	if !bytes.Equal(before, after) || s.Economy.LocalOrders != nil || s.Coins != s.CoinBalanceLimit()-offer.Reward+1 {
		t.Fatal("overflow lost items or changed state")
	}
	s.Coins--
	if !s.FulfillLocalOrder(offer.Sequence) || s.Coins != s.CoinBalanceLimit() {
		t.Fatal("exact fit rejected")
	}
}
