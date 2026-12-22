package river

import "testing"

func TestFarmBagSpaceDistinguishesOccupiedStacksAndSameKindRoom(t *testing.T) {
	s := New()
	s.Economy.Bag = map[FarmItem]int{EggItem: StackLimit}
	for i := FarmItem(0); i < FarmItemCount && len(s.Economy.Bag) < BagSlots; i++ {
		if i.valid() && i != EggItem && i != MilkItem {
			s.Economy.Bag[i] = 1
		}
	}
	if a := s.BagSpace(EggItem); a.UsedSlots != BagSlots || a.ItemRoom != 0 || s.CanCarry(EggItem, 1) {
		t.Fatal("36 full slots should not accept a 100th egg", a)
	}
	if !s.Ship(EggItem, 5) {
		t.Fatal("couldn't reproduce a partial stack with reserved shipment")
	}
	if a := s.BagSpace(EggItem); a.UsedSlots != BagSlots || a.ItemRoom != 5 || s.ShipQty(EggItem) != 5 || !s.CanCarry(EggItem, 5) || s.CanCarry(EggItem, 6) {
		t.Fatal("already occupied egg stack must advertise its exact remaining five", a)
	}
	if a := s.BagSpace(MilkItem); a.UsedSlots != BagSlots || a.ItemRoom != 0 || s.CanCarry(MilkItem, 1) {
		t.Fatal("another product must not borrow room in the egg stack", a)
	}
	if !s.Ship(EggItem, 94) {
		t.Fatal("couldn't free the exact whole stack")
	}
	if a := s.BagSpace(MilkItem); a.UsedSlots != BagSlots-1 || a.ItemRoom != StackLimit || s.ShipQty(EggItem) != StackLimit {
		t.Fatal("all pending eggs shouldn't count against current bag", a)
	}
	if !s.WithdrawShip(EggItem, StackLimit) || s.BagSpace(EggItem).ItemRoom != 0 || s.BagSpace(EggItem).UsedSlots != BagSlots {
		t.Fatal("withdrawing truly restored the full stack")
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestFarmBagSpaceMatchesExactCanCarryAtStackBoundaries(t *testing.T) {
	for _, n := range []int{0, 1, 98, 99, 100, 197, 198, 199} {
		s := New()
		s.Economy.Bag[EggItem] = n
		for i := FarmItem(0); i < FarmItemCount && usedSlots(s.Economy.Bag) < BagSlots-1; i++ {
			if i.valid() && i != EggItem && i != MilkItem && s.BagQty(i) == 0 {
				s.Economy.Bag[i] = 1
			}
		}
		for _, item := range []FarmItem{EggItem, MilkItem, SeedItem(CropWheat)} {
			a := s.BagSpace(item)
			if a.UsedSlots != usedSlots(s.Economy.Bag) || !s.CanCarry(item, a.ItemRoom) || s.CanCarry(item, a.ItemRoom+1) {
				t.Fatalf("count %d item %v: %v diverges from actual stack acceptance", n, item, a)
			}
		}
	}
	if a := (&State{}).BagSpace(EggItem); a != (FarmBagSpace{}) {
		t.Fatal("unknown bag should not invent free space", a)
	}
}
