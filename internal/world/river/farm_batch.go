package river

import "cozyfarm.local/golang/internal/collection"

// FarmRecipe describes an existing conversion in units per batch. Quantities
// and prices of those products remain independent of the workshop UI.
type FarmRecipe struct {
	Input, Output           FarmItem
	InputUnits, OutputUnits int
}

const FarmRecipeCount = 3
const MaxFarmBatchSize = 10

var farmRecipes = [FarmRecipeCount]FarmRecipe{
	{ProduceItem(CropWheat), RationItem, 1, 3},
	{ProduceItem(CropWheat), FlourItem, 1, 1},
	{MilkItem, CheeseItem, 1, 1},
}

func FarmRecipeAt(i int) (FarmRecipe, bool) {
	if i < 0 || i >= len(farmRecipes) {
		return FarmRecipe{}, false
	}
	return farmRecipes[i], true
}

type FarmBatchStatus uint8

const (
	FarmBatchInvalid FarmBatchStatus = iota
	FarmBatchReady
	FarmBatchNeedInput
	FarmBatchNoSpace
)

// FarmBatchPlan previews both sides of a single atomic exchange. The output
// capacity also includes slots freed when the input stack is used.
type FarmBatchPlan struct {
	Input, Output                FarmItem
	Need, Give, Have, SlotsAfter int
	Status                       FarmBatchStatus
}

func (s *State) PlanFarmBatch(recipe, batches int) FarmBatchPlan {
	r, ok := FarmRecipeAt(recipe)
	if s.InTown() || !ok {
		return FarmBatchPlan{}
	}
	return s.planFarmExchange(r, batches)
}

func (s *State) planFarmExchange(r FarmRecipe, batches int) FarmBatchPlan {
	if batches < 1 || batches > MaxFarmBatchSize || s.Economy == nil || s.Economy.Bag == nil {
		return FarmBatchPlan{}
	}
	bag := s.Economy.Bag
	p := FarmBatchPlan{Input: r.Input, Output: r.Output, Need: s.AmountUnits(ItemAmount{r.Input, r.InputUnits}).Quantity * batches, Give: s.AmountUnits(ItemAmount{r.Output, r.OutputUnits}).Quantity * batches, Have: bag[r.Input]}
	if p.Have < p.Need {
		p.Status = FarmBatchNeedInput
		return p
	}
	out := bag[r.Output]
	afterInput := p.Have - p.Need
	p.SlotsAfter = recipeUsedSlots(s, bag) - recipeSlotCount(s, r.Input, p.Have) + recipeSlotCount(s, r.Input, afterInput)
	if r.Input == r.Output {
		out = afterInput
	}
	p.SlotsAfter += recipeSlotCount(s, r.Output, out+p.Give) - recipeSlotCount(s, r.Output, out)
	if p.SlotsAfter > BagSlots {
		p.Status = FarmBatchNoSpace
	} else {
		p.Status = FarmBatchReady
	}
	return p
}

func (s *State) ProcessFarmBatch(recipe, batches int) bool {
	p := s.PlanFarmBatch(recipe, batches)
	if p.Status != FarmBatchReady {
		return false
	}
	next, err := s.planCollectionAcquisition(collection.Processing, []ItemAmount{{p.Output, p.Give}})
	if err != nil || !s.exchange(p.Input, p.Need, p.Output, p.Give) {
		return false
	}
	s.installCollection(next)
	// Instant recipes have no timed duration (H=0). The validated batch
	// count is independent of output units and equals sequential processing.
	s.AwardXP(int64(batches) * XPFor(XPProcess, 0))
	return true
}
