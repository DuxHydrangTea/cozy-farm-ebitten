package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
)

func unitPenCapacity(s *r.State, k r.Kind) int {
	item := r.MilkItem
	if k == r.Coop {
		item = r.EggItem
	}
	return 3 * s.ItemYield(item)
}

func unitCropDetail(s *r.State, c r.Crop) string {
	item := r.ProduceItem(c)
	if !s.UnitEconomyActive() {
		return fmt.Sprintf("Đang có %d hạt   ·   Bán %d xu / quả", s.BagQty(r.SeedItem(c)), s.ItemPrice(item))
	}
	return fmt.Sprintf("Có %d hạt · Thu %d/lứa · %d xu/đv", s.BagQty(r.SeedItem(c)), s.ItemYield(item), s.ItemPrice(item))
}
