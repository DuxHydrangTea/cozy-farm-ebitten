package trade

import "cozyfarm.local/golang/internal/farm"

// RecipeSpec is a value copy of one standard recipe. Keep-seed and egg-free
// workshop variants are not selectable as paired-batch recipes in Odin.
type RecipeSpec struct {
	Output, Level int
	Inputs        [farm.NumItems]int
}

func StandardRecipe(index int) (RecipeSpec, bool) {
	if index < 0 || index >= len(recipes) || recipes[index].key != "craft" {
		return RecipeSpec{}, false
	}
	r := recipes[index]
	o := RecipeSpec{Output: r.output, Level: r.level}
	for _, m := range r.mats {
		o.Inputs[m.item] += m.n
	}
	return o, true
}
