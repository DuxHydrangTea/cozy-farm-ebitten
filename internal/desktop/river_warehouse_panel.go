package desktop

import (
	"fmt"
	"math"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type riverWarehousePanel struct {
	open                                 bool
	owner                                *r.State
	index                                int
	foot                                 r.Cell
	player                               world.Vec // closed if the avatar relocates while a modal is open
	subRow, subCol                       int
	id                                   uint64
	direction                            r.WarehouseAction
	filter, page, amount, focus, pressed int
	pressedKey                           string
	selected                             r.FarmItem
	ticket                               *r.WarehouseTicket
	message                              string
}

const (
	whClose = iota + 200
	whDeposit
	whWithdraw
	whWood
	whUpgrade
	whPrev
	whNext
	whOne
	whFive
	whMax
	whMinus
	whPlus
	whPreview
	whCancel
	whConfirm
	whFilter   = 230
	whRow      = 240
	whPageSize = 4
)

var warehouseFilters = []string{"Tất cả", "Hạt giống", "Nông sản", "Chế biến", "Nguyên liệu", "Khác"}

func (p *riverWarehousePanel) cancel() {
	if p.ticket != nil {
		p.ticket.Cancel()
		p.ticket = nil
	}
	p.pressed, p.pressedKey = 0, ""
}
func (g *riverGame) warehousePanelValid() bool {
	p := &g.warehousePanel
	if !p.open || g.s == nil || p.owner != g.s || p.player != g.s.Player || p.index < 0 || p.index >= len(g.s.Objects) {
		return false
	}
	if _, ok := g.s.InventoryShedRef(p.index); !ok {
		return false
	}
	o := g.s.Objects[p.index]
	v := g.s.WarehouseView(p.index)
	return o.Kind == r.Shed && o.Foot == p.foot && o.SubRow == p.subRow && o.SubCol == p.subCol && v.ID == p.id && v.Near
}
func (g *riverGame) openWarehousePanel(i int) bool {
	if g.s == nil || i < 0 || i >= len(g.s.Objects) || g.s.Objects[i].Kind != r.Shed || !g.s.WarehouseView(i).Near {
		return false
	}
	if _, ok := g.s.InventoryShedRef(i); !ok {
		return false
	}
	g.warehousePanel.cancel()
	o := g.s.Objects[i]
	g.warehousePanel = riverWarehousePanel{open: true, owner: g.s, index: i, foot: o.Foot, player: g.s.Player, subRow: o.SubRow, subCol: o.SubCol, id: g.s.WarehouseView(i).ID, direction: r.WarehouseDeposit, selected: -1, amount: 1, focus: whDeposit}
	g.warehouseSelectFirst()
	g.velocity = world.Vec{}
	g.held, g.pressedHUD, g.armedHUD = 0, 0, 0
	g.mouseWorld, g.pointer = false, false
	return true
}
func (g *riverGame) closeWarehousePanel() {
	g.warehousePanel.cancel()
	g.warehousePanel = riverWarehousePanel{}
	g.held, g.pressedHUD, g.armedHUD = 0, 0, 0
	g.mouseWorld, g.pointer = false, false
}
func (g *riverGame) interruptWarehouseInput() {
	p := &g.warehousePanel
	if !p.open {
		return
	}
	if p.ticket != nil {
		p.message = "Đã hủy xác nhận. Hãy xem trước lại."
	}
	p.cancel()
	p.focus = whClose
}
func warehouseCategory(id r.FarmItem) int {
	for _, c := range r.Crops() {
		if id == r.SeedItem(c) {
			return 1
		}
		if id == r.ProduceItem(c) {
			return 2
		}
	}
	switch id {
	case r.EggItem, r.MilkItem, r.CommonFishItem, r.RiverFishItem, r.RareFishItem, r.HoneyItem:
		return 2
	case r.FlourItem, r.CheeseItem, r.BerryJamItem, r.FruitJuiceItem, r.OmeletteItem, r.BreadItem, r.SaladItem, r.CookedFishItem, r.FruitTartItem:
		return 3
	case r.StoneItem, r.OreItem:
		return 4
	default:
		return 5
	}
}
func (g *riverGame) warehouseItems() []r.FarmItem {
	p := &g.warehousePanel
	if g.s == nil {
		return nil
	}
	var items []r.FarmItem
	for id := r.FarmItem(0); id < r.FarmItemCount; id++ {
		n := g.s.BagQty(id)
		if p.direction == r.WarehouseWithdraw {
			n = g.s.WarehouseQty(id)
		}
		if n > 0 && (p.filter == 0 || p.filter == warehouseCategory(id)) {
			items = append(items, id)
		}
	}
	return items
}
func warehousePageCount(n int) int { return max(1, (n+whPageSize-1)/whPageSize) }
func (g *riverGame) warehouseRows() []r.FarmItem {
	items := g.warehouseItems()
	page := max(0, min(g.warehousePanel.page, warehousePageCount(len(items))-1))
	from := min(len(items), page*whPageSize)
	return items[from:min(len(items), from+whPageSize)]
}
func (g *riverGame) warehouseSelectFirst() {
	p := &g.warehousePanel
	p.page = max(0, min(p.page, warehousePageCount(len(g.warehouseItems()))-1))
	p.selected = -1
	if rows := g.warehouseRows(); len(rows) > 0 {
		p.selected = rows[0]
	}
	p.amount = 1
}
func (g *riverGame) warehouseMax() int {
	p := &g.warehousePanel
	if p.selected < 0 || !g.warehousePanelValid() {
		return 0
	}
	if p.direction == r.WarehouseWithdraw {
		return g.s.WarehouseMaxWithdraw(p.index, p.selected)
	}
	return g.s.WarehouseMaxDeposit(p.index, p.selected)
}
func (g *riverGame) warehouseRefreshSelection() {
	p := &g.warehousePanel
	p.page = max(0, min(p.page, warehousePageCount(len(g.warehouseItems()))-1))
	if p.ticket != nil {
		return
	}
	for _, id := range g.warehouseRows() {
		if id == p.selected {
			return
		}
	}
	g.warehouseSelectFirst()
}
func warehouseReason(q r.WarehouseQuote) string {
	switch q.Reason {
	case r.WarehouseFar:
		return "Đến đúng cửa kho."
	case r.WarehouseFull:
		return "Kho không đủ chỗ."
	case r.WarehouseBag:
		return "Túi không đủ hàng hoặc chỗ."
	case r.WarehouseFunds:
		return "Không đủ xu."
	case r.WarehouseMaterials:
		return "Thiếu gỗ hoặc đá."
	case r.WarehouseMaxTier:
		return "Đã đạt cấp tối đa."
	case r.WarehouseCounterLimit:
		return "Không thể ghi thêm giao dịch."
	default:
		return "Giao dịch không còn hợp lệ."
	}
}
func warehouseSlots(n int, caps ...int) int {
	limit := r.StackLimit
	if len(caps) > 0 && caps[0] > 0 {
		limit = caps[0]
	}
	if n <= 0 {
		return 0
	}
	return 1 + (n-1)/limit
}
func (g *riverGame) warehouseButtons() []farmButton {
	p := &g.warehousePanel
	pending := p.ticket != nil
	m := g.warehouseMax()
	pages := warehousePageCount(len(g.warehouseItems()))
	pg := max(0, min(p.page, pages-1))
	q := g.s.QuoteWarehouseAction(p.index, r.WarehouseUpgrade, -1, 0)
	a := []farmButton{
		{whClose, box{1081, 67, 94, 44}, "Đóng", !pending},
		{whDeposit, box{105, 159, 252, 44}, "Gửi từ túi", !pending},
		{whWithdraw, box{365, 159, 252, 44}, "Rút từ kho", !pending},
		{whWood, box{868, 159, 306, 44}, "Gỗ tại kho này · riêng", !pending},
		{whUpgrade, box{624, 159, 236, 44}, "Nâng cấp kho", !pending && q.Enabled},
		{whPrev, box{118, 537, 136, 44}, "Trang trước", !pending && pg > 0},
		{whNext, box{589, 537, 136, 44}, "Trang sau", !pending && pg+1 < pages},
	}
	for i, label := range warehouseFilters {
		a = append(a, farmButton{whFilter + i, box{116 + 102*i, 224, 98, 44}, label, !pending})
	}
	for i := range g.warehouseRows() {
		a = append(a, farmButton{whRow + i, box{116, 300 + 54*i, 612, 49}, "", !pending})
	}
	if pending {
		label := "Xác nhận gửi"
		if p.ticket.Quote().Action == r.WarehouseWithdraw {
			label = "Xác nhận rút"
		}
		if p.ticket.Quote().Action == r.WarehouseUpgrade {
			label = "Xác nhận nâng"
		}
		return append(a, farmButton{whCancel, box{765, 529, 181, 46}, "Hủy", true}, farmButton{whConfirm, box{954, 529, 206, 46}, label, true})
	}
	label := "Xem trước · Gửi "
	if p.direction == r.WarehouseWithdraw {
		label = "Xem trước · Rút "
	}
	return append(a,
		farmButton{whOne, box{765, 386, 76, 44}, "1", m >= 1},
		farmButton{whFive, box{849, 386, 76, 44}, "5", m >= 5},
		farmButton{whMax, box{933, 386, 227, 44}, fmt.Sprintf("Tối đa %d", m), m > 0},
		farmButton{whMinus, box{765, 442, 63, 44}, "-", p.amount > 1 && m > 0},
		farmButton{whPlus, box{1097, 442, 63, 44}, "+", p.amount < m},
		farmButton{whPreview, box{765, 529, 395, 46}, label + fmt.Sprint(p.amount), p.amount > 0 && p.amount <= m})
}
func (g *riverGame) warehouseHit(x, y int) int {
	if !g.warehousePanelValid() {
		return 0
	}
	for _, b := range g.warehouseButtons() {
		if b.enabled && b.b.contains(x, y) {
			return b.id
		}
	}
	return 0
}
func (g *riverGame) warehousePointerKey(id int) string {
	p := &g.warehousePanel
	var item r.FarmItem = -1
	rows := g.warehouseRows()
	if id >= whRow && id < whRow+len(rows) {
		item = rows[id-whRow]
	}
	var q r.WarehouseQuote
	if p.ticket != nil {
		q = p.ticket.Quote()
	} else {
		q = g.s.QuoteWarehouseAction(p.index, p.direction, p.selected, p.amount)
	}
	return fmt.Sprintf("%d/%d/%d/%d/%d/%d/%v/%+v/%d/%d/%v", id, p.direction, p.filter, p.page, p.selected, item, p.ticket != nil, q, g.warehouseMax(), p.amount, rows)
}
func (g *riverGame) warehousePage(delta int) {
	p := &g.warehousePanel
	pending := p.ticket != nil
	p.cancel()
	p.page = max(0, min(p.page+delta, warehousePageCount(len(g.warehouseItems()))-1))
	g.warehouseSelectFirst()
	p.message = ""
	if pending {
		p.message = "Đã hủy xác nhận; chưa thực hiện."
	}
	p.focus = whDeposit
	if delta < 0 && p.page > 0 {
		p.focus = whPrev
	}
	if delta > 0 && p.page+1 < warehousePageCount(len(g.warehouseItems())) {
		p.focus = whNext
	}
}
func (g *riverGame) warehouseDirection(action r.WarehouseAction) {
	p := &g.warehousePanel
	pending := p.ticket != nil
	p.cancel()
	p.direction = action
	p.page = 0
	p.message = ""
	if pending {
		p.message = "Đã hủy xác nhận; chưa thực hiện."
	}
	g.warehouseSelectFirst()
	if action == r.WarehouseWithdraw {
		p.focus = whWithdraw
	} else {
		p.focus = whDeposit
	}
}
func (g *riverGame) activateWarehouse(id int) {
	p := &g.warehousePanel
	if !g.warehousePanelValid() {
		g.closeWarehousePanel()
		return
	}
	enabled := false
	for _, b := range g.warehouseButtons() {
		if b.id == id && b.enabled {
			enabled = true
			break
		}
	}
	if !enabled {
		return
	}
	p.pressed, p.pressedKey = 0, ""
	p.focus = id
	if id == whClose {
		g.closeWarehousePanel()
		return
	}
	if p.ticket != nil {
		if id == whCancel {
			p.cancel()
			p.focus = whClose
			p.message = "Đã hủy. Không chuyển đồ hoặc thu phí."
			return
		}
		if id != whConfirm {
			return
		}
		ticket := p.ticket
		p.ticket = nil
		q, err := g.s.CommitWarehouseAction(ticket)
		if err != nil {
			p.message = "Bản xem trước đã đổi. Chưa thực hiện; hãy xem trước lại."
		} else {
			p.id = g.s.WarehouseView(p.index).ID
			switch q.Action {
			case r.WarehouseDeposit:
				p.message = fmt.Sprintf("Đã cất %d %s.", q.Quantity, q.Item.Name())
			case r.WarehouseWithdraw:
				p.message = fmt.Sprintf("Đã rút %d %s.", q.Quantity, q.Item.Name())
			case r.WarehouseUpgrade:
				p.message = fmt.Sprintf("Kho cấp %d · Sức chứa chung %d ô.", q.NewLevel, q.AfterCap)
			}
		}
		g.warehouseRefreshSelection()
		p.amount = min(max(1, p.amount), max(1, g.warehouseMax()))
		p.focus = whClose
		return
	}
	p.message = ""
	switch {
	case id == whWood:
		idx := p.index
		ref, ok := g.s.InventoryShedRef(idx)
		if !ok {
			return
		}
		g.closeWarehousePanel()
		g.openRiverShed(ref)
	case id == whDeposit:
		g.warehouseDirection(r.WarehouseDeposit)
	case id == whWithdraw:
		g.warehouseDirection(r.WarehouseWithdraw)
	case id == whPrev:
		g.warehousePage(-1)
	case id == whNext:
		g.warehousePage(1)
	case id >= whFilter && id < whFilter+len(warehouseFilters):
		p.cancel()
		p.filter = id - whFilter
		p.page = 0
		g.warehouseSelectFirst()
		p.focus = id
	case id >= whRow && id < whRow+whPageSize:
		rows := g.warehouseRows()
		if id-whRow < len(rows) {
			p.selected = rows[id-whRow]
			p.amount = 1
		}
	case id == whOne:
		p.amount = 1
	case id == whFive:
		p.amount = 5
	case id == whMax:
		p.amount = g.warehouseMax()
	case id == whMinus:
		p.amount--
	case id == whPlus:
		p.amount++
	case id == whPreview || id == whUpgrade:
		a, item, n := p.direction, p.selected, p.amount
		if id == whUpgrade {
			a, item, n = r.WarehouseUpgrade, -1, 0
		}
		ticket, err := g.s.BeginWarehouseAction(p.index, a, item, n)
		if err != nil {
			p.message = warehouseReason(g.s.QuoteWarehouseAction(p.index, a, item, n))
			return
		}
		p.ticket = ticket
		p.focus = whCancel
	}
}
func (g *riverGame) warehouseNavigate(dx, dy int) {
	p := &g.warehousePanel
	p.pressed, p.pressedKey = 0, ""
	buttons := g.warehouseButtons()
	var a farmButton
	for _, b := range buttons {
		if b.id == p.focus && b.enabled {
			a = b
			break
		}
	}
	if a.id == 0 {
		if p.ticket != nil {
			p.focus = whCancel
		} else {
			p.focus = whClose
		}
		return
	}
	best := math.Inf(1)
	for _, b := range buttons {
		if !b.enabled || b.id == a.id {
			continue
		}
		x := float64(b.b.x + b.b.w/2 - a.b.x - a.b.w/2)
		y := float64(b.b.y + b.b.h/2 - a.b.y - a.b.h/2)
		along := x*float64(dx) + y*float64(dy)
		if along <= 0 {
			continue
		}
		score := along + math.Abs(x*float64(dy)-y*float64(dx))*3
		if score < best {
			best = score
			p.focus = b.id
		}
	}
}
func (g *riverGame) updateWarehousePanel() {
	p := &g.warehousePanel
	if !g.warehousePanelValid() {
		g.closeWarehousePanel()
		return
	}
	g.velocity = world.Vec{}
	if !e.IsFocused() {
		g.interruptWarehouseInput()
		return
	}
	key := inpututil.IsKeyJustPressed
	if key(e.KeyF5) {
		g.interruptWarehouseInput()
		return
	}
	if key(e.KeyEscape) || farmPadTap(e.StandardGamepadButtonRightRight) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight) {
		if p.ticket != nil {
			g.activateWarehouse(whCancel)
		} else {
			g.closeWarehousePanel()
		}
		return
	}
	if key(e.KeyTab) || farmPadTap(e.StandardGamepadButtonRightTop) {
		if p.direction == r.WarehouseDeposit {
			g.warehouseDirection(r.WarehouseWithdraw)
		} else {
			g.warehouseDirection(r.WarehouseDeposit)
		}
		return
	}
	if key(e.KeyPageUp) || farmPadTap(e.StandardGamepadButtonFrontTopLeft) {
		g.warehousePage(-1)
		return
	}
	if key(e.KeyPageDown) || farmPadTap(e.StandardGamepadButtonFrontTopRight) {
		g.warehousePage(1)
		return
	}
	g.warehouseRefreshSelection()
	for _, v := range []struct {
		k    e.Key
		b    e.StandardGamepadButton
		x, y int
	}{{e.KeyArrowLeft, e.StandardGamepadButtonLeftLeft, -1, 0}, {e.KeyArrowRight, e.StandardGamepadButtonLeftRight, 1, 0}, {e.KeyArrowUp, e.StandardGamepadButtonLeftTop, 0, -1}, {e.KeyArrowDown, e.StandardGamepadButtonLeftBottom, 0, 1}} {
		if key(v.k) || farmPadTap(v.b) {
			g.warehouseNavigate(v.x, v.y)
			return
		}
	}
	if key(e.KeyEnter) || key(e.KeySpace) || farmPadTap(e.StandardGamepadButtonRightBottom) {
		g.activateWarehouse(p.focus)
		return
	}
	x, y := e.CursorPosition()
	hit := g.warehouseHit(x, y)
	if inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft) {
		p.pressed = hit
		p.pressedKey = g.warehousePointerKey(hit)
	}
	if inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft) {
		prev, k := p.pressed, p.pressedKey
		p.pressed, p.pressedKey = 0, ""
		if prev != 0 && prev == hit && k == g.warehousePointerKey(hit) {
			g.activateWarehouse(hit)
		}
	}
}

