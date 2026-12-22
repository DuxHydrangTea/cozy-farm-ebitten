package desktop

import r "cozyfarm.local/golang/internal/world/river"

// Mouse coordinates and a widget ID are insufficient: the same button can
// now name a different item or the Confirm half of a new warehouse quote.
// Keep only comparable, logical data, not UI messages or cursor coordinates.
type riverInventoryPointerKey struct {
	farm                                *r.State
	ref, quoteRef                       r.InventoryRef
	direction, quoteDirection           r.InventoryDirection
	warehouse, review, shedTab          bool
	focus, amount, wood, stored         int
	quoteAmount, quoteWood, quoteStored int
	selected, gridItem                  r.QuickItemID
	links                               r.QuickSlots
}

func (g *riverGame) riverInventoryPointerKey() riverInventoryPointerKey {
	v := &g.inv
	k := riverInventoryPointerKey{
		farm: v.source, ref: v.ref, direction: v.direction,
		warehouse: v.warehouse, review: v.review, shedTab: v.shedTab,
		focus: v.focus, amount: v.amount, selected: v.selected, links: *g.quickLinks(),
	}
	if v.pressed >= invGrid && v.pressed < invGrid+invGridN {
		k.gridItem = g.invItems()[v.pressed-invGrid]
	}
	if v.warehouse {
		k.wood = g.s.Wood
		if i, ok := g.s.InventoryShed(v.ref); ok {
			k.stored = g.s.Objects[i].Stored
		}
	}
	if v.review {
		k.quoteRef, k.quoteDirection = v.quote.Ref, v.quote.Direction
		k.quoteAmount, k.quoteWood, k.quoteStored = v.quote.Amount, v.quote.Wood, v.quote.Stored
	}
	return k
}

func (v *riverInventory) cancelPointer() {
	v.pressed, v.pressX, v.pressY = 0, 0, 0
	v.dragging, v.dragged = false, r.QuickEmpty
	v.pointerKey = riverInventoryPointerKey{}
}

func (g *riverGame) inventoryPointerHasOwner() bool {
	return g.s != nil && g.inv.open && g.inv.source == g.s &&
		!g.help && !g.saveExit.open && !g.farmPanel.open && !g.cropPicker && !g.mapOpen
}

func (g *riverGame) cancelChangedInventoryPointer() {
	v := &g.inv
	if v.pressed != 0 &&
		(!g.inventoryPointerHasOwner() || v.pointerKey != g.riverInventoryPointerKey()) {
		v.cancelPointer()
	}
}
