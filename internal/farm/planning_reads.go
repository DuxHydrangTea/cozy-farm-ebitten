package farm

import "math"

// WheatDaylightSeconds uses gameplay's actual growth rate, not the number of plots.
func WheatDaylightSeconds(level int) int {
	return int(math.Ceil(Rule(CropWheat).Seconds / growRate(level, false)))
}

// HasAnimalRation answers the original Farm pen's ordinary, unselected feed test.
func HasAnimalRation(g *State, b int) bool {
	if g == nil || b < Chicken || b > Bee {
		return false
	}
	for _, item := range foodChoices(b, Hands) {
		if item > 0 && g.Inv[item] > 0 {
			return true
		}
	}
	return false
}
