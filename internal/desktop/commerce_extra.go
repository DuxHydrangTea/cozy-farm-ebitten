package desktop

import (
	"cozyfarm.local/golang/internal/activities"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2"
)

type commerceStamp struct {
	parcel orders.Parcel
	pair   activities.Pair
	order  orders.Offer
}
type commerceView struct {
	parcelMode                                 orders.CourierKind
	row                                        int
	recipes, counts                            [2]int
	mixed, armed, neutral, painted, pressValid bool
	stamp, review, press                       commerceStamp
	pending                                    activities.PairReview
	notice                                     string
}

func (g *Game) openCommerce(pair bool) {
	if g.menu != merchant {
		return
	}
	if pair {
		if g.market.counter != trade.Workshop || g.state.Area != farm.Farm || world.Dist2(g.state.Player, world.ProcessPos) > 85*85 {
			return
		}
		g.enter(pairBench)
	} else {
		if g.market.counter != trade.Market || !orders.AtMarket(&g.state) {
			return
		}
		g.enter(courier)
	}
	g.commerce = commerceView{recipes: [2]int{-1, -1}, counts: [2]int{1, 1}}
}
func (g *Game) commerceClear() {
	v := &g.commerce
	v.armed = false
	v.neutral = false
	v.painted = false
	v.pressValid = false
	v.pending.Cancel()
}
func (g *Game) commerceBack() {
	g.commerceClear()
	g.market.painted = false
	g.market.pressReady = false
	g.enter(merchant)
}
func (g *Game) commerceAction() int {
	if g.menu == pairBench {
		return 4
	}
	return 1
}
func (g *Game) commerceRect(row int) box {
	x, y := g.w/2-350, 78
	if row < 0 {
		return box{x + 592, y + 18, 85, 31}
	}
	if row == g.commerceAction() {
		return box{x + 27, y + 306, 645, 42}
	}
	return box{x + 27, y + 87 + row*47, 293, 39}
}
func (g *Game) commerceSnapshot() (s commerceStamp) {
	v := &g.commerce
	if g.menu == pairBench {
		s.pair = activities.PairedQuote(&g.state, v.recipes[0], v.recipes[1], v.counts[0], v.counts[1])
	} else if g.menu == courier {
		if v.parcelMode == orders.CropOrder {
			s.order = orders.Quote(&g.state, v.mixed)
		} else {
			s.parcel = orders.QuoteParcel(&g.state, v.parcelMode)
		}
	}
	return
}
func (g *Game) commercePaint() {
	v := &g.commerce
	v.stamp = g.commerceSnapshot()
	if v.armed && v.review != v.stamp {
		g.commerceClear()
		v.notice = g.tr("Terms changed. Review again.", "Điều kiện đã đổi. Hãy xem lại.")
	}
	v.painted = v.neutral
}
func (g *Game) commerceReset() { g.commerceClear(); g.commerce.notice = ""; g.pressedButton = 0 }
func (g *Game) commerceChoose(row, dir int) {
	v := &g.commerce
	if g.menu == courier {
		if v.parcelMode == orders.CropOrder {
			v.mixed = !v.mixed
		} else {
			g.parcelChange(dir)
		}
		return
	}
	slot := row / 2
	if row%2 != 0 {
		v.counts[slot] = max(1, min(activities.PairMax, v.counts[slot]+dir))
		return
	}
	i := v.recipes[slot]
	for k := 0; k < 6; k++ {
		if i < 0 && dir < 0 {
			i = 0
		}
		i = (i + dir + 6) % 6
		r, ok := trade.StandardRecipe(i)
		if ok && r.Level <= g.state.Level && v.recipes[1-slot] != i {
			v.recipes[slot] = i
			return
		}
	}
	v.notice = g.tr("No second recipe unlocked yet.", "Chưa mở khóa công thức thứ hai.")
}
func (g *Game) commerceStep(i input) error {
	v := &g.commerce
	if i.back || i.pause {
		g.commerceBack()
		return nil
	}
	if i.save || i.load || i.guide || i.z || i.lang {
		g.commerceReset()
		return nil
	}
	if g.parcelInput(i) {
		return nil
	}
	action := g.commerceAction()
	h := -2
	pointerDir := 1
	if i.click || i.release {
		id := 0
		for row := -1; row <= action; row++ {
			b := g.commerceRect(row)
			if b.contains(i.mx, i.my) {
				id = row + 2
				if g.menu == pairBench && row >= 0 && row < action && i.mx < b.x+40 {
					id += 16
				}
				break
			}
		}
		if i.click {
			v.pressValid = v.painted
			v.press = v.stamp
		}
		if !g.clickButton(i, id) {
			return nil
		}
		if id >= 16 {
			id -= 16
			pointerDir = -1
		}
		h = id - 2
		if h == -1 {
			g.commerceBack()
			return nil
		}
		if h == action && (!v.pressValid || v.press != v.stamp) {
			g.commerceReset()
			return nil
		}
		if h < 0 {
			return nil
		}
	}
	if i.up || i.down || i.roll != 0 {
		d := 0
		if i.up != i.down {
			if i.up {
				d = -1
			} else {
				d = 1
			}
		}
		if i.roll != 0 {
			d = i.roll
		}
		v.row = (v.row + d%(action+1) + (action + 1)) % (action + 1)
		g.commerceReset()
		return nil
	}
	if h >= 0 {
		v.row = h
	}
	cmd := i.ok || i.interact || h >= 0
	if i.nav || i.batchEdge {
		if v.row < action {
			d := 1
			if i.dx < 0 {
				d = -1
			}
			g.commerceReset()
			g.commerceChoose(v.row, d)
		} else {
			g.commerceReset()
		}
		return nil
	}
	if !cmd {
		if !i.confirm && !i.padHeld && !i.mouseHold && i.dx == 0 && i.dy == 0 {
			v.neutral = true
			v.pending.Release()
		}
		return nil
	}
	if v.row < action {
		g.commerceReset()
		g.commerceChoose(v.row, pointerDir)
		return nil
	}
	if !v.painted || !v.neutral || v.stamp != g.commerceSnapshot() {
		g.commerceReset()
		return nil
	}
	if g.menu == pairBench && v.stamp.pair.Status != activities.PairReady || g.menu == courier && !g.parcelReady(v.stamp) {
		return nil
	}
	if !v.armed {
		if g.menu == pairBench && v.pending.Begin(&g.state, v.recipes[0], v.recipes[1], v.counts[0], v.counts[1]) != activities.PairReviewed {
			return nil
		}
		v.review = v.stamp
		v.armed = true
		v.neutral = false
		v.painted = false
		v.pressValid = false
		v.notice = g.tr("Check the quantities, then confirm.", "Kiểm tra số lượng rồi xác nhận.")
		return nil
	}
	if v.review != v.stamp {
		g.commerceReset()
		return nil
	}
	ok := false
	if g.menu == pairBench {
		ok = v.pending.Confirm(&g.state, v.recipes[0], v.recipes[1], v.counts[0], v.counts[1]) == activities.PairDone
	} else {
		ok = g.parcelDeliver(v.stamp)
	}
	g.commerceReset()
	if ok && g.menu == pairBench {
		v.notice = g.tr("Both recipe batches are ready.", "Đã làm xong cả hai mẻ.")
	} else if ok && v.parcelMode != orders.CropOrder {
		v.notice = g.parcelName(v.parcelMode) + g.tr(": delivered.", ": đã giao.")
	} else if ok {
		v.notice = g.tr("Daily request delivered.", "Đã giao yêu cầu hôm nay.")
	} else {
		v.notice = g.tr("Terms changed. Review again.", "Điều kiện đã đổi. Hãy xem lại.")
	}
	return nil
}

