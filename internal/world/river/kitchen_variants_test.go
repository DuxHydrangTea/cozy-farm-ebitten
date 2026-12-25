package river

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestKitchenAllApprovedVariantsLive(t *testing.T) {
	for _, c := range CookingCandidates() {
		c := c
		t.Run(string(c.ID), func(t *testing.T) {
			s := kitchenState(t)
			// Genuine Chef progression and fishing claim are tested separately.
			// This fixture models that persisted progression for recipe coverage.
			s.Economy.ResidentOrders.ChefOrders = 2
			pond := fishingStateSpot(t, FishingTownPond)
			s.Player = pond.Stance.Center()
			ok, err := s.FishingIntroduce(true, FishingInput{Facing: pond.Facing}, func() (uint64, error) { return 1234, nil }, func(*State) error { return nil })
			if !ok || err != nil {
				t.Fatal(ok, err)
			}
			catch := fishingStateCatch(t, s, pond, 1)
			if _, err = s.FishingClaim(catch.CastID); err != nil {
				t.Fatal(err)
			}
			s.Player = At(13, 24).Center()
			choices := []FarmItem{}
			for _, slot := range c.Ingredients {
				choices = append(choices, slot.Allowed[0])
				s.Economy.Bag[slot.Allowed[0]] = 25
			}
			item, _ := KitchenProduct(c.ID)
			if item.Price() != c.ProposedUnitPrice {
				t.Fatal("preview price")
			}
			old := s.Collection.Cursor
			seq := s.Economy.TransactionSeq
			ticket, err := s.PreviewKitchenStart(c.ID, choices, 5)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.CommitKitchen(ticket); err != nil {
				t.Fatal(err)
			}
			if s.Collection.Cursor != old || s.Economy.TransactionSeq != seq+1 {
				t.Fatal("escrow discovery")
			}
			j := s.KitchenJobs()[0]
			if j.ReadyMinute-j.StartMinute != 5*c.DurationMinutes {
				t.Fatal(j)
			}
			s.Advance(j.ReadyMinute - s.Minutes)
			s.Economy.Bag = map[FarmItem]int{SeedItem(CropWheat): BagSlots * StackLimit}
			if _, err = s.PreviewKitchenCollect(j.ID); !errors.Is(err, ErrEconomyCapacity) || s.Collection.Cursor != old {
				t.Fatal("capacity", err)
			}
			s.Economy.Bag = map[FarmItem]int{}
			ticket, err = s.PreviewKitchenCollect(j.ID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.CommitKitchen(ticket); err != nil {
				t.Fatal(err)
			}
			if s.Collection.Cursor != old+1 || s.Economy.TransactionSeq != seq+2 || s.BagQty(item) != 5 || len(s.KitchenJobs()) != 0 {
				t.Fatal("claim")
			}
			row := liveCollection.byItem[item].entry.ID
			if got := s.Collection.Discoveries[row]; got.Quantity != 5 {
				t.Fatal(row, got)
			}
			if _, err = s.CommitKitchen(ticket); err == nil || s.Collection.Cursor != old+1 || s.BagQty(item) != 5 {
				t.Fatal("replay", err)
			}
			if err = s.ValidateEconomy(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestKitchenFishUnlockUsesCommittedClaimNotBagOrPending(t *testing.T) {
	s := kitchenState(t)
	s.Economy.Bag[CommonFishItem] = 5
	choices := []FarmItem{CommonFishItem, ProduceItem(CropTomato)}
	if _, err := s.PreviewKitchenStart(CookingFishDish, choices, 1); !errors.Is(err, ErrCookingLocked) {
		t.Fatal("bag unlocked", err)
	}
	pond := fishingStateSpot(t, FishingTownPond)
	s.Player = pond.Stance.Center()
	ok, err := s.FishingIntroduce(true, FishingInput{Facing: pond.Facing}, func() (uint64, error) { return 1234, nil }, func(*State) error { return nil })
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	if s.KitchenUnlocks().FishClaimed {
		t.Fatal("rod unlocked")
	}
	catch := fishingStateCatch(t, s, pond, 1)
	if s.KitchenUnlocks().FishClaimed {
		t.Fatal("pending unlocked")
	}
	if ok, err = s.FishingRelease(catch.CastID, true); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if s.KitchenUnlocks().FishClaimed {
		t.Fatal("release unlocked")
	}
	s.Advance(7)
	catch = fishingStateCatch(t, s, pond, 1000)
	if _, err = s.FishingClaim(catch.CastID); err != nil {
		t.Fatal(err)
	}
	if !s.KitchenUnlocks().FishClaimed {
		t.Fatal("claim not recorded")
	}
	s.Player = At(13, 24).Center()
	s.Economy.Bag[ProduceItem(CropTomato)] = 2
	if _, err = s.PreviewKitchenStart(CookingFishDish, choices, 1); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []FarmItem{RiverFishItem, RareFishItem, EggItem} {
		if _, err = s.PreviewKitchenStart(CookingFishDish, []FarmItem{bad, choices[1]}, 1); !errors.Is(err, ErrCookingChoice) {
			t.Fatal(bad, err)
		}
	}
}

func TestKitchenChefCountCappedAfterRealSharedOffers(t *testing.T) {
	s := kitchenState(t)
	if s.KitchenUnlocks().RestaurantMilestone || s.KitchenChefOrderCount() != 0 {
		t.Fatal("legacy unlock")
	}
	// Open kitchen queue once, making restaurant orders eligible.
	p, err := s.PreviewKitchenStart(CookingOmelette, []FarmItem{EggItem}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitKitchen(p); err != nil {
		t.Fatal(err)
	}
	// Inventory supplies orders; it must neither advance count nor unlock tart.
	for _, item := range []FarmItem{OmeletteItem, BreadItem, SaladItem, CookedFishItem, FruitTartItem, ProduceItem(CropStrawberry), ProduceItem(CropRedBerry)} {
		s.Economy.Bag[item] = 20
	}
	if s.KitchenChefOrderCount() != 0 {
		t.Fatal("bag counts")
	}
	successes := 0
	for day := 0; day < 15 && successes < 3; day++ {
		s.Advance(Day)
		if err = s.RefreshResidentOrders(); err != nil {
			t.Fatal(err)
		}
		for _, o := range s.ResidentOffers() {
			if o.ResidentID != KitchenChef || o.Fulfilled {
				continue
			}
			if o.TemplateID == "hoa-fruit-tart" && successes < 2 {
				t.Fatal("locked restaurant offer")
			}
			if o.TemplateID == "hoa-fish-dish" {
				t.Fatal("fish offer without claim")
			}
			if chefRestaurantOffer(o.TemplateID) {
				s.Player = At(13, 24).Center()
			} else {
				residentCounter(t, s, "produce_market")
			}
			old := s.KitchenChefOrderCount()
			ticket := s.BeginResidentDelivery(o.ID)
			if ticket == nil {
				t.Fatal(o)
			}
			snapshot := s.Collection
			if _, err = s.CommitResidentDelivery(ticket); err != nil {
				t.Fatal(err)
			}
			successes++
			if got := s.KitchenChefOrderCount(); got != min(2, old+1) {
				t.Fatal(got, old)
			}
			if _, err = s.CommitResidentDelivery(ticket); err == nil || s.KitchenChefOrderCount() != min(2, old+1) {
				t.Fatal("duplicate count", err)
			}
			if s.Collection != snapshot {
				t.Fatal("order fabricated discovery")
			}
			if successes == 3 {
				break
			}
		}
	}
	if successes != 3 || !s.KitchenUnlocks().RestaurantMilestone || s.KitchenChefOrderCount() != 2 {
		t.Fatal(successes, s.KitchenChefOrderCount())
	}
	s.Economy.ResidentOrders.ChefOrders = 3
	if err := s.ValidateEconomy(); err == nil {
		t.Fatal("corrupt milestone")
	}
}

func TestKitchenStrictVariantQuotesAtEveryBatch(t *testing.T) {
	s := New()
	combinations := 0
	for _, c := range CookingCandidates() {
		var walk func(int, []FarmItem)
		walk = func(index int, choices []FarmItem) {
			if index < len(c.Ingredients) {
				for _, item := range c.Ingredients[index].Allowed {
					walk(index+1, append(choices, item))
				}
				return
			}
			for _, item := range choices {
				s.Economy.Bag[item] = 20
			}
			for _, batch := range []int{1, 5, 10} {
				p, err := PlanCookingCandidate(s, c.ID, choices, batch, cookingAllUnlocked)
				if err != nil || !p.CanSupply || p.OutputUnits != batch || p.DurationMinutes != c.DurationMinutes*batch || p.ProposedSaleValue <= p.RawValue || p.ProposedSaleValue >= 2*p.RawValue {
					t.Fatal(fmt.Sprint(c.ID, choices, batch), p, err)
				}
				out, _ := KitchenProduct(c.ID)
				if out.Price()*batch != p.ProposedSaleValue {
					t.Fatal("price mismatch")
				}
				combinations++
			}
		}
		walk(0, nil)
	}
	if combinations != 303 {
		t.Fatal(combinations)
	}
}

func TestKitchenLegacyMilestoneViewNoBackfill(t *testing.T) {
	s := New()
	s.Economy.Bag = map[FarmItem]int{OmeletteItem: 1, BreadItem: 1}
	before := s.Collection
	groups := s.CollectionGroups(true)
	entries := 0
	for _, g := range groups {
		entries += g.Total
		if g.Discovered != 0 {
			t.Fatal(g)
		}
	}
	if entries != 46 || s.Collection != before || !reflect.DeepEqual(before, s.Collection) {
		t.Fatal(entries)
	}
}
