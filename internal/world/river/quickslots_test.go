package river

import "testing"

func TestQuickSlotsAssignMoveRemovePreserveInventory(t *testing.T) {
	s := State{Wood: 12, Coins: 100}
	s.Stock[Fence], s.Stock[Lamp] = 3, 2
	stockBefore := s.Stock
	fence, lamp := QuickConstruction(Fence), QuickConstruction(Lamp)
	var slots QuickSlots
	check := func(ok bool, want QuickSlots) {
		t.Helper()
		if !ok || slots != want {
			t.Fatalf("change = %t, slots = %v; want %v", ok, slots, want)
		}
	}
	check(slots.Assign(&s, 0, fence), QuickSlots{fence})
	check(slots.Assign(&s, 1, QuickMaterials), QuickSlots{fence, QuickMaterials})
	check(slots.Assign(&s, 2, lamp), QuickSlots{fence, QuickMaterials, lamp})

	// The same item dragged from the grid moves its single binding and
	// replaces the destination (unlike dragging between hotbar slots).
	check(slots.Assign(&s, 2, fence), QuickSlots{QuickEmpty, QuickMaterials, fence})
	check(slots.Move(1, 2), QuickSlots{QuickEmpty, fence, QuickMaterials})
	check(slots.Move(1, 0), QuickSlots{fence, QuickEmpty, QuickMaterials})
	check(slots.Remove(2), QuickSlots{fence})
	if s.Wood != 12 || s.Coins != 100 || s.Stock != stockBefore {
		t.Fatal("editing shortcuts changed real inventory")
	}
}

func TestQuickSlotsIgnoreInvalidAndEmptyDrops(t *testing.T) {
	s := State{Wood: 0}
	s.Stock[Fence], s.Stock[Oak], s.Stock[House] = 1, 2, 3
	fence := QuickConstruction(Fence)
	slots := QuickSlots{fence}
	invalid := QuickItemID(0xffff)

	actions := []struct {
		name string
		do   func() bool
	}{
		{"same item", func() bool { return slots.Assign(&s, 0, fence) }},
		{"no material stock", func() bool { return slots.Assign(&s, 0, QuickMaterials) }},
		{"no lamp stock", func() bool { return slots.Assign(&s, 0, QuickConstruction(Lamp)) }},
		{"natural stock", func() bool { return slots.Assign(&s, 0, QuickConstruction(Oak)) }},
		{"permanent building", func() bool { return slots.Assign(&s, 0, QuickConstruction(House)) }},
		{"invalid ID", func() bool { return slots.Assign(&s, 0, invalid) }},
		{"negative slot", func() bool { return slots.Assign(&s, -1, fence) }},
		{"oversized slot", func() bool { return slots.Assign(&s, 3, fence) }},
		{"missing farm", func() bool { return slots.Assign(nil, 0, fence) }},
		{"same slot", func() bool { return slots.Move(0, 0) }},
		{"empty source", func() bool { return slots.Move(1, 0) }},
		{"bad move source", func() bool { return slots.Move(-1, 0) }},
		{"bad move destination", func() bool { return slots.Move(0, 3) }},
		{"remove empty", func() bool { return slots.Remove(1) }},
		{"remove missing", func() bool { return slots.Remove(3) }},
	}
	for _, tt := range actions {
		t.Run(tt.name, func(t *testing.T) {
			if tt.do() || slots != (QuickSlots{fence}) {
				t.Fatalf("canceled drop mutated shortcuts: %v", slots)
			}
		})
	}

	var missing *QuickSlots
	if missing.Assign(&s, 0, fence) || missing.Move(0, 1) || missing.Remove(0) {
		t.Fatal("nil hotbar accepted a change")
	}
}

func TestQuickSlotQuantityReadsLiveState(t *testing.T) {
	s := State{Wood: 8}
	s.Stock[Fence] = 1
	fence := QuickConstruction(Fence)
	var slots QuickSlots
	slots.Assign(&s, 0, fence)
	slots.Assign(&s, 1, QuickMaterials)
	if fence.Quantity(&s) != 1 || QuickMaterials.Quantity(&s) != 8 {
		t.Fatal("initial shortcut counts do not match the farm")
	}

	s.Stock[Fence] = 0
	s.Wood = 2
	if slots[0] != fence || slots[0].Quantity(&s) != 0 || slots[1].Quantity(&s) != 2 ||
		slots.Assign(&s, 2, fence) || !slots.Move(0, 2) {
		t.Fatal("existing binding or visible count failed on depletion")
	}
	s.Stock[Fence] += 3
	if slots[2].Quantity(&s) != 3 {
		t.Fatal("replenishing stock did not update the same binding")
	}

	s.Wood, s.Stock[Fence] = -1, -2
	if fence.Quantity(&s) != 0 || QuickMaterials.Quantity(&s) != 0 ||
		fence.Quantity(nil) != 0 || QuickEmpty.Quantity(&s) != 0 {
		t.Fatal("invalid stock was exposed")
	}
}

func TestQuickConstructionCanonicalIDs(t *testing.T) {
	seen := make(map[QuickItemID]bool)
	for _, kind := range Buildable {
		id := QuickConstruction(kind)
		decoded, ok := id.Construction()
		if !ok || decoded != kind || id <= QuickMaterials || seen[id] {
			t.Fatalf("kind %v has ambiguous or invalid ID %v", kind, id)
		}
		seen[id] = true
	}
	for _, kind := range []Kind{-1, House, Shed, Well, Path, Oak, Weed, Count, 65536 + Fence} {
		if id := QuickConstruction(kind); id != QuickEmpty {
			t.Fatalf("non-buildable kind %v produced ID %v", kind, id)
		}
	}
	for _, id := range []QuickItemID{QuickEmpty, QuickMaterials, quickConstructionBase + QuickItemID(Weed), 0xffff} {
		if _, ok := id.Construction(); ok {
			t.Fatalf("invalid ID %v was decoded as construction", id)
		}
	}
}