func (g *riverGame) drawWarehousePanel(dst *e.Image) {
	p := &g.warehousePanel
	if !g.warehousePanelValid() {
		return
	}
	s, u := g.s, g.ui
	v := s.WarehouseView(p.index)
	bag := s.BagSpace(p.selected)
	pending := p.ticket != nil
	rows := g.warehouseRows()
	pages := warehousePageCount(len(g.warehouseItems()))
	page := max(0, min(p.page, pages-1))
	fill(dst, 0, 0, 1280, 720, rgb{10, 24, 18, 180})
	fill(dst, 77, 48, 1126, 624, farmCream)
	border(dst, 77, 48, 1126, 624, 4, bark)
	fill(dst, 89, 60, 1102, 58, farmGreen)
	u.fitLabel(dst, 105, 73, 305, "Kho hàng chung", 28, farmCream)
	u.fitLabel(dst, 440, 83, 210, fmt.Sprintf("Túi %d/%d ô", bag.UsedSlots, r.BagSlots), 20, farmCream)
	u.fitLabel(dst, 672, 83, 390, fmt.Sprintf("Kho chung %d/%d ô", v.Used, v.Capacity), 20, farmCream)
	u.fitLabel(dst, 105, 129, 620, fmt.Sprintf("Đang ở cửa kho · Kho này cấp %d · +%d ô", v.Level, r.WarehouseLevelCapacity(v.Level)), 20, farmGreen)
	u.fitLabel(dst, 842, 129, 332, fmt.Sprintf("Gỗ tại kho này: %d", v.StoredWood), 18, farmMuted)
	fill(dst, 105, 215, 635, 376, invField)
	border(dst, 105, 215, 635, 376, 1, farmLine)
	fill(dst, 751, 215, 423, 376, farmCream)
	border(dst, 751, 215, 423, 376, 1, farmLine)
	u.label(dst, 126, 279, "Vật phẩm", 17, farmMuted)
	u.center(dst, 559, 279, "Túi", 17, farmMuted)
	u.center(dst, 665, 279, "Kho", 17, farmMuted)
	for i, id := range rows {
		y := float64(300 + 54*i)
		bg := farmCream
		if id == p.selected {
			bg = rgb{235, 230, 179, 255}
		}
		fill(dst, 116, y, 612, 49, bg)
		border(dst, 116, y, 612, 49, 1, farmLine)
		if id == p.selected {
			fill(dst, 120, y+3, 4, 43, farmGreen)
		}
		if !pending && p.focus == whRow+i {
			border(dst, 118, y+2, 608, 45, 3, bark)
		}
		g.farmIcon(dst, id, 143, y+24)
		u.fitLabel(dst, 172, y+12, 326, id.Name(), 19, bark)
		u.center(dst, 559, y+12, fmt.Sprint(s.BagQty(id)), 19, bark)
		u.center(dst, 665, y+12, fmt.Sprint(s.WarehouseQty(id)), 19, bark)
	}
	if len(rows) == 0 {
		u.fitLabel(dst, 132, 330, 568, "Không có vật phẩm phù hợp.", 20, farmMuted)
	}
	u.center(dst, 425, 548, fmt.Sprintf("Trang %d / %d", page+1, pages), 18, bark)
	if pending && p.ticket.Quote().Action == r.WarehouseUpgrade {
		q := p.ticket.Quote()
		u.fitLabel(dst, 771, 236, 380, fmt.Sprintf("Nâng cấp %d -> %d", q.Level, q.NewLevel), 25, bark)
		u.fitLabel(dst, 771, 278, 380, fmt.Sprintf("Chi phí: %d xu · %d gỗ · %d đá", q.Cost.Coins, q.Cost.Wood, q.Cost.Stone), 18, bark)
		u.fitLabel(dst, 771, 314, 380, fmt.Sprintf("Xu: %d -> %d", q.Coins, q.Coins-q.Cost.Coins), 19, bark)
		u.fitLabel(dst, 771, 346, 380, fmt.Sprintf("Gỗ: %d -> %d · Đá: %d -> %d", q.Wood, q.Wood-q.Cost.Wood, q.Stone, q.Stone-q.Cost.Stone), 18, bark)
		u.fitLabel(dst, 771, 386, 380, fmt.Sprintf("Kho chung: %d -> %d ô", q.BeforeCap, q.AfterCap), 20, farmGreen)
		u.fitLabel(dst, 771, 423, 380, fmt.Sprintf("Kho này: %d -> %d ô", r.WarehouseLevelCapacity(q.Level), r.WarehouseLevelCapacity(q.NewLevel)), 19, bark)
		u.fitLabel(dst, 771, 463, 380, "Xác nhận tại đúng cửa kho.", 18, farmMuted)
	} else if p.selected >= 0 {
		g.farmIcon(dst, p.selected, 788, 250)
		u.fitLabel(dst, 817, 236, 343, p.selected.Name(), 25, bark)
		u.fitLabel(dst, 771, 276, 380, fmt.Sprintf("Trong túi: %d · Trong kho: %d", s.BagQty(p.selected), s.WarehouseQty(p.selected)), 19, bark)
		if pending {
			q := p.ticket.Quote()
			label := "Gửi"
			if q.Action == r.WarehouseWithdraw {
				label = "Rút"
			}
			fill(dst, 765, 309, 395, 58, invField)
			border(dst, 765, 309, 395, 58, 1, farmLine)
			u.fitLabel(dst, 776, 316, 373, fmt.Sprintf("%s %d %s · Không mất phí", label, q.Quantity, q.Item.Name()), 18, farmGreen)
			u.label(dst, 776, 342, "Kho chung, không kho gỗ.", 17, farmMuted)
			bagAfter := bag.UsedSlots - warehouseSlots(q.Bag, s.ItemStackLimit(q.Item)) + warehouseSlots(q.BagAfter, s.ItemStackLimit(q.Item))
			u.fitLabel(dst, 771, 382, 380, fmt.Sprintf("Túi: %d -> %d món", q.Bag, q.BagAfter), 19, bark)
			u.fitLabel(dst, 771, 413, 380, fmt.Sprintf("Kho: %d -> %d món", q.Stored, q.StoredAfter), 19, bark)
			u.fitLabel(dst, 771, 444, 380, fmt.Sprintf("Túi: %d -> %d / %d ô", bag.UsedSlots, bagAfter, r.BagSlots), 17, bark)
			u.fitLabel(dst, 771, 475, 380, fmt.Sprintf("Kho chung: %d -> %d / %d ô", q.BeforeUsed, q.AfterUsed, q.BeforeCap), 18, bark)
		} else {
			m := g.warehouseMax()
			full := v.Free == 0
			if p.direction == r.WarehouseWithdraw {
				full = bag.UsedSlots >= r.BagSlots
			}
			if full {
				fill(dst, 765, 309, 395, 58, farmAmber)
				border(dst, 765, 309, 395, 58, 1, farmLine)
				label := "Kho đầy ô"
				if p.direction == r.WarehouseWithdraw {
					label = "Túi đầy ô"
				}
				u.fitLabel(dst, 776, 316, 373, label, 19, bark)
				msg := fmt.Sprintf("Cùng loại còn chuyển được %d.", m)
				u.fitLabel(dst, 776, 342, 373, msg, 18, bark)
			} else {
				u.fitLabel(dst, 771, 313, 380, fmt.Sprintf("Chuyển tối đa %d", m), 19, farmGreen)
				u.fitLabel(dst, 771, 342, 380, fmt.Sprintf("Mỗi ô chứa %d cùng loại.", s.ItemStackLimit(p.selected)), 18, farmMuted)
			}
			u.center(dst, 961, 453, fmt.Sprint(p.amount), 25, bark)
			g.drawWarehouseUpgradeSummary(dst)
		}
	} else {
		u.fitLabel(dst, 771, 236, 380, "Chưa chọn vật phẩm", 24, bark)
		u.fitLabel(dst, 771, 276, 380, "Chọn hàng tại túi hoặc kho chung.", 18, farmMuted)
		g.drawWarehouseUpgradeSummary(dst)
	}
	for _, b := range g.warehouseButtons() {
		if b.id >= whRow && b.id < whRow+whPageSize {
			continue
		}
		x, y, w, h := float64(b.b.x), float64(b.b.y), float64(b.b.w), float64(b.b.h)
		active := b.id == whDeposit && p.direction == r.WarehouseDeposit || b.id == whWithdraw && p.direction == r.WarehouseWithdraw || b.id == whFilter+p.filter
		primary := b.id == whPreview || b.id == whConfirm || active
		bg, fg := paper, bark
		if primary && b.enabled {
			bg, fg = farmGreen, farmCream
		}
		if !b.enabled {
			bg, fg = invField, farmMuted
		}
		fill(dst, x, y, w, h, bg)
		border(dst, x, y, w, h, 1, farmLine)
		if active {
			fill(dst, x+3, y+h-4, w-6, 3, farmAmber)
		}
		if b.enabled && p.focus == b.id {
			ring := bark
			if primary {
				ring = farmCream
			}
			border(dst, x+3, y+3, w-6, h-6, 3, ring)
		}
		size := 18.
		if b.id >= whFilter && b.id < whFilter+len(warehouseFilters) {
			size = 16
		}
		u.center(dst, x+w/2, y+(h-size)/2-2, b.label, size, fg)
	}
	msg := p.message
	if pending {
		msg = "Kiểm tra số lượng và chi phí. Hủy để giữ nguyên."
	}
	if msg == "" {
		msg = "Chỉ gửi/rút tại cửa kho; không tự tiêu, bán hoặc chế biến."
	}
	fill(dst, 105, 600, 1069, 32, farmGreen)
	u.fitLabel(dst, 118, 606, 1040, msg, 18, farmCream)
	u.fitLabel(dst, 105, 638, 1060, "Mũi tên / D-pad: chọn · Enter / A: dùng · PgUp/PgDn: trang · Esc / B: đóng", 18, farmMuted)
}

// Keep the offered price visible even if funds/materials block confirmation.
func (g *riverGame) drawWarehouseUpgradeSummary(dst *e.Image) {
	q := g.s.QuoteWarehouseAction(g.warehousePanel.index, r.WarehouseUpgrade, -1, 0)
	if q.NewLevel <= q.Level {
		g.ui.fitLabel(dst, 771, 495, 385, warehouseReason(q), 17, farmMuted)
		return
	}
	g.ui.fitLabel(dst, 771, 488, 385, fmt.Sprintf("Nâng: %d xu · %d gỗ · %d đá", q.Cost.Coins, q.Cost.Wood, q.Cost.Stone), 16, farmMuted)
	label := fmt.Sprintf("Kho: %d -> %d ô", q.BeforeCap, q.AfterCap)
	if !q.Enabled {
		label += " · " + warehouseReason(q)
	}
	g.ui.fitLabel(dst, 771, 505, 385, label, 16, farmMuted)
}
