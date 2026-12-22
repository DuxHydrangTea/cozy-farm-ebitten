package desktop

import (
	"fmt"

	e "github.com/hajimehoshi/ebiten/v2"
)

func (g *riverGame) drawFarmOrders(dst *e.Image) {
	u, s := g.ui, g.s
	offer := s.LocalOrder()
	title := "Đơn đang chờ"
	if !offer.Available {
		title = "Đơn kế tiếp"
	}
	u.label(dst, 166, 251, fmt.Sprintf("%s  ·  #%d", title, offer.Sequence+1), 27, bark)
	u.fitLabel(dst, 167, 291, 536, "Khách nhờ mang các món có sẵn trong túi.", 17, farmMuted)
	for i, line := range offer.Lines {
		x, y := 166., 326.+float64(i*47)
		fill(dst, x, y, 539, 41, farmCream)
		border(dst, x, y, 539, 41, 1, farmLine)
		g.farmIcon(dst, line.Item, x+25, y+20)
		u.fitLabel(dst, x+47, y+10, 285, line.Item.Name(), 19, bark)
		have := s.BagQty(line.Item)
		tint := clay
		if have >= line.Quantity {
			tint = farmGreen
		}
		u.fitLabel(dst, x+378, y+10, 149, fmt.Sprintf("Túi %d / %d", have, line.Quantity), 18, tint)
	}
	u.fitLabel(dst, 167, 488, 534, "Không có hạn giao. Đồ đã gửi trong giỏ không được lấy.", 16, farmMuted)
	rewardLabel := "Thưởng %d xu"
	if offer.Available {
		rewardLabel = "Nhận ngay %d xu"
	}
	u.fitLabel(dst, 763, 249, 345, fmt.Sprintf(rewardLabel, offer.Reward), 26, bark)
	status, ink := "Đã giao hôm nay · mở lại 06:00", farmMuted
	if offer.Available {
		status, ink = "Chưa đủ đồ trong túi", clay
		if s.CanFulfillLocalOrder(offer.Sequence) {
			status, ink = "Có thể giao đơn này", farmGreen
		}
	}
	u.fitLabel(dst, 763, 293, 347, status, 18, ink)
	u.fitLabel(dst, 763, 415, 347, "Tối đa một đơn mỗi ngày.", 16, farmMuted)
	u.fitLabel(dst, 763, 447, 347, "Đơn trả ngay, không nhập biên nhận lúc 06:00.", 15, farmMuted)
}
