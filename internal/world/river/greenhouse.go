package river

const GreenhouseSeedOutput = 2

// PlanGreenhouseSeed quotes one harvested crop into seeds of that same crop.
// Glass is required and its legacy production counters are never involved.
func (s *State) PlanGreenhouseSeed(i int, c Crop) FarmBatchPlan {
	if s.InTown() || i < 0 || i >= len(s.Objects) || s.Objects[i].Kind != Glass || !c.Valid() {
		return FarmBatchPlan{}
	}
	return s.planFarmExchange(FarmRecipe{ProduceItem(c), SeedItem(c), 1, GreenhouseSeedOutput}, 1)
}

func (s *State) ExtractGreenhouseSeed(i int, c Crop) bool {
	p := s.PlanGreenhouseSeed(i, c)
	if p.Status != FarmBatchReady || !s.exchange(p.Input, p.Need, p.Output, p.Give) {
		return false
	}
	s.PinNewSeed(c)
	return true
}
