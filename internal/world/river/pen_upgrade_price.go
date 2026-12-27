package river

// PenActionCost is a read-only quote component. Wood uses the existing farm
// wood ledger; stone uses StoneItem in the bag. All three must be paid together.
type PenActionCost struct {
	Coins, Wood, Stone int
}

// PenAnimalPrice preserves standard starter animal prices. Breed selection
// can later provide its own price/yield without changing enclosure capacity.
func PenAnimalPrice(kind Kind) int {
	switch kind {
	case Coop:
		return 36
	case Barn:
		return 84
	default:
		return 0
	}
}

// PenUpgradePrice is provisional balance tuning for playtest. Each tier adds
// at most four animals. Target gross cash payback INCLUDING buying the four
// animals and purchasing each ration is 28 and 35 producing days respectively.
// Material cost and enclosure construction/underfilled pens add time; this
// estimate assumes daily collection and enough usable tiles/anchors.
func PenUpgradePrice(kind Kind, targetLevel int) (PenActionCost, bool) {
	animalPrice := PenAnimalPrice(kind)
	if animalPrice == 0 || targetLevel < 2 || targetLevel > 3 {
		return PenActionCost{}, false
	}
	price := EggItem.Price()
	wood, stone := 20, 8
	if kind == Barn {
		price = MilkItem.Price()
		wood, stone = 32, 12
	}
	days := 28
	if targetLevel == 3 {
		days = 35
		wood += 12
		stone += 4
	}
	netPerDay := max(0, price-FeedUnitPrice)
	return PenActionCost{Coins: max(0, 4*(days*netPerDay-animalPrice)), Wood: wood, Stone: stone}, true
}

// State-aware purchase projections retain the authored V1–V11 base values
// and scale currency only. The tier formula uses the legacy bundle margin,
// never the V12 single-unit price; materials are unchanged.
func (s *State) PenAnimalPrice(kind Kind) int {
	return s.CoinScale(PenAnimalPrice(kind))
}
func (s *State) PenUpgradePrice(kind Kind, targetLevel int) (PenActionCost, bool) {
	cost, ok := PenUpgradePrice(kind, targetLevel)
	if ok {
		cost.Coins = s.CoinScale(cost.Coins)
	}
	return cost, ok
}
