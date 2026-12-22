package river

import "testing"

func TestRiverBagFullTargetsKeepWeedAndRipeCropUntilTheirStackHasRoom(t *testing.T) {
	for _, tc := range []struct {
		name   string
		tool   Tool
		item   FarmItem
		target func(*State) Cell
	}{
		{"crop", Reap, ProduceItem(CropWheat), func(s *State) Cell {
			p := At(59, 94)
			s.Fields[p.ID()] = Plot{Crop: CropWheat, Planted: true, Growth: 1}
			return p
		}},
		{"weed", Clear, RationItem, func(s *State) Cell {
			for _, o := range s.Objects {
				if o.Kind == Weed {
					return o.Foot
				}
			}
			return At(-1, -1)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New()
			p := tc.target(s)
			if !p.Valid() {
				t.Fatal("missing target fixture")
			}
			d := At(0, 1)
			s.Economy.Bag = map[FarmItem]int{EggItem: (BagSlots - 1) * StackLimit, tc.item: StackLimit}
			oldPlot := s.Fields[p.ID()]
			i, wood, harvest := s.Index(p), s.Wood, s.Harvest
			if s.CanCarry(tc.item, 1) || s.Targets(tc.tool, p, d, 0)[0].Status != BagFull ||
				s.Use(tc.tool, p, d, 0) != 0 || s.Fields[p.ID()] != oldPlot || s.Index(p) != i ||
				s.Wood != wood || s.Harvest != harvest || s.BagQty(tc.item) != StackLimit {
				t.Fatal("capacity-blocked action changed a crop, weed, bag, wood or harvest")
			}
			s.Economy.Bag[tc.item]--
			if usedSlots(s.Economy.Bag) != BagSlots || !s.CanCarry(tc.item, 1) ||
				s.Targets(tc.tool, p, d, 0)[0].Status != Ready || s.Use(tc.tool, p, d, 0) != 1 ||
				s.BagQty(tc.item) != StackLimit {
				t.Fatal("free room in the matching stack must permit the action")
			}
			if tc.tool == Reap && (s.Fields[p.ID()].Planted || s.Harvest != harvest+1) ||
				tc.tool == Clear && (s.Index(p) >= 0 || s.Wood != wood+2) {
				t.Fatal("allowed action did not resolve exactly once")
			}
		})
	}
}
