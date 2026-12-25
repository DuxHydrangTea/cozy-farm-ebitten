package river

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestTownMarketClockNormalDense(t *testing.T) {
	a := New()
	a.Minutes = 6*Day + 540
	a.Economy.Bag[ProduceItem(CropWheat)] = 30
	a.Economy.Bag[EggItem] = 10
	a.Player = FarmTownGate().Center()
	if !a.TryTravel() {
		t.Fatal("travel")
	}
	act := func(s *State, x MarketRequest) {
		t.Helper()
		q, err := s.PreviewTownMarket(x)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = s.CommitTownMarket(q); err != nil {
			t.Fatal(err)
		}
	}
	a.Player = At(31, 12).Center()
	if !a.EnterTownMarket(MarketStallMode) {
		t.Fatal("stall")
	}
	act(a, MarketRequest{Action: MarketDepositGoods, Item: ProduceItem(CropWheat), Quantity: 10, Percent: 90})
	act(a, MarketRequest{Action: MarketOpenStall})
	a.Player = At(12, 13).Center()
	if !a.EnterTownMarket(MarketFairMode) {
		t.Fatal("fair")
	}
	act(a, MarketRequest{Action: MarketReserveEntry, Item: EggItem})
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var b State
	if err = json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	// Force dense path using extra bare fields, no economic change.
	for i := 0; i < 80; i++ {
		b.Fields[At(55+i/10, 85+i%10).ID()] = Plot{Bare: true}
	}
	// Existing non-bare plots retained; only market data compared.
	a.Advance(480 + 13*60)
	b.Advance(480 + 13*60)
	if !reflect.DeepEqual(a.PlayerMarketView(), b.PlayerMarketView()) || !reflect.DeepEqual(a.FairMarketView(), b.FairMarketView()) || !reflect.DeepEqual(a.DrainMarketClockEvents(), b.DrainMarketClockEvents()) {
		t.Fatal("normal and dense clock disagree")
	}
	if a.BagQty(EggItem) != 10 || b.BagQty(EggItem) != 10 {
		t.Fatal("fair return absent")
	}
}
func TestTownMarketRejectsOutOfReachAndViewAlias(t *testing.T) {
	s := New()
	s.Minutes = 540
	s.Economy.Bag[EggItem] = 3
	if s.EnterTownMarket(MarketStallMode) {
		t.Fatal("opened on farm")
	}
	s.Player = FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("travel")
	}
	s.Player = At(31, 12).Center()
	if !s.EnterTownMarket(MarketStallMode) {
		t.Fatal("stall")
	}
	req := MarketRequest{Action: MarketDepositGoods, Item: EggItem, Quantity: 2, Percent: 110}
	q, err := s.PreviewTownMarket(req)
	if err != nil {
		t.Fatal(err)
	}
	s.Player = TownExit().Center()
	if _, _, err = s.CommitTownMarket(q); err == nil || s.BagQty(EggItem) != 3 || s.Economy.TransactionSeq != 0 {
		t.Fatal("out of reach spent")
	}
	s.Player = At(31, 12).Center()
	q, err = s.PreviewTownMarket(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.CommitTownMarket(q); err != nil {
		t.Fatal(err)
	}
	v := s.PlayerMarketView()
	v.Slots[0].Quantity = 99
	if s.PlayerMarketView().Slots[0].Quantity != 2 {
		t.Fatal("view aliases state")
	}
}
