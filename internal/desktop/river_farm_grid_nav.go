package desktop

// Prefer a logical neighbour in the 4×2 crop/item gallery before running
// geometric navigation between the gallery, filters, tabs and actions.
func farmGridNeighbor(buttons []farmButton, focus, dx, dy int) int {
	if focus < fCell || focus >= fCell+8 || dx == 0 && dy == 0 || dx != 0 && dy != 0 {
		return 0
	}
	row, col := (focus-fCell)/4, (focus-fCell)%4
	r, c := row+dy, col+dx
	if r < 0 || r >= 2 || c < 0 || c >= 4 {
		return 0
	}
	want := fCell + r*4 + c
	closest, distance := 0, 4
	for _, b := range buttons {
		if !b.enabled || b.id < fCell || b.id >= fCell+8 {
			continue
		}
		if b.id == want {
			return want
		}
		if dy != 0 && (b.id-fCell)/4 == r {
			d := (b.id-fCell)%4 - c
			d = max(d, -d)
			if d < distance {
				closest, distance = b.id, d
			}
		}
	}
	return closest
}
