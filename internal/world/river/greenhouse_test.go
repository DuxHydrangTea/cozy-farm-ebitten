package river

import "testing"

func TestRiverGreenhouseConvertsEveryCropWithoutInstantSaleOrCrossSpecies(t *testing.T) {
	for _, c := range Crops() {
		t.Run(c.Name(), func(t *testing.T) {
			s := New()
			green := len(s.Objects)
			s.Objects = append(s.Objects, Object{Kind: Glass, Work: 3})
			in, out := ProduceItem(c), SeedItem(c)
			seedWas, coins, wood, clock := s.BagQty(out), s.Coins, s.Wood, s.Minutes
			if out.Price() != 0 || in.Price() < 2*SeedPrice(c) {
				t.Fatal("seed extraction must not beat immediate crop sale value")
			}
			if p := s.PlanGreenhouseSeed(0, c); p.Status != FarmBatchInvalid || s.ExtractGreenhouseSeed(0, c) {
				t.Fatal("house should not extract seeds")
			}
			s.Economy.Bag[in] = 1
			p := s.PlanGreenhouseSeed(green, c)
			if p.Status != FarmBatchReady || p.Input != in || p.Output != out || p.Need != 1 || p.Give != 2 || s.BagQty(in) != 1 {
				t.Fatalf("bad read-only plan: %+v", p)
			}
			if !s.ExtractGreenhouseSeed(green, c) || s.BagQty(in) != 0 || s.BagQty(out) != seedWas+2 {
				t.Fatal("extraction did not consume one exact crop and create two matching seeds")
			}
			if slot := s.SeedSlot(c); slot != 2 && slot != 6 {
				t.Fatalf("extraction missing matching seed shortcut: %d", slot)
			}
			if s.ExtractGreenhouseSeed(green, c) || s.Ship(out, 1) {
				t.Fatal("seeds generated more seeds or entered the sales queue")
			}
			if s.Coins != coins || s.Wood != wood || s.Minutes != clock || s.Objects[green].Work != 3 || s.Objects[green].Stored != 0 {
				t.Fatal("extraction changed money, materials, time or pending legacy process")
			}
		})
	}
}

func TestRiverGreenhouseUsesExactInputFreedSlotAndKeepsMatureLegacyBatch(t *testing.T) {
	s := New()
	idx := len(s.Objects)
	s.Objects = append(s.Objects, Object{Kind: Glass, Stored: 2})
	in, out := ProduceItem(CropApple), SeedItem(CropApple)
	fill := SeedItem(CropPear)
	b := map[FarmItem]int{fill: (BagSlots - 1) * StackLimit, in: 2}
	s.Economy.Bag = b
	if p := s.PlanGreenhouseSeed(idx, CropApple); p.Status != FarmBatchNoSpace || s.ExtractGreenhouseSeed(idx, CropApple) || b[in] != 2 || b[out] != 0 {
		t.Fatalf("partial input stack can't provide an output slot: %+v", p)
	}
	b[in] = 1
	if p := s.PlanGreenhouseSeed(idx, CropApple); p.Status != FarmBatchReady || p.SlotsAfter != BagSlots || !s.ExtractGreenhouseSeed(idx, CropApple) ||
		b[in] != 0 || b[out] != 2 || s.Objects[idx].Stored != 2 || s.Objects[idx].Work != 0 {
		t.Fatalf("last input should release exactly one slot and preserve legacy output: %+v", p)
	}
	if p := s.PlanGreenhouseSeed(idx, Crop(255)); p.Status != FarmBatchInvalid {
		t.Fatal("invalid crop must not select a fallback species")
	}
}
