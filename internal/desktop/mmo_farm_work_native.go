//go:build !js

package desktop

import (
	"fmt"
	"strings"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// F2's work tab is the actual global farm inventory context implemented by
// M2. It never impersonates a town NPC or a physical processing station.
type mmoFarmWorkUI struct {
	open            bool
	recipe, batches int
	review          *mmoProductiveReview
}

func mmoFarmWorkQuote(v mmoFarmActionView, action protocol.CommandType, recipe, batches int) (mmoProductiveReview, string) {
	s := v.state
	if s == nil || s.InTown() || s.InInterior() {
		return mmoProductiveReview{}, "Chỉ tại nông trại"
	}
	p := mmoProductiveReview{view: v, action: action}
	switch action {
	case protocol.CommandFarmProcess:
		plan := s.PlanFarmBatch(recipe, batches)
		if plan.Status != r.FarmBatchReady {
			return mmoProductiveReview{}, "Thiếu nguyên liệu hoặc túi không đủ chỗ"
		}
		p.payload = protocol.FarmProcessPayload{RecipeID: recipe, Batches: batches}
		p.label = fmt.Sprintf("Chế biến %d %s -> %d %s", plan.Need, plan.Input.Name(), plan.Give, plan.Output.Name())
	case protocol.CommandCutFodder:
		if s.CutFodderStatus() != r.FodderReady {
			return mmoProductiveReview{}, "Đã cắt cám hôm nay hoặc túi đầy"
		}
		p.payload = protocol.CutFodderPayload{}
		p.label = fmt.Sprintf("Cắt cám hằng ngày · nhận %d vào túi", r.DailyFodder)
	case protocol.CommandLocalOrder:
		o := s.LocalOrder()
		if !s.CanFulfillLocalOrder(o.Sequence) {
			return mmoProductiveReview{}, "Đơn chưa sẵn sàng hoặc thiếu hàng/xu vượt giới hạn"
		}
		p.payload = protocol.LocalOrderPayload{Sequence: o.Sequence}
		var text []string
		for _, line := range o.Lines {
			text = append(text, fmt.Sprintf("%d %s", line.Quantity, line.Item.Name()))
		}
		p.label = fmt.Sprintf("Giao đơn #%d · %s · +%d xu", o.Sequence, strings.Join(text, " + "), o.Reward)
	case protocol.CommandWateringUpgrade:
		price := s.CoinScale(25)
		if s.Level < 0 || s.Level >= 4 || s.Coins < price {
			return mmoProductiveReview{}, "Đã đạt cấp tối đa hoặc không đủ xu"
		}
		p.payload = protocol.WateringUpgradePayload{}
		p.label = fmt.Sprintf("Nâng bình cấp %d -> %d · %d xu · dung tích %d -> %d (châm đầy)", s.Level, s.Level+1, price, s.Capacity(), s.Capacity()+20)
	default:
		return mmoProductiveReview{}, "Lệnh không hỗ trợ ở sổ nông vụ"
	}
	return p, ""
}

var mmoShipWorkBox = box{800, 106, 265, 40}
var mmoWorkQty = [4]box{{107, 374, 110, 40}, {227, 374, 110, 40}, {347, 374, 110, 40}, {467, 374, 110, 40}}
var mmoWorkProcess = box{107, 436, 470, 44}
var mmoWorkOrder = box{686, 312, 500, 44}
var mmoWorkFodder = box{686, 399, 500, 44}
var mmoWorkWater = box{686, 487, 500, 44}
var mmoWorkConfirm = box{838, 574, 348, 51}
var mmoWorkCancel = box{612, 574, 206, 51}

func mmoWorkRecipeBox(i int) box { return box{107, 188 + i*58, 470, 51} }
func (g *mmoShell) beginMMOFarmWork(action protocol.CommandType) {
	v, ok := g.plainFarmView()
	if !ok {
		g.notice = "Chờ server xác nhận đã dừng."
		return
	}
	p, reason := mmoFarmWorkQuote(v, action, g.shipping.work.recipe, g.shipping.work.batches)
	if reason != "" {
		g.notice = reason
		return
	}
	g.shipping.work.review = &p
	g.notice = p.label
}
func (g *mmoShell) confirmMMOFarmWork() {
	p := g.shipping.work.review
	if p == nil {
		return
	}
	if !g.sameFarmReviewContext(p.view) {
		g.shipping.work.review = nil
		g.notice = "Tiến trình đã đổi. Chọn lại."
		return
	}
	if g.sendPlainFarmAction(p.view, p.action, p.payload) {
		g.shipping.work.review = nil
	} else if !g.sameFarmReviewContext(p.view) {
		g.shipping.work.review = nil
	} else {
		g.notice = "Chờ server xác nhận đã dừng. Bấm xác nhận lại."
	}
}
func (g *mmoShell) updateMMOFarmWork(x, y int, click bool) bool {
	p := &g.shipping.work
	if !g.loaded.Farm.ModeCommandsBound {
		p.open = false
		p.review = nil
		return true
	}
	if p.review != nil && !g.sameFarmReviewContext(p.review.view) {
		p.review = nil
		g.notice = "Tiến trình đã đổi. Chọn lại."
	}
	if p.review != nil {
		if click && mmoWorkCancel.contains(x, y) {
			p.review = nil
			return true
		}
		if click && mmoWorkConfirm.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyEnter) {
			g.confirmMMOFarmWork()
		}
		return true
	}
	for i := 0; i < r.FarmRecipeCount; i++ {
		if click && mmoWorkRecipeBox(i).contains(x, y) {
			p.recipe = i
			p.batches = 1
			return true
		}
	}
	if inpututil.IsKeyJustPressed(e.KeyPageUp) || inpututil.IsKeyJustPressed(e.KeyPageDown) {
		step := 1
		if inpututil.IsKeyJustPressed(e.KeyPageUp) {
			step = -1
		}
		p.recipe = (p.recipe + r.FarmRecipeCount + step) % r.FarmRecipeCount
		p.batches = 1
		return true
	}
	for i, b := range mmoWorkQty {
		if click && b.contains(x, y) {
			p.batches = [4]int{1, 2, 5, 10}[i]
			return true
		}
	}
	switch {
	case click && mmoWorkProcess.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyP):
		g.beginMMOFarmWork(protocol.CommandFarmProcess)
	case click && mmoWorkOrder.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyO):
		g.beginMMOFarmWork(protocol.CommandLocalOrder)
	case click && mmoWorkFodder.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyF):
		g.beginMMOFarmWork(protocol.CommandCutFodder)
	case click && mmoWorkWater.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyU):
		g.beginMMOFarmWork(protocol.CommandWateringUpgrade)
	}
	return true
}
func (g *mmoShell) drawMMOFarmWork(dst *e.Image) {
	s := g.preview.s
	p := g.shipping.work
	g.ui.label(dst, 107, 163, "Chế biến trong túi", 21, bark)
	for i := 0; i < r.FarmRecipeCount; i++ {
		rp, _ := r.FarmRecipeAt(i)
		b := mmoWorkRecipeBox(i)
		c := invField
		if p.recipe == i {
			c = farmAmber
		}
		mmoRect(dst, b, c)
		mmoBorder(dst, b, farmLine)
		g.preview.farmIcon(dst, rp.Input, float64(b.x+25), float64(b.y+b.h/2))
		g.preview.farmIcon(dst, rp.Output, float64(b.x+82), float64(b.y+b.h/2))
		plan := s.PlanFarmBatch(i, 1)
		g.ui.fitLabel(dst, float64(b.x+112), float64(b.y+10), float64(b.w-120), fmt.Sprintf("%d %s -> %d %s", plan.Need, rp.Input.Name(), plan.Give, rp.Output.Name()), 19, bark)
	}
	plan := s.PlanFarmBatch(p.recipe, p.batches)
	g.ui.fitLabel(dst, 107, 358, 470, fmt.Sprintf("%d mẻ · Cần %d / Có %d", p.batches, plan.Need, plan.Have), 17, invInk)
	o := s.LocalOrder()
	g.ui.label(dst, 686, 170, fmt.Sprintf("Đơn nông trại #%d", o.Sequence), 23, bark)
	for i, line := range o.Lines {
		g.preview.farmIcon(dst, line.Item, 700, float64(217+i*32))
		g.ui.fitLabel(dst, 727, float64(204+i*32), 444, fmt.Sprintf("%s · %d/%d", line.Item.Name(), s.BagQty(line.Item), line.Quantity), 18, invInk)
	}
	g.ui.fitLabel(dst, 686, 280, 500, fmt.Sprintf("Thưởng %d xu · tối đa một đơn/ngày", o.Reward), 18, bark)
	fodder := fmt.Sprintf("Cám hằng ngày: +%d", r.DailyFodder)
	if s.CutFodderStatus() != r.FodderReady {
		fodder += " · chưa sẵn sàng"
	}
	g.ui.fitLabel(dst, 686, 366, 500, fodder, 20, invInk)
	g.ui.fitLabel(dst, 686, 452, 500, fmt.Sprintf("Bình cấp %d · %d/%d · Nâng %d xu", s.Level, s.Can, s.Capacity(), s.CoinScale(25)), 20, invInk)
	if p.review == nil {
		for i, b := range mmoWorkQty {
			n := [4]int{1, 2, 5, 10}[i]
			g.drawShipButton(dst, b, fmt.Sprintf("%d mẻ", n), true, n == p.batches)
		}
		g.drawShipButton(dst, mmoWorkProcess, "P · Xem chế biến", plan.Status == r.FarmBatchReady, true)
		g.drawShipButton(dst, mmoWorkOrder, "O · Xem giao đơn", s.CanFulfillLocalOrder(o.Sequence), false)
		g.drawShipButton(dst, mmoWorkFodder, "F · Cắt cám", s.CutFodderStatus() == r.FodderReady, false)
		g.drawShipButton(dst, mmoWorkWater, "U · Nâng bình", s.Level < 4 && s.Coins >= s.CoinScale(25), false)
		g.ui.fitLabel(dst, 107, 568, 1079, g.notice, 18, bark)
	} else {
		g.ui.fitLabel(dst, 107, 537, 1079, p.review.label, 20, bark)
		g.drawShipButton(dst, mmoWorkConfirm, "Enter · Xác nhận", true, true)
		g.drawShipButton(dst, mmoWorkCancel, "Hủy", true, false)
	}
}
