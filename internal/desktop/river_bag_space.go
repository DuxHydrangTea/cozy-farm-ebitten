package desktop

import (
	"fmt"
	"slices"

	r "cozyfarm.local/golang/internal/world/river"
)

func riverBagSpaceHeader(space r.FarmBagSpace, states ...*r.State) string {
	if len(states) > 0 && states[0].UnitEconomyActive() {
		return fmt.Sprintf("Túi nông sản · %d/%d ô dùng · sức chứa theo món", space.UsedSlots, r.BagSlots)
	}
	return fmt.Sprintf("Túi nông sản · %d/%d ô dùng · %d cùng loại/ô", space.UsedSlots, r.BagSlots, r.StackLimit)
}

func riverBagItemRoom(space r.FarmBagSpace) string {
	if space.ItemRoom == 0 {
		return "Món này hết chỗ"
	}
	return fmt.Sprintf("Còn chỗ cho %d", space.ItemRoom)
}

// A full bag can still have room in one stack; show the specific selected
// item in the normal seed shop and shipping ledger, not a recipe exchange.
func (g *riverGame) farmBagSpaceReadout() (r.FarmBagSpace, bool) {
	p := g.farmPanel
	id := r.FarmItem(-1)
	if p.mode == farmShipping {
		id = p.item
	} else if p.mode == farmShop && !g.inGreenhouseSeedPanel() {
		id = r.SeedItem(p.pick)
	}
	space := g.s.BagSpace(id)
	return space, id >= 0 && id < r.FarmItemCount && space.UsedSlots >= r.BagSlots
}

func (g *riverGame) prepareRiverBagSpaceProof(blocked bool) error {
	s := g.s
	n := r.StackLimit - 5
	if blocked {
		n = r.StackLimit
	}
	s.Economy.Bag = map[r.FarmItem]int{r.EggItem: n}
	for _, c := range r.Crops() {
		s.Economy.Bag[r.SeedItem(c)] = 1
	}
	for _, c := range r.Crops() {
		if len(s.Economy.Bag) >= r.BagSlots {
			break
		}
		s.Economy.Bag[r.ProduceItem(c)] = 1
	}
	s.Economy.Shipping[r.EggItem] = 20
	g.openFarmPanel(farmShipping, -1)
	g.farmPanel.shipFilter = shipQueued
	items := g.farmGridItems()
	at := slices.Index(items, r.EggItem)
	if at < 0 {
		return fmt.Errorf("bag fixture misses queued eggs")
	}
	g.selectShippingItem(items, at)
	space, show := g.farmBagSpaceReadout()
	if !show || space.UsedSlots != r.BagSlots || space.ItemRoom != r.StackLimit-n || s.MaxWithdrawShip(r.EggItem) != space.ItemRoom || s.ShipQty(r.EggItem) != 20 {
		return fmt.Errorf("bag/readout diverged from same-item acceptance: %+v", space)
	}
	return nil
}
