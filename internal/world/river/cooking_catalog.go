package river

import "errors"

// P3.2 approved catalog. Preview remains read-only; only a real kitchen
// ticket may enqueue or claim a dish.
type CookingID string

const (
	CookingOmelette  CookingID = "omelette"
	CookingBread     CookingID = "bread"
	CookingSalad     CookingID = "salad"
	CookingFishDish  CookingID = "fish_dish"
	CookingFruitTart CookingID = "fruit_tart"
)

type CookingUnlock string

const (
	CookingMeetChef            CookingUnlock = "meet_chef"
	CookingLearnFlour          CookingUnlock = "learn_flour"
	CookingFirstFish           CookingUnlock = "first_fish"
	CookingRestaurantMilestone CookingUnlock = "restaurant_milestone"
)

// Unlocks are read-only inputs from existing systems; this draft does not
// infer familiarity or progression from possession of an ingredient.
type CookingUnlocks struct{ MetChef, FlourRecipeKnown, RestaurantMilestone, FishClaimed bool }

func (u CookingUnlocks) Allows(k CookingUnlock) bool {
	switch k {
	case CookingMeetChef:
		return u.MetChef
	case CookingLearnFlour:
		return u.MetChef && u.FlourRecipeKnown
	case CookingFirstFish:
		return u.MetChef && u.FishClaimed
	case CookingRestaurantMilestone:
		return u.MetChef && u.RestaurantMilestone
	}
	return false
}

type CookingIngredientSlot struct {
	Label   string
	Allowed []FarmItem
	Units   int
}
type CookingCandidate struct {
	ID                                                        CookingID
	Name                                                      string
	Unlock                                                    CookingUnlock
	Ingredients                                               []CookingIngredientSlot
	DurationMinutes, MaxBatch, OutputUnits, ProposedUnitPrice int
}

func cookingProduce(crops ...Crop) []FarmItem {
	out := make([]FarmItem, 0, len(crops))
	for _, c := range crops {
		out = append(out, ProduceItem(c))
	}
	return out
}
func cookingVeg() []FarmItem {
	return cookingProduce(CropTomato, CropCarrot, CropWhiteCarrot, CropCabbage, CropCucumber, CropRedPepper, CropYellowPepper, CropGreenPepper, CropBeetroot)
}
func cookingFruit() []FarmItem {
	return cookingProduce(CropApple, CropCherry, CropPeach, CropPear, CropStrawberry, CropPurpleBerry, CropRedBerry, CropGrape, CropWatermelon)
}
func cookingFixed(label string, i FarmItem, n int) CookingIngredientSlot {
	return CookingIngredientSlot{Label: label, Allowed: []FarmItem{i}, Units: n}
}

// CookingCandidates returns fresh slices in deterministic display order.
func CookingCandidates() []CookingCandidate {
	return []CookingCandidate{
		{ID: CookingOmelette, Name: "Trứng chiên", Unlock: CookingMeetChef, Ingredients: []CookingIngredientSlot{cookingFixed("Trứng", EggItem, 2)}, DurationMinutes: 20, MaxBatch: MaxFarmBatchSize, OutputUnits: 1, ProposedUnitPrice: 13},
		{ID: CookingBread, Name: "Bánh mì", Unlock: CookingLearnFlour, Ingredients: []CookingIngredientSlot{cookingFixed("Bột mì", FlourItem, 2)}, DurationMinutes: 30, MaxBatch: MaxFarmBatchSize, OutputUnits: 1, ProposedUnitPrice: 20},
		{ID: CookingSalad, Name: "Salad", Unlock: CookingMeetChef, Ingredients: []CookingIngredientSlot{{Label: "Rau 1", Allowed: cookingVeg(), Units: 1}, {Label: "Rau 2", Allowed: cookingVeg(), Units: 1}}, DurationMinutes: 20, MaxBatch: MaxFarmBatchSize, OutputUnits: 1, ProposedUnitPrice: 16},
		{ID: CookingFishDish, Name: "Cá áp chảo", Unlock: CookingFirstFish, Ingredients: []CookingIngredientSlot{cookingFixed("Cá thường", CommonFishItem, 1), {Label: "Rau", Allowed: cookingVeg(), Units: 1}}, DurationMinutes: 30, MaxBatch: MaxFarmBatchSize, OutputUnits: 1, ProposedUnitPrice: 16},
		{ID: CookingFruitTart, Name: "Tart trái cây", Unlock: CookingRestaurantMilestone, Ingredients: []CookingIngredientSlot{cookingFixed("Bột mì", FlourItem, 1), cookingFixed("Trứng", EggItem, 1), {Label: "Trái cây", Allowed: cookingFruit(), Units: 1}}, DurationMinutes: 45, MaxBatch: MaxFarmBatchSize, OutputUnits: 1, ProposedUnitPrice: 28},
	}
}
func CookingCandidateByID(id CookingID) (CookingCandidate, bool) {
	for _, c := range CookingCandidates() {
		if c.ID == id {
			return c, true
		}
	}
	return CookingCandidate{}, false
}

