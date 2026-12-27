package river

import "fmt"

func (s *State) residentUnitPrice(item FarmItem, lotPrice int) (int, error) {
	scaled, err := s.ScaleCoinChecked(lotPrice)
	if err != nil {
		return 0, err
	}
	if lotPrice == item.Price() {
		return s.ItemPrice(item), nil
	}
	// Historic catalog prices may differ; preserve old frozen lot price and
	// use an integer readable unit price, never recompute the promised reward.
	return max(1, scaled/s.ItemYield(item)), nil
}

func validResidentRewardItemFor(s *State, line *LocalOrderLine) bool {
	if s == nil || !s.UnitEconomyActive() {
		return validResidentRewardItem(line)
	}
	return line == nil || line.Item.valid() && line.Quantity > 0 && line.Quantity%s.ItemYield(line.Item) == 0 && recipeSlotCount(s, line.Item, line.Quantity) <= BagSlots
}

func residentOrderRewardFor(s *State, o ResidentOrderOffer) (int, bool) {
	if s == nil || !s.UnitEconomyActive() {
		for _, n := range o.Needs {
			if n.LegacyLotPrice != 0 {
				return 0, false
			}
		}
		return residentOrderReward(o.Needs, o.PremiumPercent, o.BonusCoins)
	}
	if o.BonusCoins%100 != 0 {
		return 0, false
	}
	legacy := make([]ResidentOrderNeed, len(o.Needs))
	slots := 0
	for i, n := range o.Needs {
		if !n.Item.valid() || n.LegacyLotPrice <= 0 || n.Quantity <= 0 || n.Quantity%s.ItemYield(n.Item) != 0 {
			return 0, false
		}
		p, err := s.residentUnitPrice(n.Item, n.LegacyLotPrice)
		if err != nil || p != n.UnitPrice {
			return 0, false
		}
		slots += recipeSlotCount(s, n.Item, n.Quantity)
		if slots > BagSlots {
			return 0, false
		}
		legacy[i] = ResidentOrderNeed{Item: n.Item, Quantity: n.Quantity / s.ItemYield(n.Item), UnitPrice: n.LegacyLotPrice}
	}
	reward, ok := residentOrderReward(legacy, o.PremiumPercent, o.BonusCoins/100)
	if !ok {
		return 0, false
	}
	scaled, err := s.ScaleCoinChecked(reward)
	return scaled, err == nil
}

func (s *State) scaleResidentOffer(legacy ResidentOrderOffer) (ResidentOrderOffer, error) {
	if !s.UnitEconomyActive() {
		return ResidentOrderOffer{}, ErrEconomyInvalid
	}
	oldReward, ok := residentOrderRewardFor(nil, legacy)
	if !ok || oldReward != legacy.RewardCoins || !validResidentRewardItem(legacy.RewardItem) {
		return ResidentOrderOffer{}, ErrEconomyInvalid
	}
	o := residentOrderCopyOffer(legacy)
	var err error
	for i, n := range o.Needs {
		a, err := s.ScaleAmountChecked(ItemAmount{n.Item, n.Quantity})
		if err != nil {
			return ResidentOrderOffer{}, err
		}
		p, err := s.residentUnitPrice(n.Item, n.UnitPrice)
		if err != nil {
			return ResidentOrderOffer{}, err
		}
		o.Needs[i].Quantity, o.Needs[i].UnitPrice, o.Needs[i].LegacyLotPrice = a.Quantity, p, n.UnitPrice
	}
	if o.RewardItem != nil {
		a, err := s.ScaleAmountChecked(ItemAmount(*o.RewardItem))
		if err != nil {
			return ResidentOrderOffer{}, err
		}
		line := LocalOrderLine(a)
		o.RewardItem = &line
	}
	o.BonusCoins, err = s.ScaleCoinChecked(o.BonusCoins)
	if err != nil {
		return ResidentOrderOffer{}, err
	}
	o.RewardCoins, err = s.ScaleCoinChecked(o.RewardCoins)
	if err != nil {
		return ResidentOrderOffer{}, err
	}
	if reward, ok := residentOrderRewardFor(s, o); !ok || reward != o.RewardCoins || !validResidentRewardItemFor(s, o.RewardItem) {
		return ResidentOrderOffer{}, ErrEconomyInvalid
	}
	return o, nil
}

func (s *State) migrateUnitRecipeQueue(q *ProcessingQueue) (*ProcessingQueue, error) {
	if q == nil {
		return nil, nil
	}
	if !q.Valid() {
		return nil, ErrProcessingRecipe
	}
	next := cloneProcessingQueue(q)
	next.UnitEconomy = true
	for i := range next.Jobs {
		j := &next.Jobs[i]
		for _, lines := range [][]ItemAmount{j.Inputs, j.Outputs} {
			for k, a := range lines {
				scaled, err := s.ScaleAmountChecked(a)
				if err != nil {
					return nil, err
				}
				lines[k] = scaled
			}
		}
	}
	if !next.Valid(s) {
		return nil, ErrProcessingRecipe
	}
	return &next, nil
}

// MigrateUnitEconomyRecipesAndOrders runs once after the V12 marker on a
// detached old candidate. All changes are staged before assignment. Old
// job IDs/escrow ownership/ready minutes and offer IDs, paid/pinned flags are
// retained; no new transaction, payout, production or claim is performed.
func (s *State) MigrateUnitEconomyRecipesAndOrders() error {
	if s == nil || !s.UnitEconomyActive() || s.Economy == nil {
		return ErrEconomyInvalid
	}
	queues := make(map[int]*ProcessingQueue)
	for i, o := range s.Objects {
		if o.Processing == nil {
			continue
		}
		q, err := s.migrateUnitRecipeQueue(o.Processing)
		if err != nil {
			return fmt.Errorf("processing station %d: %w", i, err)
		}
		queues[i] = q
	}
	kitchen, err := s.migrateUnitRecipeQueue(s.Economy.Kitchen)
	if err != nil {
		return err
	}
	if kitchen != nil && !validKitchenQueue(kitchen, s) {
		return ErrProcessingRecipe
	}
	var book *ResidentOrderBook
	if p := s.Economy.ResidentOrders; p != nil {
		if err = p.Book.Validate(careDay(s.Minutes)); err != nil {
			return err
		}
		next := p.Book
		next.UnitEconomy = next.Initialized
		next.Offers = p.Book.View()
		for i, o := range next.Offers {
			next.Offers[i], err = s.scaleResidentOffer(o)
			if err != nil {
				return err
			}
		}
		if err = next.Validate(careDay(s.Minutes), s); err != nil {
			return err
		}
		book = &next
	}
	garden, err := s.migrateUnitGarden(s.CommunityGarden)
	if err != nil {
		return err
	}
	for i, q := range queues {
		s.Objects[i].Processing = q
	}
	s.Economy.Kitchen = kitchen
	if book != nil {
		s.Economy.ResidentOrders.Book = *book
	}
	s.CommunityGarden = garden
	return nil
}
