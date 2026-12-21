package desktop

import (
	"cozyfarm.local/golang/internal/activities"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2"
)

type activityView struct {
	row, first, species, filter, amount          int
	deposit, sourceOnly, painted, neutral, armed bool
	transfer, review, pressT                     activities.Transfer
	collection, pressC                           activities.Collection
	pressValid                                   bool
	result                                       string
}

func (g *Game) activityClear() {
	v := &g.activities
	v.painted = false
	v.neutral = false
	v.armed = false
	v.pressValid = false
}
func (g *Game) openActivity(storage bool) {
	if storage {
		if !world.ChestNear(world.Area(g.state.Area), g.state.Player) {
			g.note(g.tr("Stand by the farmhouse chest.", "Hãy đến gần rương cạnh nhà."))
			return
		}
		g.enter(chest)
		g.activities = activityView{deposit: true}
	} else {
		t := g.state.Target()
		if g.state.Area != farm.Farm || t.Kind != "pen" {
			g.note(g.tr("Stand by an enclosure to inspect its animals.", "Hãy đến gần chuồng để xem vật nuôi."))
			return
		}
		g.enter(care)
		g.activities = activityView{species: t.Index, row: t.Index - 1}
	}
}

const actVisible = 6
const (
	actBack = 1 + iota
	actDirection
	actAmount
	actFilter
	actSource
	actDo
	actPrev
	actNext
	actConfirm
	actPrep
	actRehome
)

