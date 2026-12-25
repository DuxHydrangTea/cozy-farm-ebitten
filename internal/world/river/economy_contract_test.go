package river

import (
	"errors"
	"maps"
	"testing"
)

func TestEconomyCatalogPersistentIDs(t *testing.T) {
	if RationItem != 64 || EggItem != 65 || MilkItem != 66 || FlourItem != 67 || CheeseItem != 68 || LegacyItem != 69 || StoneItem != 70 || OreItem != 71 {
		t.Fatal("durable ID changed")
	}
	for i := FarmItem(-1); i <= FarmItemCount; i++ {
		c, ok := FarmItemInfo(i)
		if ok != i.Valid() {
			t.Fatalf("%d validity mismatch", i)
		}
		if ok && (c.ID != i || c.Name != i.Name() || c.IconKey == "" || c.BasePrice != i.Price() || c.Sellable != (i.Price() > 0)) {
			t.Fatalf("%d inconsistent catalog: %+v", i, c)
		}
	}
	a, _ := FarmItemInfo(ProduceItem(CropApple))
	b, _ := FarmItemInfo(ProduceItem(CropPurpleBerry))
	if !a.Orchard || !b.Berry {
		t.Fatal("crop tags")
	}
	for _, id := range []FarmItem{StoneItem, OreItem} {
		if id.Price() != 0 {
			t.Fatal("unreleased material must not appear as sellable")
		}
	}
}
func TestEconomyTransactionFreesSlotsAndCommitsAtomically(t *testing.T) {
	s := New()
	s.Economy.Bag = map[FarmItem]int{EggItem: 1, MilkItem: 1, StoneItem: 34 * StackLimit}
	before := maps.Clone(s.Economy.Bag)
	tx := EconomyTransaction{Inputs: []ItemAmount{{EggItem, 1}, {MilkItem, 1}}, Outputs: []ItemAmount{{FlourItem, 1}, {CheeseItem, 1}}, CoinDelta: 7, WoodDelta: -2, EventKind: EventItemProcessed, SourceID: "station:1/job:1"}
	ticket, err := s.PreviewEconomyTransaction(tx)
	if err != nil {
		t.Fatal(err)
	}
	q := ticket.Quote()
	if q.SlotsBefore != 36 || q.SlotsAfter != 36 || q.CoinsAfter != 107 || q.WoodAfter != 10 || !maps.Equal(before, s.Economy.Bag) || s.Coins != 100 {
		t.Fatalf("preview mutated state: %+v", q)
	}
	// Caller and UI quote copies cannot mutate the sealed intent.
	tx.Inputs[0].Quantity = 99
	q.Transaction.Outputs[0].Quantity = 99
	alias := *ticket
	event, err := s.CommitEconomyTransaction(ticket)
	if err != nil || event.Sequence != 1 || event.Minute != 360 || s.BagQty(FlourItem) != 1 || s.BagQty(CheeseItem) != 1 || s.BagQty(EggItem) != 0 || s.Coins != 107 || s.Wood != 10 {
		t.Fatalf("commit: %+v, %v", event, err)
	}
	if _, err = s.CommitEconomyTransaction(&alias); !errors.Is(err, ErrEconomyStale) || s.Economy.TransactionSeq != 1 {
		t.Fatal("duplicate ticket")
	}
}
func TestEconomyTransactionValidationAndRollback(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*State, *EconomyTransaction)
		want   error
	}{
		{"missing second input", func(s *State, x *EconomyTransaction) { x.Inputs = append(x.Inputs, ItemAmount{MilkItem, 1}) }, ErrEconomyInput},
		{"duplicate input insufficient", func(s *State, x *EconomyTransaction) { x.Inputs = append(x.Inputs, ItemAmount{EggItem, 1}) }, ErrEconomyInput},
		{"invalid gap", func(s *State, x *EconomyTransaction) { x.Outputs = []ItemAmount{{31, 1}} }, ErrEconomyInvalid},
		{"negative quantity", func(s *State, x *EconomyTransaction) { x.Inputs[0].Quantity = -1 }, ErrEconomyInvalid},
		{"huge qty", func(s *State, x *EconomyTransaction) { x.Outputs[0].Quantity = int(^uint(0) >> 1) }, ErrEconomyInvalid},
		{"full bag", func(s *State, x *EconomyTransaction) {
			s.Economy.Bag = map[FarmItem]int{EggItem: 2, StoneItem: 35 * StackLimit}
		}, ErrEconomyCapacity},
		{"coin overflow", func(s *State, x *EconomyTransaction) { s.Coins = int(^uint(0) >> 1); x.CoinDelta = 1 }, ErrEconomyFunds},
		{"wood underflow", func(s *State, x *EconomyTransaction) { x.WoodDelta = -13 }, ErrEconomyFunds},
		{"MinInt delta", func(s *State, x *EconomyTransaction) { x.CoinDelta = -int(^uint(0)>>1) - 1 }, ErrEconomyFunds},
		{"seq overflow", func(s *State, x *EconomyTransaction) { s.Economy.TransactionSeq = ^uint64(0) }, ErrEconomyInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := New()
			s.Economy.Bag = map[FarmItem]int{EggItem: 1}
			x := EconomyTransaction{Inputs: []ItemAmount{{EggItem, 1}}, Outputs: []ItemAmount{{CheeseItem, 1}}, EventKind: EventTransaction, SourceID: "test"}
			c.mutate(s, &x)
			bag, coin, wood, seq := maps.Clone(s.Economy.Bag), s.Coins, s.Wood, s.Economy.TransactionSeq
			if _, err := s.PreviewEconomyTransaction(x); !errors.Is(err, c.want) {
				t.Fatalf("got %v want %v", err, c.want)
			}
			if !maps.Equal(bag, s.Economy.Bag) || coin != s.Coins || wood != s.Wood || seq != s.Economy.TransactionSeq {
				t.Fatal("failed preview mutated")
			}
		})
	}
}
func TestEconomyTicketStaleCancelOtherStateAndSameItem(t *testing.T) {
	s := New()
	s.Economy.Bag = map[FarmItem]int{EggItem: 1, StoneItem: 35 * StackLimit}
	tx := EconomyTransaction{Inputs: []ItemAmount{{EggItem, 1}}, Outputs: []ItemAmount{{EggItem, 1}}, EventKind: EventTransaction, SourceID: "same"}
	first, _ := s.PreviewEconomyTransaction(tx)
	second, _ := s.PreviewEconomyTransaction(tx)
	other := New()
	if _, err := other.CommitEconomyTransaction(first); !errors.Is(err, ErrEconomyStale) {
		t.Fatal("foreign state")
	}
	if _, err := s.CommitEconomyTransaction(first); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CommitEconomyTransaction(second); !errors.Is(err, ErrEconomyStale) {
		t.Fatal("sequence prevents stale identical transaction")
	}
	third, _ := s.PreviewEconomyTransaction(tx)
	third.Cancel()
	if _, err := s.CommitEconomyTransaction(third); !errors.Is(err, ErrEconomyStale) {
		t.Fatal("cancel")
	}
	fourth, _ := s.PreviewEconomyTransaction(tx)
	s.Wood++
	if _, err := s.CommitEconomyTransaction(fourth); !errors.Is(err, ErrEconomyStale) {
		t.Fatal("changed wood")
	}
	fifth, _ := s.PreviewEconomyTransaction(tx)
	s.Economy.Bag[EggItem]++
	if _, err := s.CommitEconomyTransaction(fifth); !errors.Is(err, ErrEconomyStale) {
		t.Fatal("changed bag")
	}
	if s.Economy.TransactionSeq != 1 {
		t.Fatal("failed commits produced event")
	}
}
func TestEconomyClockBoundary(t *testing.T) {
	s := New()
	for _, c := range []struct{ m, d int }{{359, -1}, {360, 0}, {1799, 0}, {1800, 1}} {
		s.Minutes = c.m
		if clock := s.EconomyClock(); clock.Minute != c.m || clock.DawnDay != c.d {
			t.Fatal(clock)
		}
	}
}

func TestWorkshopRecipeDefinitionKeepsExistingRatios(t *testing.T) {
	seen := map[string]bool{}
	for index := 0; index < FarmRecipeCount; index++ {
		a, _ := FarmRecipeAt(index)
		b, ok := WorkshopRecipeDefinition(index)
		if !ok || b.ID == "" || seen[b.ID] || b.DurationMinutes != 0 || b.MaxBatch != MaxFarmBatchSize || b.Inputs[0] != (ItemAmount{a.Input, a.InputUnits}) || b.Outputs[0] != (ItemAmount{a.Output, a.OutputUnits}) {
			t.Fatal(index, a, b)
		}
		seen[b.ID] = true
		b.Inputs[0].Quantity = 999
		c, _ := WorkshopRecipeDefinition(index)
		if c.Inputs[0].Quantity != a.InputUnits {
			t.Fatal("catalog aliased")
		}
	}
}
