package desktop

func (g *riverGame) riverBagSaveEnabled() bool {
	v := &g.inv
	return g.path != "" && !g.check && g.cropReview == nil && !g.help &&
		v.open && v.source == g.s && !v.review && !v.dragging
}

// Inventory input can be keyboard, controller or pointer. All three issue the
// same request, which is consumed only in this update's existing save frame.
func (g *riverGame) saveFromRiverBag(f *riverSaveFrame, write riverSaveWriter) error {
	requested := g.inv.saveTap
	g.inv.saveTap = false
	if !requested || !g.riverBagSaveEnabled() || !g.inventoryStillOpen() {
		return nil
	}
	return f.save(g, true, false, false, write)
}