func (g *Game) actRect(hit int) box {
	x := g.w/2 - 350
	y := 86
	if hit >= 20 {
		return box{x + 22, y + 103 + (hit-20)*32, 297, 29}
	}
	switch hit {
	case actBack:
		return box{x + 594, y + 17, 82, 30}
	case actDirection:
		return box{x + 22, y + 61, 154, 32}
	case actAmount:
		return box{x + 337, y + 224, 147, 34}
	case actFilter:
		return box{x + 183, y + 61, 136, 32}
	case actSource:
		return box{x + 22, y + 327, 143, 29}
	case actRehome:
		return box{x + 337, y + 321, 327, 35}
	case actPrep:
		return box{x + 169, y + 327, 150, 29}
	case actDo:
		return box{x + 337, y + 268, 327, 42}
	case actPrev:
		return box{x + 22, y + 299, 90, 25}
	case actNext:
		return box{x + 228, y + 299, 91, 25}
	case actConfirm:
		return box{x + 337, y + 321, 327, 35}
	}
	return box{}
}
func (g *Game) activityRows() []int {
	v := &g.activities
	if g.menu == care {
		return []int{1, 2, 3, 4, 5}
	}
	return activities.ChestRows(&g.state, v.filter, v.sourceOnly, v.deposit)
}
func (g *Game) actNormalize(n int) {
	v := &g.activities
	v.row = max(0, min(v.row, n-1))
	v.first = max(0, min(v.first, n-actVisible))
	if v.row < v.first {
		v.first = v.row
	}
	if v.row >= v.first+actVisible {
		v.first = v.row - actVisible + 1
	}
}
func (g *Game) actHit(i input, rows []int) int {
	keys := []int{actBack, actDo}
	if g.menu == care {
		keys = append(keys, actRehome)
	}
	if g.menu == chest {
		keys = append(keys, actDirection, actAmount, actFilter, actSource, actPrep)
		if len(rows) > actVisible {
			keys = append(keys, actPrev, actNext)
		}
		if g.activities.armed {
			keys = append(keys, actConfirm)
		}
	}
	for n := 0; n < actVisible && n+g.activities.first < len(rows); n++ {
		keys = append(keys, 20+n)
	}
	for _, h := range keys {
		if g.actRect(h).contains(i.mx, i.my) {
			return h
		}
	}
	return 0
}
func (g *Game) actPaint(rows []int) {
	v := &g.activities
	g.actNormalize(len(rows))
	v.painted = false
	if len(rows) == 0 {
		return
	}
	item := rows[v.row]
	if g.menu == care {
		v.species = item
		v.collection = activities.CollectQuote(&g.state, item)
	} else {
		want := [...]int{1, 5, farm.InventoryLimit}[v.amount]
		v.transfer = activities.ChestQuote(&g.state, item, want, v.deposit)
		if v.armed && v.review != v.transfer {
			v.armed = false
			v.result = g.tr("Counts changed; review again.", "Số lượng đã đổi; hãy xem lại.")
		}
	}
	v.painted = v.neutral
}
func (g *Game) actReset() { g.activityClear(); g.activities.result = ""; g.pressedButton = 0 }
func (g *Game) activityInput(i input) error {
	v := &g.activities
	if g.menu == care && i.openRehome {
		if !i.collect && !i.ok && !i.interact && !i.confirm && !i.click && !i.mouseHold && !i.up && !i.down && i.roll == 0 {
			sp := g.activities.species
			g.actReset()
			g.openRehome(sp)
		}
		return nil
	}
	if i.back || i.pause || (g.menu == chest && i.openChest) || (g.menu == care && i.openCare) {
		g.activityClear()
		g.enter(playing)
		return nil
	}
	if i.save || i.load || i.guide || i.z {
		g.actReset()
		return nil
	}
	if (i.click && i.release) || ((i.click || i.release || i.mouseHold) && (i.ok || i.interact || i.collect || i.nav || i.up || i.down || i.batchEdge || i.sourceToggle || i.filter || i.roll != 0)) {
		g.actReset()
		return nil
	}
	rows := g.activityRows()
	g.actNormalize(len(rows))
	hit := 0
	if i.click || i.release {
		h := g.actHit(i, rows)
		if i.click {
			v.pressValid = v.painted
			v.pressT = v.transfer
			v.pressC = v.collection
		}
		if !g.clickButton(i, h) {
			return nil
		}
		if h == actDo || h == actConfirm {
			if !v.pressValid || (g.menu == chest && v.pressT != v.transfer) || (g.menu == care && v.pressC != v.collection) {
				g.actReset()
				return nil
			}
		}
		hit = h
	}
	if g.menu == chest && i.openPantry {
		if !v.armed && !i.openPrep && !i.ok && !i.interact && !i.confirm && !i.mouseHold && !i.click && !i.release && !i.padHeld {
			g.actReset()
			g.pantryOpen(false)
		}
		return nil
	}
	if g.menu == chest && (i.openPrep || hit == actPrep) {
		if !v.armed && !i.ok && !i.interact && !i.confirm && !i.mouseHold && !i.padHeld {
			g.actReset()
			g.planOpenPrepFromChest()
		}
		return nil
	}
	if g.menu == care && hit == actRehome {
		sp := g.activities.species
		g.actReset()
		g.openRehome(sp)
		return nil
	}
	if hit == actBack {
		g.actReset()
		g.enter(playing)
		return nil
	}
	if hit >= 20 {
		v.row = v.first + hit - 20
		g.actReset()
		return nil
	}
	dir := 0
	if i.up != i.down {
		if i.up {
			dir = -1
		} else {
			dir = 1
		}
	}
	if i.roll != 0 {
		dir = i.roll
	}
	if hit == actPrev {
		dir = -1
	}
	if hit == actNext {
		dir = 1
	}
	if dir != 0 || (i.up && i.down) {
		v.row += dir
		g.actNormalize(len(rows))
		g.actReset()
		return nil
	}
	if g.menu == chest {
		if i.nav || hit == actDirection {
			v.deposit = !v.deposit
			v.row = 0
			v.first = 0
			g.actReset()
			return nil
		}
		if i.filter || hit == actFilter {
			v.filter = (v.filter + 1) % 5
			v.row = 0
			v.first = 0
			g.actReset()
			return nil
		}
		if i.sourceToggle || hit == actSource {
			v.sourceOnly = !v.sourceOnly
			v.row = 0
			v.first = 0
			g.actReset()
			return nil
		}
		if i.batchEdge || hit == actAmount {
			v.amount = (v.amount + 1) % 3
			g.actReset()
			return nil
		}
	}
	cmd := i.collect || hit == actDo
	if g.menu == chest {
		cmd = i.ok || i.interact || hit == actDo || hit == actConfirm
	}
	if !cmd {
		if !i.confirm && !i.padHeld && !i.mouseHold && i.dx == 0 && i.dy == 0 {
			v.neutral = true
		} else if i.dx != 0 || i.dy != 0 {
			g.actReset()
		}
		return nil
	}
	if !v.painted || len(rows) == 0 {
		return nil
	}
	if g.menu == care {
		q := v.collection
		g.actReset()
		if q.Status == activities.Ready && activities.CollectApply(&g.state, q) {
			v.result = fmt.Sprintf(g.tr("Collected %d; %d remain ready.", "Đã lấy %d; còn %d có thể thu."), q.Fit, q.Left)
		} else {
			v.result = g.tr("No partial pickup made.", "Chưa thu một phần.")
		}
		return nil
	}
	q := v.transfer
	if q.Status != activities.Ready || q.Amount < 1 {
		return nil
	}
	if q.Deposit && q.Impact.Risky() && !v.armed {
		if hit == actConfirm {
			return nil
		}
		v.review = q
		v.armed = true
		v.neutral = false
		v.painted = false
		v.result = g.tr("Check both balances, then confirm.", "Kiểm tra hai số dư rồi xác nhận.")
		return nil
	}
	if q.Deposit && q.Impact.Risky() && (q != v.review || hit == actDo) {
		return nil
	}
	g.actReset()
	if activities.ChestApply(&g.state, q) {
		v.result = fmt.Sprintf(g.tr("Moved %d × %s.", "Đã chuyển %d × %s."), q.Amount, g.item(q.Item))
	} else {
		v.result = g.tr("Counts changed. Nothing moved.", "Số lượng đã đổi. Không chuyển đồ.")
	}
	return nil
}

