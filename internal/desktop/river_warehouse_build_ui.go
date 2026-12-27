package desktop

import (
	"fmt"
	"strings"

	r "cozyfarm.local/golang/internal/world/river"
)

// Override the legacy starter-Shed catalog cost only for the warehouse model.
// Acquisition and placement remain separate: buying/crafting stock never adds
// capacity, and placement never purchases the model a second time.
func warehouseBuildPriceLine(kind r.Kind, states ...*r.State) string {
	if kind != r.Shed {
		return ""
	}
	cost := r.WarehouseBuildPrice
	coins := cost
	if len(states) > 0 {
		coins = states[0].CoinScale(cost)
	}
	return fmt.Sprintf("Mua %d xu · Tạo %d gỗ", coins, (cost+1)/2)
}

// warehouseMapMarkerText describes the actual placed object, not a remote
// interaction. The caller is responsible for clipping and positioning the mark.
func warehouseMapMarkerText(s *r.State, i int) string {
	if s == nil || i < 0 || i >= len(s.Objects) || s.Objects[i].Kind != r.Shed {
		return ""
	}
	v := s.WarehouseView(i)
	return fmt.Sprintf("Kho Cấp %d · %d ô", v.Level, r.WarehouseLevelCapacity(v.Level))
}

// A build/reclaim hint is descriptive, never a replacement for the domain
// quote/commit. MustFree is still useful if local wood is the first denial.
func (g *riverGame) warehouseReturnReason(i int) string {
	if g == nil || g.s == nil || i < 0 || i >= len(g.s.Objects) || g.s.Objects[i].Kind != r.Shed {
		return ""
	}
	v := g.s.WarehouseReturnPreview(i)
	switch v.Reason {
	case r.WarehouseReturnStarter:
		return "Kho khởi đầu được bảo vệ · Chỉ di dời"
	case r.WarehouseReturnUpgraded:
		return fmt.Sprintf("Kho Cấp %d đã nâng cấp · Chỉ di dời", v.Level)
	case r.WarehouseReturnInvalid:
		return "Không thể thu hồi kho · Dữ liệu không hợp lệ"
	}
	parts := []string{fmt.Sprintf("Kho chung %d -> %d ô", v.Capacity, v.AfterCapacity)}
	if v.MustFree > 0 {
		parts = append(parts, fmt.Sprintf("Cần dọn %d ô", v.MustFree))
	}
	if v.StoredWood != 0 {
		parts = append(parts, fmt.Sprintf("Rút hết %d gỗ tại kho này", v.StoredWood))
	}
	if v.Allowed {
		// The common return path independently revalidates identity and all
		// payload on input. Draw only describes the capacity preview; inspect
		// the stock bound here without reflecting over every object field.
		stock := g.s.Stock[r.Shed]
		if stock < 0 || stock == int(^uint(0)>>1) {
			parts = append(parts, "Kho xây dựng đã đầy")
		} else {
			parts = append(parts, "Xem trước trả 1 mẫu · Không hoàn xu")
		}
	}
	return strings.Join(parts, " · ")
}

func warehouseBuildPreviewOpen(g *riverGame) bool {
	return g != nil && g.s != nil && g.build && !g.s.InTown() && !g.s.InInterior() &&
		!g.help && !g.mapOpen && !g.inv.open && !g.cropPicker && !g.farmPanel.open &&
		!g.saveExit.open && g.cropReview == nil
}

// warehouseBuildPreviewSummary only consumes the trial result computed by
// construction(), not another s.Place call during Draw. In the frame just
// after a successful placement the aimed cell is occupied, so never show
// +36 for that already-committed warehouse, even if stock remains.
func (g *riverGame) warehouseBuildPreviewSummary() string {
	if !warehouseBuildPreviewOpen(g) {
		return ""
	}
	s := g.s
	pending := g.moving < 0 && g.riverBuildingReturnPending()
	// An existing return ticket is tied to its exact tile. If the cursor
	// leaves that tile, retain the generic yellow-target prompt, never
	// relabel the newly aimed warehouse as a pending confirmation.
	if pending && g.aim != g.buildingReturn.aim {
		return ""
	}
	if g.moving < 0 && (g.armedHUD == rhRemove || pending) {
		if i := s.Index(g.aim); i >= 0 && s.Objects[i].Kind == r.Shed {
			summary := g.warehouseReturnReason(i)
			if pending {
				summary += " · " + g.riverHint("Bấm R hoặc Thu hồi lại đúng ô", "D-pad ↓ lần nữa đúng ô")
			}
			return summary
		}
		return ""
	}
	if g.moving >= 0 {
		if g.moving >= len(s.Objects) || s.Objects[g.moving].Kind != r.Shed ||
			g.preview.Kind != r.Shed || !g.preview.Foot.Valid() || g.preview.Foot != g.aim {
			return ""
		}
		if g.problem != "" {
			return g.problem
		}
		v := s.WarehouseView(g.moving)
		return fmt.Sprintf("Di dời Kho Cấp %d · Mã %d · %d gỗ giữ nguyên · Kho chung %d/%d ô không đổi",
			v.Level, v.ID, v.StoredWood, v.Used, v.Capacity)
	}
	if g.kind != r.Shed || g.preview.Kind != r.Shed || !g.preview.Foot.Valid() || g.preview.Foot != g.aim ||
		g.armedHUD == rhMove {
		return ""
	}
	if g.problem != "" {
		return g.problem
	}
	if s.Stock[r.Shed] <= 0 {
		return "Chưa có mẫu kho · Mua hoặc chế tạo trước"
	}
	// Defensive freshness guard for the commit frame and for a preview that
	// now overlaps another object in any of its reserved cells.
	for p := range g.preview.Cells {
		if !p.Valid() || s.Index(p) >= 0 {
			return "Chọn ô trống để đặt kho"
		}
	}
	v := s.WarehouseView(-1)
	gain := r.WarehouseLevelCapacity(1)
	return fmt.Sprintf("Đặt 1 mẫu (%d còn lại) · Kho chung %d -> %d ô (+%d) · Không trả giá lần nữa",
		s.Stock[r.Shed], v.Capacity, v.Capacity+gain, gain)
}
