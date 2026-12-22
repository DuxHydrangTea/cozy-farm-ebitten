package desktop

import (
	"fmt"
	"slices"

	r "cozyfarm.local/golang/internal/world/river"
)

func (g *riverGame) prepareRiverCropMapQA() error {
	s := g.s
	s.Minutes, s.Phase, s.Remaining = 12*60, 0, 90
	ids := make([]int, 0, len(s.Fields))
	for id, f := range s.Fields {
		if !f.Bare && !f.Planted {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	if len(ids) != 12 {
		return fmt.Errorf("river-debug: expected 12 starter tillable plots, got %d", len(ids))
	}
	s.Player = r.At(55, 90).Center()
	if !s.Fits(s.Player) {
		return fmt.Errorf("river-debug: map crop fixture player does not fit")
	}
	g.follow.reset(s.Player)
	for i, id := range ids[:9] {
		f := s.Fields[id]
		f.Planted = true
		switch i / 3 {
		case 0:
			f.Crop, f.Growth, f.Moist = r.CropWheat, 1, 12
		case 1:
			f.Crop, f.Growth, f.Moist = r.CropApple, .8, 39
		default:
			f.Crop, f.Growth, f.Moist = r.CropTomato, .43, 68
		}
		s.Fields[id] = f
	}
	g.showRiverMap()
	counts := [4]int{}
	for _, f := range s.Fields {
		counts[riverMapCropState(f)]++
	}
	if counts != [4]int{3, 3, 3, 3} || s.Minutes != 12*60 || !g.mapOpen {
		return fmt.Errorf("river-debug: expected three of each crop state on the paused map: %v", counts)
	}
	return nil
}