func (g *Game) penName(n int) string {
	return [...]string{"", g.tr("Chickens", "Gà"), g.tr("Ducks", "Vịt"), g.tr("Cows", "Bò"), g.tr("Sheep", "Cừu"), g.tr("Bees", "Ong")}[min(5, max(0, n))]
}
func (g *Game) actStatus(a activities.Status) string {
	switch a {
	case activities.Remote:
		return g.tr("Stand next to this location.", "Hãy đến gần vị trí này.")
	case activities.Locked:
		return g.tr("This enclosure is locked.", "Chuồng chưa mở khóa.")
	case activities.SourceEmpty:
		return g.tr("Nothing available to move.", "Không có gì để chuyển.")
	case activities.AllFit:
		return g.tr("All fit: close and use E / Shift+E.", "Đủ chỗ: đóng rồi dùng E / Shift+E.")
	case activities.Full:
		return g.tr("No room at the destination.", "Nơi nhận không còn chỗ.")
	case activities.Ready:
		return g.tr("Ready", "Sẵn sàng")
	}
	return g.tr("Unavailable", "Không khả dụng")
}
func (g *Game) drawActivity(s *ebiten.Image) {
	v := &g.activities
	rows := g.activityRows()
	g.actPaint(rows)
	x := float64(g.w/2 - 350)
	y := 86.
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{30, 40, 33, 145})
	fill(s, x+4, y+5, 700, 431, rgb{30, 42, 31, 150})
	fill(s, x, y, 700, 431, cream)
	border(s, x, y, 700, 431, 3, deep)
	fill(s, x+15, y+15, 4, 35, gold)
	badge := g.tr("FARMHOUSE   /   STORAGE", "NHÀ NÔNG   /   KHO")
	title := g.tr("Farmhouse chest", "Rương cạnh nhà")
	if g.menu == care {
		badge = g.tr("FARM   /   ENCLOSURES", "NÔNG TRẠI   /   CHUỒNG")
		title = g.tr("Animal care", "Chăm vật nuôi")
	}
	g.label(s, x+28, y+10, badge, 11, wood)
	g.label(s, x+28, y+25, title, 22, deep)
	btn := func(h int, str string, on bool) {
		r := g.actRect(h)
		c, t := trackDark, deep
		if on {
			c, t = deep, cream
		}
		fill(s, float64(r.x), float64(r.y), float64(r.w), float64(r.h), c)
		g.fitLabel(s, float64(r.x+7), float64(r.y+(r.h-17)/2), float64(r.w-14), str, 14, t)
	}
	btn(actBack, g.tr("Back", "Quay lại"), false)
	if g.menu == chest {
		direction := g.tr("Bag → chest", "Túi → rương")
		if !v.deposit {
			direction = g.tr("Chest → bag", "Rương → túi")
		}
		btn(actDirection, direction, false)
		cats := [...]string{g.tr("All", "Tất cả"), g.tr("Supplies", "Vật tư"), g.tr("Crops", "Nông sản"), g.tr("Livestock", "Vật nuôi"), g.tr("Artisan", "Chế biến")}
		btn(actFilter, cats[v.filter], false)
		scope := g.tr("Show: bag + chest", "Hiện: túi + rương")
		if v.sourceOnly {
			scope = g.tr("Show: source stock", "Hiện: có ở nguồn")
		}
		btn(actSource, scope, false)
		prep := g.tr("P: field prep", "P: chuẩn bị ruộng")
		if g.activePad {
			prep = g.tr("R3: field prep", "R3: chuẩn bị ruộng")
		}
		btn(actPrep, prep, !v.armed)
	} else {
		g.label(s, x+24, y+68, g.tr("Choose an enclosure", "Chọn chuồng"), 15, wood)
	}
	for n := 0; n < actVisible && v.first+n < len(rows); n++ {
		id := rows[v.first+n]
		txt := g.penName(id)
		if g.menu == chest {
			txt = g.item(id)
		}
		btn(20+n, txt, v.first+n == v.row)
	}
	if len(rows) > actVisible {
		btn(actPrev, g.tr("Prev", "Trước"), false)
		btn(actNext, g.tr("Next", "Tiếp"), false)
	}
	if len(rows) == 0 {
		g.label(s, x+28, y+112, g.tr("No matching stock.", "Không có đồ phù hợp."), 16, wood)
	} else if g.menu == chest {
		q := v.transfer
		g.fitLabel(s, x+337, y+68, 327, g.item(q.Item), 20, deep)
		g.label(s, x+337, y+111, fmt.Sprintf(g.tr("Bag:    %d → %d", "Túi:       %d → %d"), q.Bag, q.BagAfter), 17, deep)
		g.label(s, x+337, y+143, fmt.Sprintf(g.tr("Chest:  %d → %d", "Rương:  %d → %d"), q.Chest, q.ChestAfter), 17, deep)
		g.fitLabel(s, x+337, y+181, 327, g.actStatus(q.Status), 14, wood)
		if q.Impact.Risky() {
			warning := fmt.Sprintf(g.tr("Orders at risk: %d • joint: %d", "Đơn bị ảnh hưởng: %d • giao cùng: %d"), q.Impact.NPCLost, q.Impact.JointLost)
			if q.Impact.CourierLost {
				warning += g.tr(" • Courier", " • đơn vận chuyển")
			}
			g.fitLabel(s, x+337, y+202, 327, warning, 14, clay)
		}
		label := [...]string{"1", "5", g.tr("Max", "Tối đa")}[v.amount]
		btn(actAmount, g.tr("Amount: ", "Số lượng: ")+label, false)
		act := g.tr("Withdraw", "Lấy ra")
		if v.deposit {
			act = g.tr("Deposit", "Gửi vào rương")
			if q.Impact.Risky() {
				act = g.tr("Review order impact", "Xem đơn bị ảnh hưởng")
			}
		}
		btn(actDo, fmt.Sprintf("%s  ×%d", act, q.Amount), q.Status == activities.Ready && !v.armed)
		if v.armed {
			btn(actConfirm, g.tr("Confirm deposit", "Xác nhận gửi"), true)
		}
	} else {
		q := v.collection
		g.label(s, x+337, y+70, g.penName(q.Species), 21, deep)
		g.label(s, x+337, y+112, fmt.Sprintf(g.tr("Ready: %d    Fit: %d    Left: %d", "Sẵn sàng: %d    Có chỗ: %d    Còn: %d"), q.Ready, q.Fit, q.Left), 17, deep)
		if q.Product > 0 {
			g.fitLabel(s, x+337, y+147, 327, fmt.Sprintf(g.tr("Room · %s: %d    Fertilizer: %d", "Chỗ · %s: %d    Phân bón: %d"), g.item(q.Product), q.ProductRoom, q.FertilizerRoom), 14, wood)
		}
		g.fitLabel(s, x+337, y+191, 327, g.actStatus(q.Status), 15, deep)
		lbl := g.tr("H: rehome animals", "H: chuyển vật nuôi")
		if g.activePad {
			lbl = g.tr("RT+Y: rehome animals", "RT+Y: chuyển vật nuôi")
		}
		btn(actRehome, lbl, false)
		if q.Status == activities.Ready {
			btn(actDo, fmt.Sprintf(g.tr("Pick up %d • leave %d ready", "Thu %d • để lại %d"), q.Fit, q.Left), true)
		}
	}
	fill(s, x+18, y+365, 664, 1, trackDark)
	g.fitLabel(s, x+24, y+371, 648, v.result, 14, deep)
	hint := g.tr("↑↓ Item   Tab Direction   X Amount   F Filter   V Stock   Enter Act   Esc Back", "↑↓ Món   Tab Đổi chiều   X Số lượng   F Lọc   V Nguồn   Enter Chọn   Esc Đóng")
	if g.activePad {
		hint = g.tr("D-pad ↑↓ Item  ←→ Direction   Y Amount   X Filter   View Stock   A Confirm   B Back", "D-pad ↑↓ Món  ←→ Đổi chiều   Y Số lượng   X Lọc   View Nguồn   A Xác nhận   B Đóng")
	}
	if g.menu == care {
		hint = g.tr("↑↓ Choose a pen   G Partial pickup   Esc Back", "↑↓ Chọn chuồng   G Thu một phần   Esc Đóng")
		if g.activePad {
			hint = g.tr("D-pad: choose a pen    R3: partial pickup    B: back", "D-pad: chọn chuồng    R3: thu một phần    B: đóng")
		}
	}
	g.fitLabel(s, x+24, y+402, 650, hint, 13, deep)
}
