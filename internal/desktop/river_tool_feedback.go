package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
)

// Feedback is derived from the same target data and bag checks as Use.
// It explains rejected actions without changing any tool's accepted targets.
func (g *riverGame) riverToolFailure(level int) string {
	s, p := g.s, g.aim
	if !p.Valid() {
		return "Đến gần hơn, rồi nhắm vào ô bạn muốn thao tác."
	}
	f, has := s.Fields[p.ID()]
	if g.tool == r.Hoe && s.ToolUpgrades.Hoe == 1 {
		return "Không có ô cuốc hợp lệ trong dải 1×2. Nhắm ô cỏ trống, không vướng rào hay mỏ."
	}
	switch g.tool {
	case r.Hoe, r.Sow:
		if !s.CanCultivate(p) {
			switch {
			case r.Land(p) != r.Grass:
				return "Chỉ cuốc và gieo trên nền cỏ, không dùng ở đường hay dưới nước."
			case s.Index(p) >= 0:
				return "Ô này đang có vật thể. Chọn ô cỏ trống."
			default:
				return "Chừa một ô xung quanh công trình trước khi cuốc hoặc gieo."
			}
		}
		if f.Planted {
			return fmt.Sprintf("Ô này đã có %s. Chọn một luống trống.", f.Crop.Name())
		}
		if g.tool == r.Hoe {
			return "Luống đã cuốc. Bấm Gieo (2) để trồng hạt."
		}
		if !has || f.Bare {
			return "Chọn Cuốc (1) để chuẩn bị ô đất trước khi gieo."
		}
		if s.BagQty(r.SeedItem(s.SelectedCrop)) == 0 {
			return fmt.Sprintf("Hết hạt %s. Bấm G để đổi giống hoặc mở quầy hạt.", s.SelectedCrop.Name())
		}
		return "Bấm G để chọn hạt giống trước khi gieo."
	case r.Pour:
		full := false
		for _, target := range s.Targets(r.Pour, p, g.dir, level) {
			switch target.Status {
			case r.DryCan:
				return "Bình cạn. Đến cạnh giếng hoặc nhắm mặt nước rồi bấm E để châm."
			case r.Full:
				full = true
			}
		}
		if full {
			return "Luống nhắm tới đã đủ ẩm, không tốn thêm nước."
		}
		return "Nhắm vào luống đã cuốc hoặc ô có cây để tưới."
	case r.Reap:
		if !has || !f.Planted {
			return "Ô này chưa có cây để thu hoạch."
		}
		if f.Growth < 1 {
			if f.Crop.Orchard() && f.Timing().Phase == r.CropCycleFruit {
				return "Lứa quả chưa chín. Rê chuột vào cây để xem tiến độ."
			}
			return "Cây chưa chín. Rê chuột vào cây để xem tiến độ."
		}
		if !s.CanCarry(r.ProduceItem(f.Crop), 1) {
			return "Túi đầy. Cây chín vẫn ở trên ruộng."
		}
	case r.Clear:
		if f.Planted && !f.Crop.Orchard() && f.Growth >= 1 {
			return "Cây đã chín. Chọn Thu hoạch (4) để giữ nông sản."
		}
		if i := s.Index(p); i >= 0 {
			switch k := s.Objects[i].Kind; {
			case s.Objects[i].IsTree():
				return "Đến gần gốc cây rồi dùng rìu (5). Gỗ rơi xuống đất, đến gần để nhặt."
			case k == r.Weed && !s.CanCarry(r.RationItem, 1):
				return "Túi đầy nên chưa nhặt được cám. Bụi cỏ vẫn còn."
			case !k.Natural():
				return "Dọn không gỡ công trình. Chọn cây, đá, cỏ hoặc luống."
			}
		}
	}
	return "Công cụ không dùng được trên ô này."
}
