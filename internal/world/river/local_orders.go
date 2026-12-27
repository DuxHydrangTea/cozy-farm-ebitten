package river

// LocalOrderProgress is absent until the first order is fulfilled. It is
// independent from the shipping basket and its dawn settlement.
type LocalOrderProgress struct {
	Completed, LastFulfilledDay int
}

type LocalOrderLine struct {
	Item     FarmItem
	Quantity int
}

type LocalOrderOffer struct {
	// Sequence identifies the displayed request; stale confirmations fail.
	Sequence int
	Lines    []LocalOrderLine
	Reward   int
	// Available is the day limit, independent of goods in the player's bag.
	Available bool
}

type localOrderSpec struct {
	lines  []LocalOrderLine
	reward int
}

// Keep this rotation stable for version 1 saves. Rewards are fixed and only
// slightly higher than the same goods in the regular shipping basket.
var localOrderCatalog = [...]localOrderSpec{
	{[]LocalOrderLine{{ProduceItem(CropWheat), 3}}, 22},
	{[]LocalOrderLine{{EggItem, 2}, {MilkItem, 1}}, 22},
	{[]LocalOrderLine{{FlourItem, 1}, {CheeseItem, 1}}, 23},
}

func (p *LocalOrderProgress) valid(day int) bool {
	// A migrated farm may start before its first 06:00 (care day -1).
	return p == nil || (p.Completed > 0 &&
		p.LastFulfilledDay >= -1 && p.LastFulfilledDay <= day &&
		p.Completed <= p.LastFulfilledDay+2)
}

func (s *State) LocalOrder() LocalOrderOffer {
	day := careDay(s.Minutes)
	serial := 0
	ready := s.Economy != nil
	if ready {
		p := s.Economy.LocalOrders
		if !p.valid(day) {
			return LocalOrderOffer{}
		}
		if p != nil {
			serial = p.Completed
			ready = p.LastFulfilledDay < day
		}
	}
	spec := localOrderCatalog[serial%len(localOrderCatalog)]
	lines := append([]LocalOrderLine(nil), spec.lines...)
	for i, line := range lines {
		lines[i] = LocalOrderLine(s.AmountUnits(ItemAmount(line)))
	}
	return LocalOrderOffer{
		Sequence:  serial,
		Lines:     lines,
		Reward:    s.CoinScale(spec.reward),
		Available: ready,
	}
}

func (s *State) CanFulfillLocalOrder(sequence int) bool {
	offer := s.LocalOrder()
	return s.canFulfillLocalOrder(offer, sequence)
}

func (s *State) canFulfillLocalOrder(offer LocalOrderOffer, sequence int) bool {
	const maxInt = int(^uint(0) >> 1)
	if !offer.Available || offer.Sequence != sequence || offer.Reward <= 0 || len(offer.Lines) == 0 || s.Coins > maxInt-offer.Reward {
		return false
	}
	var seen [FarmItemCount]bool
	for _, line := range offer.Lines {
		if !line.Item.valid() || line.Quantity <= 0 || seen[line.Item] || s.BagQty(line.Item) < line.Quantity {
			return false
		}
		seen[line.Item] = true
	}
	return true
}

func (s *State) FulfillLocalOrder(sequence int) bool {
	offer := s.LocalOrder()
	if !s.canFulfillLocalOrder(offer, sequence) {
		return false
	}
	// Preflight every line before changing anything. Each catalog line names
	// a distinct bag item; a queued item is never eligible.
	bag := s.Economy.Bag
	for _, line := range offer.Lines {
		n := bag[line.Item] - line.Quantity
		if n == 0 {
			delete(bag, line.Item)
		} else {
			bag[line.Item] = n
		}
	}
	s.Coins += offer.Reward
	s.Economy.LocalOrders = &LocalOrderProgress{
		Completed:        offer.Sequence + 1,
		LastFulfilledDay: careDay(s.Minutes),
	}
	return true
}
