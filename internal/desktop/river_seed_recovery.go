package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
)

// Explain recovery only when the player has neither seeds nor enough coins
// for basic wheat. The hint does not grant anything; it points to actions
// the current world state already supports.
func riverSeedRecoveryHint(s *r.State) string {
	if s.Coins >= r.SeedPrice(r.CropWheat) {
		return ""
	}
	for _, c := range r.Crops() {
		if s.BagQty(r.SeedItem(c)) > 0 {
			return ""
		}
	}
	if s.ShipmentValue() > 0 {
		return "Giỏ đã có hàng; nhận xu lúc 06:00 rồi mua hạt."
	}
	for item := r.FarmItem(0); item < r.FarmItemCount; item++ {
		if item.Price() > 0 && s.BagQty(item) > 0 {
			return "Có đồ bán trong túi: dùng Giao hàng, nhận xu lúc 06:00."
		}
	}
	for _, crop := range s.Fields {
		if crop.Planted && crop.Growth >= 1 {
			return "Có cây đã chín: thu hoạch, giao bán rồi dùng xu mua hạt."
		}
	}
	hasAnimals, troughHasFeed := false, false
	for i, o := range s.Objects {
		if !o.Kind.Pen() {
			continue
		}
		if s.PenCollection(i).Stored() > 0 {
			return "Chuồng có sản phẩm: tới cửa bấm E để thu, rồi giao bán."
		}
		if len(o.Herd) > 0 {
			hasAnimals = true
			troughHasFeed = troughHasFeed || o.Feed > 0
		}
	}
	if !hasAnimals {
		// Pre-economy River farms did not necessarily start with pens.
		for _, o := range s.Objects {
			if o.Kind == r.Stall {
				if s.Wood > 0 {
					return "Bấm E ở Quầy hàng, chọn Bán vật liệu để lấy xu mua hạt."
				}
				return "Dọn cây/đá (5), rồi bấm E ở Quầy hàng để bán vật liệu."
			}
		}
		if s.Stock[r.Stall] > 0 {
			return "Dựng Quầy hàng có trong kho, rồi bấm E để bán vật liệu."
		}
		return fmt.Sprintf("Dọn cây/đá (5), chế Quầy hàng (%d vật liệu); giữ 1 vật liệu để bán.", (r.Catalog[r.Stall].Cost+1)/2)
	}
	if troughHasFeed {
		return "Máng có cám: sau 06:00, thu sản phẩm ở chuồng rồi giao bán."
	}
	if s.BagQty(r.RationItem) > 0 {
		return "Tới chuồng, bấm E để nạp cám; thu sản phẩm sau 06:00 rồi giao bán."
	}
	return "Chế biến → Cắt cỏ lấy cám (1 lần/ngày), cho đàn ăn rồi giao sản phẩm."
}
