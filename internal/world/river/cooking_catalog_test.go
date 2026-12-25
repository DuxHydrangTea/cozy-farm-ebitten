package river

import (
	"errors"
	"maps"
	"testing"
)

var cookingAllUnlocked = CookingUnlocks{MetChef: true, FlourRecipeKnown: true, RestaurantMilestone: true, FishClaimed: true}

func TestCookingCandidateCatalogApprovedAndBounded(t *testing.T) {
	all := CookingCandidates()
	if len(all) != 5 || OreItem != 71 || BreadItem != 78 || SaladItem != 79 || CookedFishItem != 80 || FruitTartItem != 81 {
		t.Fatalf("new item IDs or wrong candidate count: %d, %d", len(all), OreItem)
	}
	seen := map[CookingID]bool{}
	for _, c := range all {
		if seen[c.ID] || c.ID == "" || c.Name == "" || c.MaxBatch != 10 || c.DurationMinutes <= 0 || c.OutputUnits != 1 {
			t.Fatal(c)
		}
		seen[c.ID] = true
		for _, slot := range c.Ingredients {
			if slot.Units <= 0 || len(slot.Allowed) == 0 {
				t.Fatal(slot)
			}
			for _, id := range slot.Allowed {
				info, ok := FarmItemInfo(id)
				if !ok || info.BasePrice <= 0 || info.Category == CategorySeed || info.Category == CategoryMaterial || info.Category == CategoryLegacy || info.Category == CategoryFeed {
					t.Fatal(id, info)
				}
			}
		}
	}
	if c, ok := CookingCandidateByID("fish_dish"); !ok || len(c.Ingredients[0].Allowed) != 1 || c.Ingredients[0].Allowed[0] != CommonFishItem {
		t.Fatal("fish ingredient not restricted")
	}
	all[0].Ingredients[0].Allowed[0] = OreItem
	fresh, _ := CookingCandidateByID(CookingOmelette)
	if fresh.Ingredients[0].Allowed[0] != EggItem {
		t.Fatal("catalog slice aliased")
	}
}
func TestCookingPreviewDuplicateAndMissingInputs(t *testing.T) {
	s := New()
	carrot := ProduceItem(CropCarrot)
	tomato := ProduceItem(CropTomato)
	s.Economy.Bag = map[FarmItem]int{carrot: 1, tomato: 10}
	s.Economy.Shipping[carrot] = 90
	before := maps.Clone(s.Economy.Bag)
	seq := s.Economy.TransactionSeq
	p, err := PlanCookingCandidate(s, CookingSalad, []FarmItem{carrot, carrot}, 1, cookingAllUnlocked)
	if err != nil || p.CanSupply || len(p.Inputs) != 1 || p.Inputs[0].Need != 2 || p.Inputs[0].Have != 1 {
		t.Fatal(p, err)
	}
	p, err = PlanCookingCandidate(s, CookingSalad, []FarmItem{carrot, tomato}, 1, cookingAllUnlocked)
	if err != nil || !p.CanSupply || len(p.Inputs) != 2 || p.OutputUnits != 1 || p.RawValue != 12 || p.ProposedSaleValue != 16 || p.DurationMinutes != 20 {
		t.Fatal(p, err)
	}
	if !maps.Equal(before, s.Economy.Bag) || s.Coins != 100 || s.Wood != 12 || s.Economy.TransactionSeq != seq || s.ShipQty(carrot) != 90 {
		t.Fatal("preview mutated or consumed escrow")
	}
}
func TestCookingPreviewBatchUnlockAndInvalidChoices(t *testing.T) {
	s := New()
	s.Economy.Bag = map[FarmItem]int{EggItem: 10, FlourItem: 10, ProduceItem(CropApple): 10}
	choices := []FarmItem{FlourItem, EggItem, ProduceItem(CropApple)}
	for _, tc := range []struct {
		u       CookingUnlocks
		batch   int
		choices []FarmItem
		want    error
	}{{CookingUnlocks{}, 1, choices, ErrCookingLocked}, {CookingUnlocks{MetChef: true}, 1, choices, ErrCookingLocked}, {cookingAllUnlocked, 0, choices, ErrCookingBatch}, {cookingAllUnlocked, 11, choices, ErrCookingBatch}, {cookingAllUnlocked, int(^uint(0) >> 1), choices, ErrCookingBatch}, {cookingAllUnlocked, 1, []FarmItem{FlourItem, EggItem}, ErrCookingChoice}, {cookingAllUnlocked, 1, []FarmItem{FlourItem, EggItem, SeedItem(CropApple)}, ErrCookingChoice}, {cookingAllUnlocked, 1, []FarmItem{FlourItem, EggItem, ProduceItem(CropCabbage)}, ErrCookingChoice}} {
		if _, err := PlanCookingCandidate(s, CookingFruitTart, tc.choices, tc.batch, tc.u); !errors.Is(err, tc.want) {
			t.Fatalf("%+v got %v", tc, err)
		}
	}
	p, err := PlanCookingCandidate(s, CookingFruitTart, choices, 10, cookingAllUnlocked)
	if err != nil || !p.CanSupply || p.OutputUnits != 10 || p.DurationMinutes != 450 || p.ProposedSaleValue != 280 || p.RawValue != 250 {
		t.Fatal(p, err)
	}
	s.Economy.Bag[EggItem] = 9
	p, err = PlanCookingCandidate(s, CookingFruitTart, choices, 10, cookingAllUnlocked)
	if err != nil || p.CanSupply {
		t.Fatal("missing single line", p, err)
	}
	if _, err := PlanCookingCandidate(s, CookingBread, []FarmItem{FlourItem}, 1, CookingUnlocks{MetChef: true}); !errors.Is(err, ErrCookingLocked) {
		t.Fatal(err)
	}
	if _, err := PlanCookingCandidate(s, CookingOmelette, []FarmItem{EggItem}, 1, CookingUnlocks{MetChef: true}); err != nil {
		t.Fatal(err)
	}
}
func TestCookingEveryIngredientCombinationHasBoundedPremium(t *testing.T) {
	s := New()
	for _, c := range CookingCandidates() {
		var walk func(int, []FarmItem)
		walk = func(index int, choices []FarmItem) {
			if index == len(c.Ingredients) {
				for _, id := range choices {
					s.Economy.Bag[id] = 20
				}
				p, err := PlanCookingCandidate(s, c.ID, choices, 1, cookingAllUnlocked)
				if err != nil || !p.CanSupply || p.ProposedSaleValue <= p.RawValue || p.ProposedSaleValue >= 2*p.RawValue {
					t.Fatalf("%s %v quote %+v err %v", c.ID, choices, p, err)
				}
				return
			}
			for _, id := range c.Ingredients[index].Allowed {
				walk(index+1, append(choices, id))
			}
		}
		walk(0, nil)
	}
}

func TestCookingFullBagReadOnlyAndBatchFive(t *testing.T) {
	s := New()
	s.Economy.Bag = map[FarmItem]int{FlourItem: 10, StoneItem: 35 * StackLimit}
	before := maps.Clone(s.Economy.Bag)
	p, err := PlanCookingCandidate(s, CookingBread, []FarmItem{FlourItem}, 5, cookingAllUnlocked)
	if err != nil || !p.CanSupply || p.OutputUnits != 5 || p.DurationMinutes != 150 || p.Inputs[0].Need != 10 || !maps.Equal(before, s.Economy.Bag) {
		t.Fatal("full bag only previews input", p, err)
	}
	s.Economy.Bag[StoneItem] = 36 * StackLimit
	if _, err = PlanCookingCandidate(s, CookingBread, []FarmItem{FlourItem}, 5, cookingAllUnlocked); !errors.Is(err, ErrCookingBag) {
		t.Fatal("over capacity invalid bag", err)
	}
	s.Economy.Bag[StoneItem] = -1
	if _, err = PlanCookingCandidate(s, CookingBread, []FarmItem{FlourItem}, 5, cookingAllUnlocked); !errors.Is(err, ErrCookingBag) {
		t.Fatal("negative bag", err)
	}
}