func (g *Game) pairReason(q activities.Pair) string {
	switch q.Status {
	case activities.PairReady:
		return g.tr("Both batches fit.", "Đủ nguyên liệu và chỗ chứa.")
	case activities.PairShort:
		return g.tr("Not enough shared ingredients.", "Thiếu nguyên liệu dùng chung.")
	case activities.PairNoRoom:
		return g.tr("An output stack is full.", "Không đủ chỗ cho thành phẩm.")
	case activities.PairLocked:
		return g.tr("Upgrade the farm first.", "Hãy nâng cấp trang trại trước.")
	case activities.PairRemote:
		return g.tr("Stand by the workshop.", "Hãy đứng cạnh xưởng.")
	default:
		return g.tr("Choose two different recipes.", "Chọn hai công thức khác nhau.")
	}
}
func (g *Game) courierReason(q orders.Offer) string {
	if q.BagFull {
		return g.tr("No room for the fertilizer.", "Túi không đủ chỗ cho phân bón.")
	}
	switch q.Status {
	case orders.Claimed:
		return g.tr("Already delivered today.", "Đã giao hôm nay.")
	case orders.MissingStock:
		return g.tr("Bring more produce in your bag.", "Hãy mang thêm nông sản trong túi.")
	case orders.PouchFull:
		return g.tr("Coin pouch has no room.", "Ví không đủ chỗ nhận xu.")
	case orders.Ready:
		return g.tr("Ready to deliver.", "Đã sẵn sàng giao.")
	default:
		if q.RequiredLevel > 0 {
			return fmt.Sprintf(g.tr("Requires farm level %d.", "Cần trang trại cấp %d."), q.RequiredLevel)
		}
		return g.tr("First request arrives on day 2.", "Yêu cầu đầu tiên có vào ngày 2.")
	}
}
func (g *Game) commerceDraw(s *ebiten.Image) {
	g.commercePaint()
	v := &g.commerce
	x, y := float64(g.w/2-350), 78.
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{30, 40, 33, 145})
	fill(s, x+4, y+5, 700, 441, rgb{30, 42, 31, 150})
	fill(s, x, y, 700, 441, cream)
	border(s, x, y, 700, 441, 3, deep)
	fill(s, x+15, y+15, 4, 36, gold)
	title := g.tr("Paired workshop", "Xưởng chế biến mẻ đôi")
	eyebrow := g.tr("FARM  /  WORKSHOP", "NÔNG TRẠI  /  XƯỞNG")
	if g.menu == courier {
		title = g.tr("Daily Courier", "Đơn giao hàng mỗi ngày")
		eyebrow = g.tr("TOWN  /  HARVEST MARKET", "THỊ TRẤN  /  CHỢ NÔNG SẢN")
	}
	g.label(s, x+28, y+12, eyebrow, 11, wood)
	g.label(s, x+28, y+30, title, 22, deep)
	btn := func(h int, str string, on bool) {
		b := g.commerceRect(h)
		bg, fg := trackDark, deep
		if on {
			bg, fg = deep, cream
		}
		fill(s, float64(b.x), float64(b.y), float64(b.w), float64(b.h), bg)
		g.fitLabel(s, float64(b.x+9), float64(b.y+(b.h-18)/2), float64(b.w-18), str, 15, fg)
	}
	btn(-1, g.tr("Back", "Quay lại"), false)
	action := g.commerceAction()
	label := g.tr("Review both batches", "Xem lại hai mẻ")
	if g.menu == pairBench {
		for i := 0; i < 2; i++ {
			which := []string{"A", "B"}[i]
			name := g.tr("Choose recipe", "Chọn công thức")
			if spec, ok := trade.StandardRecipe(v.recipes[i]); ok {
				name = g.item(spec.Output)
			}
			btn(i*2, "‹     "+which+"   "+name+"    ›", v.row == i*2)
			btn(i*2+1, fmt.Sprintf(g.tr("‹     Batches %s:  %d    ›", "‹     Số mẻ %s:  %d    ›"), which, v.counts[i]), v.row == i*2+1)
		}
		q := v.stamp.pair
		g.label(s, x+339, y+80, g.tr("Shared ingredients", "Nguyên liệu dùng chung"), 17, deep)
		line := 0
		for i, n := range q.Needs {
			if n > 0 {
				g.fitLabel(s, x+339, y+109+float64(21*line), 326, fmt.Sprintf("%s: %d / %d", g.item(i), g.state.Inv[i], n), 14, wood)
				line++
			}
		}
		for i, n := range q.Produces {
			if n > 0 {
				g.fitLabel(s, x+339, y+110+float64(21*line), 326, fmt.Sprintf("%s: %d → %d", g.item(i), g.state.Inv[i], g.state.Inv[i]+n), 14, deep)
				line++
			}
		}
		g.fitLabel(s, x+339, y+266, 326, g.pairReason(q), 15, deep)
	} else {
		if v.parcelMode != orders.CropOrder {
			label = g.tr("Review basket", "Xem lại giỏ")
			btn(0, g.tr("Next offer", "Đơn tiếp theo"), v.row == 0)
			g.parcelCard(s, v.stamp.parcel, x, y)
		} else {
			q := v.stamp.order
			label = g.tr("Review delivery", "Xem lại đơn giao")
			method := g.tr("Payment: coins", "Nhận thưởng: xu")
			if v.mixed {
				method = g.tr("Payment: coins + fertilizer", "Nhận thưởng: xu + phân bón")
			}
			btn(0, method, v.row == 0)
			g.label(s, x+339, y+83, g.tr("Today's request", "Đơn hôm nay"), 17, deep)
			if q.Item > 0 {
				g.fitLabel(s, x+339, y+120, 326, fmt.Sprintf("%d × %s", q.Amount, g.item(q.Item)), 20, deep)
				g.fitLabel(s, x+339, y+158, 326, fmt.Sprintf(g.tr("In bag: %d    Reward: %d coins", "Trong túi: %d    Thưởng: %d xu"), q.Stock, q.Coins), 16, wood)
				if q.Fertilizer > 0 {
					g.fitLabel(s, x+339, y+190, 326, fmt.Sprintf("+ %d %s", q.Fertilizer, g.item(farm.Fertilizer)), 15, wood)
				}
			}
			g.fitLabel(s, x+339, y+266, 326, g.courierReason(q), 15, deep)
		}
		g.parcelSwitchDraw(s)
	}
	if v.armed {
		label = g.tr("Confirm reviewed terms", "Xác nhận theo điều kiện đã xem")
	}
	btn(action, label, v.row == action)
	g.fitLabel(s, x+27, y+360, 645, v.notice, 15, deep)
	help := g.tr("Up/Down: select    Enter: change or confirm    Esc: back", "Lên/xuống: chọn    Enter: đổi hoặc xác nhận    Esc: quay lại")
	if g.activePad {
		help = g.tr("D-pad: select    A: change or confirm    B: back", "D-pad: chọn    A: đổi hoặc xác nhận    B: quay lại")
	}
	if g.menu == courier {
		help = g.tr("Left/right: offer   T: crop payment   Enter: review/confirm   Esc: back", "Trái/phải: đổi đơn   T: thưởng đơn nông sản   Enter: xác nhận   Esc: quay lại")
		if g.activePad {
			help = g.tr("D-pad: offer/focus   L3: crop payment   A: review/confirm   B: back", "D-pad: đổi đơn/chọn   L3: thưởng đơn nông sản   A: xác nhận   B: quay lại")
		}
	}
	g.fitLabel(s, x+27, y+407, 645, help, 13, wood)
}
