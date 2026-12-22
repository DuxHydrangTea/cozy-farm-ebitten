package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const (
	fLegacyStart = 80
	fLegacySell  = 81
)

func (g *riverGame) legacyBatchPanel() (r.LegacyBatchPlan, bool) {
	p := g.farmPanel
	if p.object < 0 || p.object >= len(g.s.Objects) {
		return r.LegacyBatchPlan{}, false
	}
	kind := g.s.Objects[p.object].Kind
	if !(p.mode == farmShop && kind == r.Glass || p.mode == farmWorkshop && (kind == r.Mill || kind == r.Windmill)) {
		return r.LegacyBatchPlan{}, false
	}
	batch := g.s.PlanLegacyBatch(p.object)
	return batch, batch.State != r.LegacyBatchUnavailable
}

func (g *riverGame) legacyBatchButtons(batch r.LegacyBatchPlan) []farmButton {
	start, sell := farmActionBox(1), farmActionBox(3)
	if g.farmPanel.mode == farmWorkshop {
		b := farmActionBox(5)
		start, sell = box{b.x, b.y, 79, b.h}, box{b.x + 85, b.y, 79, b.h}
	}
	startLabel := "Bắt đầu"
	if g.farmPanel.legacyStartArmed {
		startLabel = "Xác nhận"
	}
	return []farmButton{
		{id: fLegacyStart, b: start, label: startLabel, enabled: batch.CanStart},
		{id: fLegacySell, b: sell, label: "Bán mẻ", enabled: batch.CanSell},
	}
}

func legacyBatchLine(p r.LegacyBatchPlan) string {
	if !p.Near {
		return "Mẻ cũ · Đến gần cửa công trình."
	}
	switch p.State {
	case r.LegacyBatchRunning:
		clock := fmt.Sprintf("%02d:%02d", p.FinishMinute/60, p.FinishMinute%60)
		if p.FinishDaysAhead == 1 {
			clock += " mai"
		} else if p.FinishDaysAhead > 1 {
			clock += fmt.Sprintf(" (+%d ngày)", p.FinishDaysAhead)
		}
		if p.MinutesLeft < 60 {
			return fmt.Sprintf("Mẻ cũ xong %s · Còn %d phút", clock, p.MinutesLeft)
		}
		return fmt.Sprintf("Mẻ cũ xong %s · Còn %d giờ %d phút", clock, p.MinutesLeft/60, p.MinutesLeft%60)
	case r.LegacyBatchReady:
		if !p.CanSell {
			return "Mẻ cũ đã xong · Không thể nhận xu."
		}
		return fmt.Sprintf("Mẻ cũ đã xong · Bán %d sản phẩm: %d xu", p.Stored, p.Value)
	default:
		if p.CanStart {
			return fmt.Sprintf("Mẻ vật liệu cũ · Dùng %d vật liệu", p.Cost)
		}
		return fmt.Sprintf("Mẻ cũ chưa bắt đầu · Cần %d vật liệu", p.Cost)
	}
}

func (g *riverGame) drawLegacyBatchStatus(dst *e.Image, y float64) {
	if batch, ok := g.legacyBatchPanel(); ok {
		g.ui.fitLabel(dst, 763, y, 350, legacyBatchLine(batch), 16, farmMuted)
	}
}

func (g *riverGame) legacyBatchAction(id int) {
	p := &g.farmPanel
	batch, ok := g.legacyBatchPanel()
	if !ok {
		return
	}
	if p.confirm || (id == fLegacyStart && batch.CanStart) || (id == fLegacySell && batch.CanSell) {
		p.disarmPointer()
	}
	p.confirm = false
	if id == fLegacyStart {
		if !batch.CanStart {
			p.legacyStartArmed = false
			return
		}
		if !p.legacyStartArmed {
			p.legacyStartArmed, p.focus = true, fLegacyStart
			p.message = fmt.Sprintf("Xác nhận dùng %d vật liệu để bắt đầu mẻ.", batch.Cost)
			return
		}
		p.legacyStartArmed = false
		if !g.s.StartLegacyBatch(p.object) {
			return
		}
		p.message = "Đã bắt đầu mẻ vật liệu cũ. Xem giờ xong bên trên."
	} else {
		p.legacyStartArmed = false
		xu := g.s.SellLegacyBatch(p.object)
		if xu == 0 {
			return
		}
		p.message = fmt.Sprintf("Đã bán %d sản phẩm, nhận %d xu.", batch.Stored, xu)
	}
	// Repeating confirm never buys a new batch or activates a different
	// workshop action after a completed transaction.
	if p.mode == farmWorkshop {
		p.focus = fTab + int(farmWorkshop)
	} else {
		p.focus = fCell + int(p.pick)%8
	}
}
