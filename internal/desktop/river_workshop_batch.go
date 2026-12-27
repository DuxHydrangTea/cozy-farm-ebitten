package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const fWorkshopBatch = 70

var farmWorkshopSizes = [...]int{1, 5, r.MaxFarmBatchSize}
var farmWorkshopVerbs = [r.FarmRecipeCount]string{"Xay cám", "Xay bột", "Ủ phô mai"}

func workshopBatchBox(i int) box {
	return box{265 + i*120, 447, 108, 32}
}

func (g *riverGame) workshopBatchCount() int {
	return farmWorkshopSizes[max(0, min(len(farmWorkshopSizes)-1, g.farmPanel.workshopSize))]
}

func (g *riverGame) workshopBatchPlan(i int) r.FarmBatchPlan {
	return g.s.PlanFarmBatch(i, g.workshopBatchCount())
}

func workshopItemName(id r.FarmItem) string {
	if id == r.RationItem {
		return "phần cám"
	}
	return id.Name()
}
func workshopBatchFeedback(p r.FarmBatchPlan) string {
	switch p.Status {
	case r.FarmBatchReady:
		return "Đủ nguyên liệu"
	case r.FarmBatchNeedInput:
		return fmt.Sprintf("Thiếu %d", p.Need-p.Have)
	case r.FarmBatchNoSpace:
		return "Túi không đủ chỗ"
	default:
		return "Mẻ không hợp lệ"
	}
}

func riverWorkshopFodderHelp(s *r.State) string {
	switch s.CutFodderStatus() {
	case r.FodderReady:
		return "Cắt cỏ miễn phí: 3 cám/ngày. Dọn cỏ dại: 1 cám/bụi."
	case r.FodderAlreadyCut:
		return fmt.Sprintf("Đã cắt hôm nay · Mở lại lúc 06:00 ngày %d.", s.NextDawnDay()+1)
	case r.FodderNeedsBagRoom:
		return "Cần đủ chỗ cho 3 cám. Chuyển bớt hàng hoặc dùng cám trước."
	default:
		return "Chưa thể cắt cỏ miễn phí."
	}
}

func (g *riverGame) drawFarmWorkshop(dst *e.Image) {
	if g.farmPanel.timedFleetOpen {
		g.drawTimedFleet(dst)
		return
	}
	if g.farmPanel.timedOpen {
		g.drawTimedWorkshop(dst)
		return
	}
	u, s := g.ui, g.s
	u.fitLabel(dst, 166, 252, 200, "Chế biến theo mẻ", 26, bark)
	for i := 0; i < r.FarmRecipeCount; i++ {
		p := g.workshopBatchPlan(i)
		x, y := 166., 289.+float64(i*46)
		fill(dst, x, y, 539, 42, farmCream)
		border(dst, x, y, 539, 42, 1, farmLine)
		g.farmIcon(dst, p.Input, x+25, y+20)
		u.fitLabel(dst, x+47, y+11, 135, fmt.Sprintf("%d %s", p.Need, p.Input.Name()), 17, bark)
		u.label(dst, x+182, y+10, riverWorkshopOutputCue, 17, farmGreen)
		u.fitLabel(dst, x+209, y+11, 130, fmt.Sprintf("%d %s", p.Give, workshopItemName(p.Output)), 17, farmGreen)
		detail := workshopBatchFeedback(p)
		if p.Status == r.FarmBatchReady {
			detail = fmt.Sprintf("Túi: %d/%d ô sau mẻ", p.SlotsAfter, r.BagSlots)
		}
		tint := farmGreen
		if p.Status != r.FarmBatchReady {
			tint = clay
		}
		u.fitLabel(dst, x+354, y+12, 170, detail, 15, tint)
	}
	u.label(dst, 166, 453, "Cỡ mẻ", 17, bark)
	u.fitLabel(dst, 166, 493, 533, riverWorkshopFodderHelp(s), 16, farmMuted)
	u.label(dst, 763, 258, "Nguyên liệu trong túi", 23, bark)
	u.fitLabel(dst, 763, 300, 350, fmt.Sprintf("Lúa mì %d   ·   Sữa %d   ·   Cám %d", s.BagQty(r.ProduceItem(r.CropWheat)), s.BagQty(r.MilkItem), s.BagQty(r.RationItem)), 17, farmMuted)
	g.drawLegacyBatchStatus(dst, 324)
}

func (g *riverGame) drawWorkshopBatchButton(dst *e.Image, c farmButton, focused, hovered bool) {
	b := c.b
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	bg, fg := farmCream, bark
	if c.id-fWorkshopBatch == g.farmPanel.workshopSize {
		bg, fg = farmGreen, cream
	}
	if hovered || focused {
		fill(dst, x-2, y-2, w+4, h+4, maize)
	}
	fill(dst, x, y, w, h, bg)
	border(dst, x, y, w, h, 1, farmLine)
	g.ui.center(dst, x+w/2, y+4, c.label, 18, fg)
}
