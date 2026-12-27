package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/farm"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const (
	fLifeCard    = 200 // 12 visible animal cards
	fLifeRetire  = 220
	fLifeConfirm = 221
	fLifeCancel  = 222
)

type riverLifeReview struct {
	open   bool
	id     int
	owner  *r.State
	ref    r.PenRef
	ticket *r.PenRetireTicket
}

func (p *riverFarmPanel) cancelLifeReview() {
	if p.life.ticket != nil {
		p.life.ticket.Cancel()
	}
	p.life = riverLifeReview{}
}

func (g *riverGame) livestockPanelActive() bool {
	return g.s != nil && (g.s.Version == r.LivestockSaveVersion || g.s.UnitEconomyActive()) && g.s.LivestockLifecycle
}

func (g *riverGame) lifeCardID(id int) int {
	if !g.livestockPanelActive() || g.farmPanel.mode != farmPen || id < fLifeCard || id >= fLifeCard+r.PenMaxAnimals {
		return 0
	}
	i, ok := g.panelPenIndex()
	if !ok {
		return 0
	}
	size := g.penPanelPageSize()
	local := id - fLifeCard
	if local >= size {
		return 0
	}
	at := min(g.farmPanel.page, g.farmPageCount()-1)*size + local
	if at >= len(g.s.Objects[i].Herd) {
		return 0
	}
	return g.s.Objects[i].Herd[at].ID
}

func (g *riverGame) lifeDetail() (r.AnimalLifecycleView, int, bool) {
	p := &g.farmPanel
	if !p.open || p.mode != farmPen || !p.life.open || !g.livestockPanelActive() || p.life.owner != g.s || p.life.ref != p.penRef {
		return r.AnimalLifecycleView{}, -1, false
	}
	i, ok := g.panelPenIndex()
	if !ok || !g.panelPenInReach(i) {
		return r.AnimalLifecycleView{}, -1, false
	}
	for _, v := range g.s.PenAnimalLifecycle(i) {
		if v.ID == p.life.id {
			return v, i, true
		}
	}
	return r.AnimalLifecycleView{}, -1, false
}

func (g *riverGame) openLifeDetail(id int) {
	p := &g.farmPanel
	animal := g.lifeCardID(id)
	i, ok := g.panelPenIndex()
	if animal <= 0 || !ok || !g.panelPenInReach(i) || p.penTicket != nil {
		return
	}
	p.cancelPenTicket()
	p.disarmPointer()
	p.life = riverLifeReview{open: true, id: animal, owner: g.s, ref: p.penRef}
	p.focus = fClose
	p.message = ""
}

func (g *riverGame) lifeDetailButtons() []farmButton {
	p := &g.farmPanel
	if _, _, ok := g.lifeDetail(); !ok {
		return []farmButton{{fClose, box{830, 465, 220, 48}, "Quay lại", true}}
	}
	if p.life.ticket != nil {
		return []farmButton{{fLifeCancel, box{510, 465, 250, 48}, "Hủy", true}, {fLifeConfirm, box{780, 465, 270, 48}, "Xác nhận cho nghỉ", true}}
	}
	q := g.s.QuotePenRetire(p.life.ref, p.life.id)
	return []farmButton{{fLifeRetire, box{510, 465, 260, 48}, "Cho nghỉ hẳn", q.Enabled}, {fClose, box{790, 465, 260, 48}, "Quay lại", true}}
}