var (
	ErrCookingCandidate = errors.New("unknown cooking candidate")
	ErrCookingLocked    = errors.New("cooking recipe locked")
	ErrCookingChoice    = errors.New("invalid cooking ingredient choice")
	ErrCookingBatch     = errors.New("invalid cooking batch")
	ErrCookingBag       = errors.New("cooking bag unavailable")
)

type CookingInputPreview struct {
	Item       FarmItem
	Need, Have int
}

// CookingPreview is deliberately not an executable quote. CanSupply only
// describes input stock, not output capacity, art, station or enqueue rights.
// It creates no ticket, event, job, item, state or reward.
type CookingPreview struct {
	ID                                                        CookingID
	Batch                                                     int
	Inputs                                                    []CookingInputPreview
	OutputUnits, DurationMinutes, RawValue, ProposedSaleValue int
	CanSupply                                                 bool
}

func PlanCookingCandidate(s *State, id CookingID, choices []FarmItem, batch int, unlocks CookingUnlocks) (CookingPreview, error) {
	c, ok := CookingCandidateByID(id)
	if !ok {
		return CookingPreview{}, ErrCookingCandidate
	}
	if !unlocks.Allows(c.Unlock) {
		return CookingPreview{}, ErrCookingLocked
	}
	if batch < 1 || batch > c.MaxBatch {
		return CookingPreview{}, ErrCookingBatch
	}
	if len(choices) != len(c.Ingredients) {
		return CookingPreview{}, ErrCookingChoice
	}
	if s == nil || s.Economy == nil || s.Economy.Bag == nil {
		return CookingPreview{}, ErrCookingBag
	}
	for item, n := range s.Economy.Bag {
		if !item.Valid() || n < 0 || int64(n) > int64(BagSlots)*int64(s.ItemStackLimit(item)) {
			return CookingPreview{}, ErrCookingBag
		}
	}
	if recipeUsedSlots(s, s.Economy.Bag) > BagSlots {
		return CookingPreview{}, ErrCookingBag
	}
	lines := make([]ItemAmount, len(choices))
	for i, item := range choices {
		allowed := false
		for _, x := range c.Ingredients[i].Allowed {
			if x == item {
				allowed = true
				break
			}
		}
		if !allowed || !item.Valid() {
			return CookingPreview{}, ErrCookingChoice
		}
		lines[i] = s.AmountUnits(ItemAmount{Item: item, Quantity: c.Ingredients[i].Units * batch})
	}
	aggregated, err := recipeAggregateAmounts(s, lines)
	if err != nil {
		return CookingPreview{}, err
	}
	product, _ := KitchenProduct(id)
	output := s.AmountUnits(ItemAmount{product, c.OutputUnits * batch}).Quantity
	p := CookingPreview{ID: id, Batch: batch, OutputUnits: output, DurationMinutes: c.DurationMinutes * batch, ProposedSaleValue: s.CoinScale(c.ProposedUnitPrice) * c.OutputUnits * batch, CanSupply: true}
	for _, line := range aggregated {
		have := s.BagQty(line.Item)
		if have < 0 || int64(have) > int64(BagSlots)*int64(s.ItemStackLimit(line.Item)) {
			return CookingPreview{}, ErrCookingBag
		}
		p.Inputs = append(p.Inputs, CookingInputPreview{line.Item, line.Quantity, have})
		p.RawValue += s.ItemPrice(line.Item) * line.Quantity
		if have < line.Quantity {
			p.CanSupply = false
		}
	}
	return p, nil
}
