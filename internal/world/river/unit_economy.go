package river

import (
	"errors"
	"math"
)

// UnitEconomySaveVersion protects quantities and currency from prior readers.
const UnitEconomySaveVersion = 12
const UnitEconomyCoinMultiplier = 100

var ErrUnitEconomyOverflow = errors.New("unit economy value outside portable bounds")
var ErrUnitEconomyMigration = errors.New("unit economy migration unavailable or invalid")

// Stable crop IDs are indexed by crop enum, not translated names.
var cropUnitYield = [cropCount]int{
	CropWheat: 100, CropTomato: 50, CropCarrot: 20, CropEggplant: 20,
	CropCorn: 80, CropPumpkin: 10, CropWhiteCarrot: 20, CropCabbage: 20,
	CropCucumber: 30, CropChili: 60, CropRedPepper: 20, CropYellowPepper: 20,
	CropGreenPepper: 20, CropWatermelon: 10, CropSunflower: 100, CropGarlic: 30,
	CropPotato: 50, CropStrawberry: 60, CropBeetroot: 20, CropBrownOnion: 30,
	CropLeek: 20, CropGrape: 60, CropPurpleBerry: 80, CropApple: 30, CropCherry: 100,
	CropPeach: 30, CropPear: 30, CropRedBerry: 80,
}

func (s *State) UnitEconomyActive() bool {
	return s != nil && s.UnitEconomy && s.Version == UnitEconomySaveVersion
}

func (s *State) ItemYield(item FarmItem) int {
	if !s.UnitEconomyActive() {
		return 1
	}
	if item >= produceBase && item < produceBase+FarmItem(cropCount) {
		return cropUnitYield[item-produceBase]
	}
	switch item {
	case EggItem:
		return 10
	case MilkItem:
		return 20
	case HoneyItem:
		return 10
	}
	return 1
}

// CoinScale accepts authored base-denomination constants only. For persisted
// or computed quantities, use ScaleCoinChecked and handle an explicit error.
func (s *State) CoinScale(base int) int {
	n, err := s.ScaleCoinChecked(base)
	if err != nil {
		panic(err)
	}
	return n
}
func (s *State) ScaleCoinChecked(base int) (int, error) {
	if !s.UnitEconomyActive() {
		return base, nil
	}
	if int64(base) > math.MaxInt32/UnitEconomyCoinMultiplier || int64(base) < math.MinInt32/UnitEconomyCoinMultiplier {
		return 0, ErrUnitEconomyOverflow
	}
	return base * UnitEconomyCoinMultiplier, nil
}
func (s *State) ItemPrice(item FarmItem) int {
	return s.CoinScale(item.Price()) / s.ItemYield(item)
}
func (s *State) SeedUnitPrice(c Crop) int { return s.CoinScale(SeedPrice(c)) }
func (s *State) ItemStackLimit(item FarmItem) int {
	if !item.valid() {
		return 0
	}
	return StackLimit * s.ItemYield(item)
}
func (s *State) ScaleAmountChecked(a ItemAmount) (ItemAmount, error) {
	if !a.Item.valid() || a.Quantity < 0 {
		return ItemAmount{}, ErrEconomyInvalid
	}
	factor := s.ItemYield(a.Item)
	if s.UnitEconomyActive() && int64(a.Quantity) > math.MaxInt32/int64(factor) {
		return ItemAmount{}, ErrUnitEconomyOverflow
	}
	return ItemAmount{Item: a.Item, Quantity: a.Quantity * factor}, nil
}
func (s *State) AmountUnits(a ItemAmount) ItemAmount {
	n, err := s.ScaleAmountChecked(a)
	if err != nil {
		panic(err)
	}
	return n
}

// Checked sale value for dynamic item quantities; does not scale units twice.
func (s *State) ItemValueChecked(item FarmItem, qty int) (int, error) {
	if !item.valid() || qty < 0 {
		return 0, ErrEconomyInvalid
	}
	price := s.ItemPrice(item)
	if price <= 0 {
		return 0, ErrEconomyInvalid
	}
	limit := math.MaxInt
	if s.UnitEconomyActive() {
		limit = math.MaxInt32
	}
	if qty > limit/price {
		return 0, ErrUnitEconomyOverflow
	}
	return qty * price, nil
}
func (s *State) ValidateUnitEconomy() error {
	if s == nil || s.UnitEconomy != (s.Version == UnitEconomySaveVersion) {
		return ErrUnitEconomyMigration
	}
	if !s.UnitEconomyActive() {
		return nil
	}
	if !s.LivestockLifecycle || s.Realtime == nil || s.RealtimeRules == nil || s.Economy == nil || s.Coins < 0 || int64(s.Coins) > math.MaxInt32 {
		return ErrUnitEconomyMigration
	}
	return nil
}