func (g *riverGame) activateLifeDetail(id int) {
	p := &g.farmPanel
	if id == fClose {
		p.cancelLifeReview()
		p.disarmPointer()
		p.focus = fTab + int(farmPen)
		p.message = ""
		return
	}
	_, i, ok := g.lifeDetail()
	if !ok {
		p.cancelLifeReview()
		p.disarmPointer()
		p.focus = fTab + int(farmPen)
		p.message = "Đàn đã thay đổi · Mở xem lại."
		return
	}
	if id == fLifeCancel {
		if p.life.ticket != nil {
			p.life.ticket.Cancel()
			p.life.ticket = nil
		}
		p.disarmPointer()
		p.focus = fClose
		p.message = "Đã hủy xác nhận."
		return
	}
	if id == fLifeRetire && p.life.ticket == nil {
		t, err := g.s.BeginPenRetire(p.life.ref, p.life.id)
		if err != nil {
			p.message = "Chưa thể cho nghỉ · Chỉ con đã hết tuổi và thu hết sản phẩm."
			return
		}
		p.life.ticket = t
		p.focus = fLifeCancel
		p.disarmPointer()
		p.message = ""
		return
	}
	if id != fLifeConfirm || p.life.ticket == nil {
		return
	}
	t := p.life.ticket
	p.life.ticket = nil
	p.disarmPointer()
	q, err := g.s.CommitPenRetire(t)
	if err != nil {
		p.message = "Đàn đã thay đổi · Xem trước lại."
		p.focus = fClose
		return
	}
	p.cancelLifeReview()
	if !g.bindPanelPen(i) {
		g.farmActivate(fClose)
		return
	}
	g.s.PreparePenLayouts()
	p.page = min(p.page, g.farmPageCount()-1)
	p.focus = fTab + int(farmPen)
	p.message = fmt.Sprintf("Đã cho #%d nghỉ · Trống thêm 1 chỗ; cám giữ nguyên.", q.AnimalID)
}

func livestockStageName(stage r.AnimalLifeStage) string {
	switch stage {
	case r.AnimalJuvenile:
		return "Con non"
	case r.AnimalRetired:
		return "Hết tuổi"
	default:
		return "Trưởng thành"
	}
}

func livestockNextText(v r.AnimalLifecycleView) string {
	if v.Stage == r.AnimalRetired {
		return "Không sản xuất nữa"
	}
	if v.Stage == r.AnimalAdult && v.RetireMinute > 0 && v.RetireMinute <= v.NextReadyMinute {
		return "Hết tuổi sau " + realtimeDuration(v.MinutesToRetire)
	}
	if v.Stage == r.AnimalJuvenile {
		return "Bữa lớn sau " + realtimeDuration(v.MinutesToNext)
	}
	return "Mẻ tiếp sau " + realtimeDuration(v.MinutesToNext)
}

func livestockPurchaseText(rules r.AnimalLifecycleRules) string {
	return fmt.Sprintf("Con non · %d bữa; lớn sớm nhất %s; mẻ đầu %s (đủ cám); tuổi lớn %d ngày", rules.GrowthRequired, realtimeDuration(rules.EarliestMaturityMinutes), realtimeDuration(rules.EarliestFirstProductMinutes), rules.LifeMinutes/r.Day)
}

func livestockForecastText(v r.AnimalLifecycleView, status r.PenDawnStatus) string {
	if v.Stage == r.AnimalRetired {
		return "Đã hết tuổi"
	}
	switch status {
	case r.PenWillGrow:
		return "Sẽ lớn thêm 1 bữa"
	case r.PenWillMature:
		return "Sẽ trưởng thành"
	case r.PenWillRetire:
		return "Sắp hết tuổi"
	case r.PenRetired:
		return "Đã hết tuổi"
	case r.PenNeedsFeed:
		return "Thiếu cám"
	case r.PenStorageFull:
		return "Sản phẩm đầy"
	case r.PenNotDue:
		return "Chờ tới lượt"
	case r.PenWillProduce:
		return "Dự kiến có sản phẩm"
	}
	return "Chờ tới lượt"
}

