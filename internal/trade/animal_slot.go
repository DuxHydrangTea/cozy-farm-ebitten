package trade

import f "cozyfarm.local/golang/internal/farm"

// AnimalLastSlotMissing mirrors the original space reminder. It is not an
// affordability or rehome eligibility check; the offering code does those.
func AnimalLastSlotMissing(g *f.State, planned int) int {
	if g == nil {
		return f.BeastNone
	}
	var counts [f.Bee + 1]int
	for _, a := range g.Animals {
		if a.Kind >= f.BeastNone && a.Kind <= f.Bee {
			counts[a.Kind]++
		}
	}
	return animalLastSlot(counts, planned)
}

func animalLastSlot(counts [f.Bee + 1]int, planned int) int {
	if planned <= f.BeastNone || planned > f.Bee || counts[f.BeastNone] != 1 {
		return f.BeastNone
	}
	if planned != f.Bee && counts[f.Bee] == 0 {
		return f.Bee
	}
	for b := f.Chicken; b <= f.Bee; b++ {
		if b != planned && counts[b] == 0 {
			return b
		}
	}
	return f.BeastNone
}

// LastSlotWarning reads the roster from the immutable counter offer, so the
// preview and eventual receipt describe the same actionable purchase.
func LastSlotWarning(o Offer) int {
	if o.Counter != Livestock || o.Key != "buy-animal" || o.Reason != "" {
		return f.BeastNone
	}
	return animalLastSlot(o.beasts, o.Item)
}
