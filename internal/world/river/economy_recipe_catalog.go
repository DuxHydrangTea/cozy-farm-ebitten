package river

// RecipeDefinition is the immutable data contract for both instant workshop
// recipes and future timed jobs. A job must snapshot Inputs/Outputs and its
// ready minute at start so catalog updates cannot alter claimed goods.
type RecipeDefinition struct {
	ID, StationKind, IconKey  string
	Inputs, Outputs           []ItemAmount
	DurationMinutes, MaxBatch int
	UnitEconomy               bool
}

const WorkshopStationKind = "workshop"

// WorkshopRecipeDefinition retains the three existing recipe IDs and ratios;
// do not reorder FarmRecipeAt or change its current instant gameplay.
func WorkshopRecipeDefinition(index int) (RecipeDefinition, bool) {
	r, ok := FarmRecipeAt(index)
	if !ok {
		return RecipeDefinition{}, false
	}
	ids := [FarmRecipeCount]string{"grain_ration", "grain_flour", "dairy_cheese"}
	info, _ := FarmItemInfo(r.Output)
	return RecipeDefinition{ID: ids[index], StationKind: WorkshopStationKind, IconKey: info.IconKey, Inputs: []ItemAmount{{r.Input, r.InputUnits}}, Outputs: []ItemAmount{{r.Output, r.OutputUnits}}, MaxBatch: MaxFarmBatchSize}, true
}

// State-aware recipe definition for UI and new executable jobs. Legacy
// callers keep the authored lot quantities through the original function.
func (s *State) WorkshopRecipeDefinition(index int) (RecipeDefinition, bool) {
	d, ok := WorkshopRecipeDefinition(index)
	if !ok {
		return d, false
	}
	return s.unitRecipeDefinition(d), true
}
