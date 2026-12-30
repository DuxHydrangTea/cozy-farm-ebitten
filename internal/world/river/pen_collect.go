package river

import "cozyfarm.local/golang/internal/collection"

// PenCollectPlan describes one pen collection against the current bag. Product
// (eggs or milk) takes priority over retained legacy goods when a slot is shared.
type PenCollectPlan struct {
	Item                        FarmItem
	ProductOnHand, LegacyOnHand int
	ProductToBag, LegacyToBag   int
}

func (p PenCollectPlan) Stored() int { return p.ProductOnHand + p.LegacyOnHand }
func (p PenCollectPlan) Taken() int  { return p.ProductToBag + p.LegacyToBag }
func (p PenCollectPlan) Left() int   { return p.Stored() - p.Taken() }

// PenCollection reports what will fit without touching the pen or the bag.
func (s *State) PenCollection(i int) PenCollectPlan {
	o := s.pen(i)
	if o == nil {
		return PenCollectPlan{Item: -1}
	}
	p := PenCollectPlan{Item: EggItem, LegacyOnHand: o.LegacyGoods}
	if o.Kind == Barn {
		p.Item = MilkItem
	}
	for _, a := range o.Herd {
		p.ProductOnHand += a.Goods
	}
	if s.Economy == nil || s.Economy.Bag == nil {
		return p
	}
	freeSlots := BagSlots - s.UsedBagSlots()
	if freeSlots < 0 {
		return p
	}

	have := s.BagQty(p.Item)
	p.ProductToBag = min(p.ProductOnHand, s.ItemStackRoom(p.Item, have, freeSlots))
	freeSlots -= s.ItemSlotCount(p.Item, have+p.ProductToBag) - s.ItemSlotCount(p.Item, have)
	p.LegacyToBag = min(p.LegacyOnHand, s.ItemStackRoom(LegacyItem, s.BagQty(LegacyItem), freeSlots))
	return p
}

// CollectPenYield recomputes the plan at the point of collection, then applies
// both quantities without changing feed, prices, the clock, or the shipping box.
// Drain the existing herd order and leave anything that did not fit at the pen.
func (s *State) CollectPenYield(i int) PenCollectPlan {
	p := s.PenCollection(i)
	if p.Taken() == 0 {
		return p
	}
	var next *collection.State
	if p.ProductToBag > 0 {
		var err error
		next, err = s.planCollectionAcquisition(collection.Animal, []ItemAmount{{p.Item, p.ProductToBag}})
		if err != nil {
			p.ProductToBag, p.LegacyToBag = 0, 0
			return p
		}
	}
	o := &s.Objects[i]
	var xp int64
	if p.ProductToBag > 0 {
		// The herd stores a quantity, not independently identifiable cycles.
		// Award exactly once when a product-bearing animal is fully drained.
		// Use normal 1:1 catalog timing, even for accelerated QA or legacy clocks.
		rules := DefaultRealtimeProductionRules()
		cycle := rules.HenCycleMinutes
		if o.Kind == Barn {
			cycle = rules.CowCycleMinutes
		}
		award := XPFor(XPAnimal, int64(cycle))
		s.Economy.Bag[p.Item] += p.ProductToBag
		left := p.ProductToBag
		for j := range o.Herd {
			n := min(left, o.Herd[j].Goods)
			o.Herd[j].Goods -= n
			if n > 0 && o.Herd[j].Goods == 0 {
				xp += award
			}
			left -= n
			if left == 0 {
				break
			}
		}
	}
	if p.LegacyToBag > 0 {
		s.Economy.Bag[LegacyItem] += p.LegacyToBag
		o.LegacyGoods -= p.LegacyToBag
	}
	s.markObjectDirty(i)
	s.installCollection(next)
	s.AwardXP(xp)
	return p
}
