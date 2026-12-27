package river

import (
	"math"
	"testing"
)

func TestUnitEconomyCatalogExactValue(t *testing.T) {
	s := &State{Version: UnitEconomySaveVersion, UnitEconomy: true}
	legacy := &State{Version: LivestockSaveVersion}
	want := [cropCount]int{100, 50, 20, 20, 80, 10, 20, 20, 30, 60, 20, 20, 20, 10, 100, 30, 50, 60, 20, 30, 20, 60, 80, 30, 100, 30, 30, 80}
	for c := Crop(0); c < cropCount; c++ {
		i := ProduceItem(c)
		if s.ItemYield(i) != want[c] || s.ItemPrice(i)*want[c] != 100*i.Price() || s.ItemStackLimit(i) != StackLimit*want[c] {
			t.Fatalf("crop %s: factor %d price %d stack %d; expected %d", c.Name(), s.ItemYield(i), s.ItemPrice(i), s.ItemStackLimit(i), want[c])
		}
		if legacy.ItemYield(i) != 1 || legacy.ItemPrice(i) != i.Price() || legacy.ItemStackLimit(i) != StackLimit {
			t.Fatal("legacy changed", c)
		}
		if s.SeedUnitPrice(c) != 100*SeedPrice(c) || s.ItemYield(SeedItem(c)) != 1 || s.ItemStackLimit(SeedItem(c)) != StackLimit {
			t.Fatal("seed scale", c)
		}
	}
	for _, v := range []struct {
		item  FarmItem
		yield int
	}{{EggItem, 10}, {MilkItem, 20}, {HoneyItem, 10}, {RationItem, 1}, {LegacyItem, 1}, {StoneItem, 1}, {OreItem, 1}, {FlourItem, 1}, {CheeseItem, 1}, {CommonFishItem, 1}, {BreadItem, 1}} {
		if s.ItemYield(v.item) != v.yield || s.ItemPrice(v.item)*v.yield != 100*v.item.Price() || s.ItemStackLimit(v.item) != StackLimit*v.yield {
			t.Fatal(v)
		}
	}
}
func TestUnitEconomyCheckedBounds(t *testing.T) {
	s := &State{Version: UnitEconomySaveVersion, UnitEconomy: true}
	if n, e := s.ScaleCoinChecked(math.MaxInt32 / 100); e != nil || n != math.MaxInt32/100*100 {
		t.Fatal(n, e)
	}
	if _, e := s.ScaleCoinChecked(math.MaxInt32/100 + 1); e == nil {
		t.Fatal("coin overflow")
	}
	if _, e := s.ScaleCoinChecked(math.MinInt32/100 - 1); e == nil {
		t.Fatal("negative overflow")
	}
	if _, e := s.ScaleAmountChecked(ItemAmount{Item: ProduceItem(CropWheat), Quantity: math.MaxInt32/100 + 1}); e == nil {
		t.Fatal("quantity overflow")
	}
	if a, e := s.ScaleAmountChecked(ItemAmount{Item: ProduceItem(CropWheat), Quantity: 100}); e != nil || a.Quantity != 10000 {
		t.Fatal(a, e)
	}
	if _, e := s.ItemValueChecked(EggItem, math.MaxInt32); e == nil {
		t.Fatal("price overflow")
	}
	if n, e := s.ItemValueChecked(EggItem, 10); e != nil || n != 500 {
		t.Fatal(n, e)
	}
	if s.UnitEconomyActive() && (&State{Version: 12}).UnitEconomyActive() {
		t.Fatal("missing marker active")
	}
}