func (g *riverGame) drawLifeDetail(dst *e.Image) {
	p, u := &g.farmPanel, g.ui
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 190})
	bevel(dst, 258, 132, 822, 448, farmCream)
	fill(dst, 268, 142, 802, 60, farmGreen)
	v, i, ok := g.lifeDetail()
	if !ok {
		u.label(dst, 290, 157, "Đàn đã thay đổi · Mở xem lại", 25, farmCream)
	} else {
		o := g.s.Objects[i]
		goodsCap := unitPenCapacity(g.s, o.Kind)
		species, sprite, good := "Gà", farm.Chicken, "trứng"
		if o.Kind == r.Barn {
			species, sprite, good = "Bò", farm.Cow, "sữa"
		}
		u.fitLabel(dst, 290, 154, 755, fmt.Sprintf("%s #%d · %s", species, v.ID, livestockStageName(v.Stage)), 28, farmCream)
		fill(dst, 288, 220, 185, 214, invField)
		// Existing adult art is unchanged and used for every stage. The
		// explicit lifecycle label, not different art, identifies juveniles.
		if g.animals != nil {
			g.animals.Draw(dst, sprite, 380, 345, 3, 0, v.ID, true, 0, false)
		}

		u.fitLabel(dst, 500, 223, 550, fmt.Sprintf("Sản phẩm đang giữ: %d / %d %s", v.Goods, goodsCap, good), 23, bark)
		u.fitLabel(dst, 500, 262, 550, livestockNextText(v), 21, bark)
		if v.Stage == r.AnimalJuvenile {
			u.fitLabel(dst, 500, 301, 550, fmt.Sprintf("Tăng trưởng: %d/%d bữa đã ăn · chưa cho sản phẩm", v.GrowthMeals, v.GrowthRequired), 20, bark)
		} else {
			u.fitLabel(dst, 500, 301, 550, "Tuổi từ trưởng thành: "+realtimeDuration(max(0, min(g.s.Minutes, v.RetireMinute)-v.MatureMinute)), 20, bark)
		}
		if v.Stage == r.AnimalAdult {
			tint := farmMuted
			if v.NearExpiry {
				tint = clay
			}
			u.fitLabel(dst, 500, 340, 550, "Hết tuổi sau "+realtimeDuration(v.MinutesToRetire), 20, tint)
		} else if v.Stage == r.AnimalRetired {
			hint := "Thu hết sản phẩm trước khi cho nghỉ."
			if v.Goods == 0 {
				hint = "Có thể cho nghỉ hẳn để trống 1 chỗ."
			}
			u.fitLabel(dst, 500, 340, 550, hint, 20, bark)
		}
		if p.life.ticket == nil {
			hint := ""
			if v.Stage == r.AnimalAdult && v.Goods >= goodsCap {
				hint = fmt.Sprintf("Đầy %d/%d · Thu để tiếp tục sản xuất.", goodsCap, goodsCap)
			} else if v.Stage != r.AnimalRetired {
				f := g.s.NextPenDawn(i)
				for j, a := range o.Herd {
					if a.ID == v.ID {
						hint = livestockForecastText(v, f.Status[j])
						break
					}
				}
			}
			u.fitLabel(dst, 500, 384, 550, hint, 18, farmMuted)
		}
		if t := p.life.ticket; t != nil {
			q := t.Quote()
			u.fitLabel(dst, 500, 384, 550, fmt.Sprintf("Cho #%d nghỉ? Đàn %d -> %d con; giữ %d cám.", q.AnimalID, q.HerdCount, q.HerdCount-1, q.Feed), 20, clay)
		}
	}
	mx, my := e.CursorPosition()
	for _, b := range g.lifeDetailButtons() {
		x, y, w, h := float64(b.b.x), float64(b.b.y), float64(b.b.w), float64(b.b.h)
		bg, fg := paper, bark
		if !b.enabled {
			bg, fg = invField, farmMuted
		}
		if b.id == fLifeConfirm && b.enabled {
			bg, fg = farmGreen, farmCream
		}
		fill(dst, x, y, w, h, bg)
		border(dst, x, y, w, h, 1, farmLine)
		if p.focus == b.id || b.enabled && b.b.contains(mx, my) {
			border(dst, x+2, y+2, w-4, h-4, 2, farmGreen)
		}
		u.fitLabel(dst, x+12, y+12, w-24, b.label, 20, fg)
	}
	u.fitLabel(dst, 290, 535, 755, p.message, 17, bark)
}
