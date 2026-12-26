package pasture

// Rows are unrelated to the natural distribution of animals. Use
// deterministic farthest-point sampling of already verified anchor
// candidates, starting near the centroid, so every prefix (4/8/12) covers
// the enclosure rather than filling the top edge before the next row.
//
// Farthest-first is deliberately not relied on as a packing optimum:
// preserve the old row-major feasible packing count on constrained or
// oddly-shaped land, and disperse the order of that packing if needed.
func distributedAnchors(candidates []int, width, spacingSquared int) []int {
	if len(candidates) == 0 {
		return nil
	}
	legacy := rowMajorAnchors(candidates, width, spacingSquared)
	spread := farthestAnchors(candidates, width, spacingSquared)
	if len(spread) >= len(legacy) {
		return spread
	}
	// Every pair in legacy passes spacing. Sampling that set cannot lose
	// a point, and its prefixes are also spread as far as that set permits.
	return farthestAnchors(legacy, width, spacingSquared)
}

func tileDistanceSquared(a, b, width int) int {
	dx, dy := a%width-b%width, a/width-b/width
	return dx*dx + dy*dy
}

func rowMajorAnchors(candidates []int, width, spacingSquared int) []int {
	var chosen []int
	for _, p := range candidates {
		ok := true
		for _, a := range chosen {
			if tileDistanceSquared(p, a, width) < spacingSquared {
				ok = false
				break
			}
		}
		if ok {
			chosen = append(chosen, p)
		}
		if len(chosen) == MaxAnimals {
			break
		}
	}
	return chosen
}

func farthestAnchors(candidates []int, width, spacingSquared int) []int {
	if len(candidates) == 0 {
		return nil
	}
	// Use integer distances and stable flattened-cell tie-breaking. The
	// centroid uses 64-bit sums and scaled squared distances so WASM and
	// native select precisely the same first anchor even for large regions.
	var sx, sy int64
	n := int64(len(candidates))
	for _, p := range candidates {
		sx += int64(p % width)
		sy += int64(p / width)
	}
	first := 0
	centroidDistance := func(p int) int64 {
		dx, dy := int64(p%width)*n-sx, int64(p/width)*n-sy
		return dx*dx + dy*dy
	}
	best := centroidDistance(candidates[0])
	for i, p := range candidates[1:] {
		d := centroidDistance(p)
		if d < best || d == best && p < candidates[first] {
			first = i + 1
			best = d
		}
	}
	chosen := make([]int, 0, min(MaxAnimals, len(candidates)))
	nearest := make([]int, len(candidates))
	for i, p := range candidates {
		nearest[i] = tileDistanceSquared(p, candidates[first], width)
	}
	chosen = append(chosen, candidates[first])
	for len(chosen) < MaxAnimals {
		index := -1
		dBest := spacingSquared - 1
		for i, d := range nearest {
			if d >= spacingSquared && (index < 0 || d > dBest || d == dBest && candidates[i] < candidates[index]) {
				index = i
				dBest = d
			}
		}
		if index < 0 {
			break
		}
		p := candidates[index]
		chosen = append(chosen, p)
		for i, q := range candidates {
			nearest[i] = min(nearest[i], tileDistanceSquared(p, q, width))
		}
	}
	return chosen
}
