package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
)

// Explain recovery only when the player has neither seeds nor enough coins
// for basic wheat. The hint does not grant anything; it points to actions
// the current world state already supports.
func riverSeedRecoveryHint(s *r.State) string {
	if s.Coins >= s.SeedUnitPrice(r.CropWheat) {
		return ""
	}
	for _, c := range r.Crops() {
		if s.BagQty(r.SeedItem(c)) > 0 {
			return ""
		}
	}
	for _, c := range r.Crops() {
		if s.WarehouseQty(r.SeedItem(c)) > 0 && s.CanCarry(r.SeedItem(c), 1) {
			return "Kho chung có hạt giống: tới cửa kho bấm E, chọn Rút."
		}
	}
	if s.ShipmentValue() > 0 {
		return "Giỏ đã có hàng; nhận xu lúc 06:00 rồi mua hạt."
	}
	for item := r.FarmItem(0); item < r.FarmItemCount; item++ {
		if s.ItemPrice(item) > 0 && s.BagQty(item) > 0 {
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
	// Leave real goods and pens that already have feed ahead of a new
	// task. Otherwise, try supplies that are available without a new day.
	if !hasAnimals || (!troughHasFeed && s.BagQty(r.RationItem) == 0) {
		if hint := riverSeedMaterialsAtStall(s); hint != "" {
			return hint
		}
	}
	if !hasAnimals {
		// Pre-economy River farms did not necessarily start with pens.
		for _, o := range s.Objects {
			if o.Kind == r.Stall {
				if s.Wood > 0 {
					return "Bấm E ở Quầy hàng, chọn Bán vật liệu để lấy xu mua hạt."
				}
				for _, resource := range s.Objects {
					if resource.Kind.Natural() && resource.Kind != r.Weed {
						return "Dọn cây/đá (5), rồi bấm E ở Quầy hàng để bán vật liệu."
					}
				}
				return "Không còn cây/đá để dọn. Kiểm tra túi và kho để tìm vật liệu bán."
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
	return "Chế biến > Cắt cỏ lấy cám (1 lần/ngày), cho đàn ăn rồi giao sản phẩm."
}

func riverSeedMaterialsAtStall(s *r.State) string {
	const wheat = r.CropWheat
	short := s.SeedUnitPrice(wheat) - s.Coins
	if short <= 0 || s.Coins < 0 || s.Wood < 0 || !s.CanCarry(r.SeedItem(wheat), 1) {
		return ""
	}
	need := 1 + (short-1)/s.StallMaterialUnitPrice()
	stall := -1
	for i, o := range s.Objects {
		if o.Kind == r.Stall && s.Fits(o.Door().Center()) {
			stall = i
			break
		}
	}
	if stall < 0 {
		return ""
	}
	if sale := s.PlanStallMaterialSale(stall, need); sale.Ready {
		return fmt.Sprintf("Quầy hàng: bán %d vật liệu lấy %d xu, rồi mua 1 hạt lúa mì.", need, sale.Value)
	}
	missing := need - s.Wood
	if missing <= 0 {
		return ""
	}
	for i, o := range s.Objects {
		if o.Kind != r.Shed || o.Stored < missing {
			continue
		}
		if ref, ok := s.InventoryShedRef(i); ok && s.CanWithdrawAtInventoryDoor(ref, missing) {
			return fmt.Sprintf("Kho: lấy %d vật liệu (E > Gỗ) > Quầy hàng: bán %d lấy %d xu > mua 1 hạt lúa mì.",
				missing, need, need*s.StallMaterialUnitPrice())
		}
	}
	return ""
}
