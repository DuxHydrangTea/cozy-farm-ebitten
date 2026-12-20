package trade

// MaterialQuote exposes ordered ingredient counts, not a transaction handle.
type MaterialQuote struct{ Item, Amount int }

func NextDeedMaterials(level int) ([3]MaterialQuote, int, bool) {
	var out [3]MaterialQuote
	if level < 0 || level >= len(upgrades) {
		return out, 0, false
	}
	u := upgrades[level]
	for i, m := range u.mats {
		out[i] = MaterialQuote{m.item, m.n}
	}
	return out, u.coins, true
}
func StandardMaterialsFor(item, level int) ([3]MaterialQuote, bool) {
	var out [3]MaterialQuote
	for _, r := range recipes {
		if r.key != "craft" || r.output != item || r.level > level {
			continue
		}
		for i, m := range r.mats {
			out[i] = MaterialQuote{m.item, m.n}
		}
		return out, true
	}
	return out, false
}
