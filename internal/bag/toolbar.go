package bag

import f "cozyfarm.local/golang/internal/farm"

const Page = 16

// Grid follows the original two-column page without horizontal wrap.
func Grid(item, h, v int) int {
	item = max(1, min(item, f.NumItems-1))
	first := 1 + (item-1)/Page*Page
	end := min(f.NumItems-1, first+Page-1)
	col := (item - first) % 2
	if h > 0 && col == 0 && item < end {
		item++
	} else if h < 0 && col == 1 {
		item--
	}
	n := item + 2*max(-1, min(1, v))
	if n >= first && n <= end {
		item = n
	}
	return item
}
func Eligible(i int) bool { c := Category(i); return c == Seeds || c == Crops || c == Supplies }
func Layout(g *f.State) (out [9]int) {
	if g == nil {
		return
	}
	tmp := *g
	tmp.ToolPin = 0
	for i := range out {
		tmp.Slot = i
		out[i] = tmp.SelectedItem()
	}
	return
}
func SelectSlot(g *f.State, slot int) bool {
	if g == nil || slot < 0 || slot >= 9 {
		return false
	}
	changed := g.Slot != slot || g.ToolPin != 0
	g.Slot, g.ToolPin = slot, 0
	return changed
}
func BoundSlot(g *f.State, item int) int {
	if g == nil {
		return -1
	}
	if item == 0 {
		return 0
	}
	b := Layout(g)
	if g.Slot > 0 && g.Slot < len(b) && b[g.Slot] == item {
		return g.Slot
	}
	for i := 1; i < len(b); i++ {
		if b[i] == item {
			return i
		}
	}
	return -1
}

// Equip chooses a bound slot or a transient tool; never rewrites the toolbar.
func Equip(g *f.State, item int) bool {
	if g == nil || !Eligible(item) {
		return false
	}
	if i := BoundSlot(g, item); i >= 0 {
		SelectSlot(g, i)
	} else {
		g.ToolPin = item
	}
	return true
}
func Assign(g *f.State, slot, item int) bool {
	if g == nil || slot <= 0 || slot >= 9 || !Eligible(item) {
		return false
	}
	with := Layout(g)
	with[slot] = item
	g.BarCustom, g.BarLayout = true, with
	SelectSlot(g, slot)
	return true
}
func Reset(g *f.State) {
	if g == nil {
		return
	}
	g.BarCustom = false
	g.ToolPin = 0
	g.BarLayout = Layout(g)
}
