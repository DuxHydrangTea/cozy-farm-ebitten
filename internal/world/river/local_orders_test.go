package river

import (
	"reflect"
	"testing"
)

func TestLocalOrderStandsWithoutExpiryAndProtectsCatalog(t *testing.T) {
	s := New()
	offer := s.LocalOrder()
	if !offer.Available || offer.Sequence != 0 || offer.Reward != 22 || len(offer.Lines) != 1 ||
		offer.Lines[0] != (LocalOrderLine{ProduceItem(CropWheat), 3}) {
		t.Fatalf("day one offer: %+v", offer)
	}
	if s.CanFulfillLocalOrder(offer.Sequence) || s.FulfillLocalOrder(offer.Sequence) || s.Coins != 100 ||
		s.Economy.LocalOrders != nil {
		t.Fatal("starter paid or persisted an unfulfilled order")
	}
	s.Advance(7 * Day)
	if !reflect.DeepEqual(s.LocalOrder(), offer) {
		t.Fatal("unfulfilled order expired or changed")
	}
	changed := s.LocalOrder()
	changed.Lines[0] = LocalOrderLine{MilkItem, 1}
	if !reflect.DeepEqual(s.LocalOrder(), offer) {
		t.Fatal("caller changed fixed order catalog")
	}
}

func TestLocalOrdersBagOnlyRotateAndPayOnceAtMostPerFarmDay(t *testing.T) {
	s := New()
	wheat := ProduceItem(CropWheat)
	s.Economy.Bag[wheat] = 3
	if !s.Ship(wheat, 1) {
		t.Fatal("shipping fixture")
	}
	first := s.LocalOrder()
	if s.CanFulfillLocalOrder(first.Sequence) || s.FulfillLocalOrder(first.Sequence) ||
		s.BagQty(wheat) != 2 || s.ShipQty(wheat) != 1 || s.Coins != 100 || s.Economy.LocalOrders != nil {
		t.Fatal("waiting shipment was used for order or failed handoff mutated state")
	}
	s.Economy.Bag[wheat]++
	if !s.CanFulfillLocalOrder(first.Sequence) || !s.FulfillLocalOrder(first.Sequence) ||
		s.BagQty(wheat) != 0 || s.ShipQty(wheat) != 1 || s.Coins != 122 ||
		s.Economy.LastPayment != 0 || s.Economy.LatestReceipt != nil {
		t.Fatal("first delivery did not preserve the independent basket")
	}
	s.Economy.Bag[EggItem] = 2
	s.Economy.Bag[MilkItem] = 1
	second := s.LocalOrder()
	if second.Available || second.Sequence != 1 || len(second.Lines) != 2 ||
		s.FulfillLocalOrder(first.Sequence) || s.FulfillLocalOrder(second.Sequence) || s.Coins != 122 {
		t.Fatal("same-day or stale request paid")
	}
	s.Advance(Day - 1)
	if s.LocalOrder().Available || s.Coins != 122 {
		t.Fatal("unlocked before 06:00")
	}
	s.Advance(1)
	receipt := s.Economy.LatestReceipt
	if !s.LocalOrder().Available || s.Coins != 128 || s.ShipQty(wheat) != 0 ||
		receipt == nil || receipt.Total != 6 || s.Economy.LastPayment != 6 {
		t.Fatal("next dawn did not settle basket and unlock the offer")
	}
	delete(s.Economy.Bag, MilkItem)
	if s.FulfillLocalOrder(second.Sequence) || s.BagQty(EggItem) != 2 || s.Coins != 128 {
		t.Fatal("missing second requirement caused partial delivery")
	}
	s.Economy.Bag[MilkItem] = 1
	if !s.FulfillLocalOrder(second.Sequence) || s.BagQty(EggItem) != 0 || s.BagQty(MilkItem) != 0 ||
		s.Coins != 150 || s.Economy.LastPayment != 6 || s.Economy.LatestReceipt != receipt {
		t.Fatal("second payout contaminated shipping or did not consume exact lines")
	}
	s.Advance(Day)
	s.Economy.Bag[FlourItem], s.Economy.Bag[CheeseItem] = 1, 1
	third := s.LocalOrder()
	if !s.FulfillLocalOrder(third.Sequence) || s.Coins != 173 ||
		s.BagQty(FlourItem) != 0 || s.BagQty(CheeseItem) != 0 {
		t.Fatal("processed-goods order did not give exact reward")
	}
	s.Advance(Day)
	if got := s.LocalOrder(); !got.Available || got.Sequence != 3 || !reflect.DeepEqual(got.Lines, first.Lines) {
		t.Fatalf("rotation did not return to wheat with a new sequence: %+v", got)
	}
	if err := s.ValidateEconomy(); err != nil {
		t.Fatal(err)
	}
}

func TestLocalOrderStateValidationAndCoinOverflow(t *testing.T) {
	s := New()
	wheat := ProduceItem(CropWheat)
	s.Economy.Bag[wheat] = 3
	s.Coins = int(^uint(0)>>1) - 21
	if s.FulfillLocalOrder(s.LocalOrder().Sequence) || s.BagQty(wheat) != 3 || s.Economy.LocalOrders != nil {
		t.Fatal("overflowing coin reward succeeded or changed stock")
	}
	for _, p := range []*LocalOrderProgress{
		{Completed: 0, LastFulfilledDay: 0},
		{Completed: 1, LastFulfilledDay: 1},
		{Completed: 1, LastFulfilledDay: -2},
		{Completed: 3, LastFulfilledDay: 0},
	} {
		s.Economy.LocalOrders = p
		if s.ValidateEconomy() == nil || s.LocalOrder().Available || s.FulfillLocalOrder(0) {
			t.Fatalf("bad saved order accepted: %+v", p)
		}
	}
}

func TestLocalOrderCatalogPremium(t *testing.T) {
	for i, spec := range localOrderCatalog {
		base := 0
		for _, line := range spec.lines {
			base += line.Item.Price() * line.Quantity
		}
		if spec.reward-base != 4 {
			t.Fatalf("order %d: reward %d minus shipping %d should be four coins", i, spec.reward, base)
		}
	}
}
