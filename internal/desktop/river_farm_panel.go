package desktop

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"strings"
	"sync"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// The ledger is an overlay of the normal game, not a second world simulation.
// All mutations go through River's transactional API.
type farmView uint8

const (
	farmShipping farmView = iota
	farmShop
	farmWorkshop
	farmPen
	farmReceipt
	farmOrders
)

var farmTabs = [...]string{"Giao hàng", "Hạt giống", "Chế biến", "Chuồng nuôi", "Biên nhận", "Đơn khách"}

type shippingFilter uint8

const (
	shipAll shippingFilter = iota
	shipAvailable
	shipQueued
)

var shipFilterLabels = [...]string{"Tất cả", "Có thể gửi", "Trong giỏ"}

type riverFarmPanel struct {
	timedOpen                    bool
	timedFleetOpen               bool
	timedFleetPage               int
	timedKind, timedCrop         int
	timedStart                   *r.StationStartTicket
	timedCollect                 *r.StationCollectTicket
	timedCollectID               uint64
	timedEffects                 [4]timedWorkshopActionFX
	timedEffectCount             int
	open                         bool
	mode                         farmView
	shipFilter                   shippingFilter
	shipPressedItem              r.FarmItem
	shipNeedsChoice              bool
	workshopSize, orderSequence  int
	object, page, focus, pressed int
	item                         r.FarmItem
	pick, greenhouseCrop         r.Crop
	message                      string
	legacyStartArmed             bool
	confirm                      bool
	penRef                       r.PenRef
	penBound                     bool
	penTicket                    *r.PenActionTicket
	life                         riverLifeReview
	lifePressedID                int
	penQuotes                    [3]riverPenQuoteCache
	stall                        riverStallReview
	send                         riverShippingSendReview
}

const (
	fTab        = 10
	fCell       = 20
	fAct        = 40
	fPrev       = 51
	fNext       = 52
	fClose      = 53
	fShipFilter = 60
)

type farmButton struct {
	id      int
	b       box
	label   string
	enabled bool
}

var farmGreen = rgb{47, 77, 63, 255}
var farmMuted = rgb{83, 96, 80, 255}
var farmCream = rgb{249, 245, 224, 255}
var farmLine = rgb{169, 178, 148, 255}
var farmBlue = rgb{63, 138, 169, 255}
var farmAmber = rgb{243, 196, 112, 255}

func (g *riverGame) openFarmPanel(v farmView, object int) {
	g.farmPanel.cancelPenTicket()
	g.bindTimedWorkshopFeel()
	if v == farmPen && (object < 0 || object >= len(g.s.Objects) || !g.s.Objects[object].Kind.Pen()) {
		return
	}
	if g.inv.open {
		g.closeRiverInventory("")
	}
	g.cropPicker = false
	g.miningFeel.settle()
	g.farmPanel = riverFarmPanel{open: true, mode: v, object: object, focus: fCell, item: r.FarmItem(-1), pick: g.s.SelectedCrop}
	if object >= 0 {
		g.bindPanelPen(object)
	}
	if v == farmShop {
		g.farmPanel.page = int(g.s.SelectedCrop) / 8
	}
	g.held, g.pressedHUD, g.armedHUD = 0, 0, 0
	g.mouseWorld, g.pointer = false, false
	g.build = false
	g.farmSelectFirst()
	if v == farmShipping {
		items := g.farmGridItems()
		for i, id := range items {
			if g.s.ItemPrice(id) > 0 && (g.s.BagQty(id) > 0 || g.s.ShipQty(id) > 0) {
				g.selectShippingItem(items, i)
				break
			}
		}
	}
}
func (g *riverGame) farmSelectFirst() {
	p := &g.farmPanel
	p.confirm = false
	if p.mode == farmWorkshop || p.mode == farmPen {
		p.focus = fClose
		buttons := g.farmButtons()
		if p.mode == farmPen && slices.ContainsFunc(buttons, func(b farmButton) bool { return b.id == fAct+3 && b.enabled }) {
			p.focus = fAct + 3
			return
		}
		for _, b := range buttons {
			if b.id >= fAct && b.id < fPrev && b.enabled {
				p.focus = b.id
				break
			}
		}
		return
	}
	if p.mode == farmShop {
		p.focus = fCell + int(p.pick)%8
		return
	}
	if p.mode == farmOrders {
		p.focus, p.item = fTab+int(farmOrders), -1
		return
	}
	items := g.farmGridItems()
	if p.mode == farmShipping {
		g.selectShippingItem(items, p.page*8)
		return
	}
	if len(items) == 0 {
		p.focus = fTab + int(p.mode)
		p.item = -1
		return
	}
	p.page = min(p.page, (len(items)-1)/8)
	p.item = items[p.page*8]
	p.focus = fCell
}
func (g *riverGame) farmPouch() []r.FarmItem {
	var out []r.FarmItem
	for id := r.FarmItem(0); id < r.FarmItemCount; id++ {
		if g.s.BagQty(id) > 0 || g.s.ShipQty(id) > 0 {
			out = append(out, id)
		}
	}
	return out
}
func (g *riverGame) farmGridItems() []r.FarmItem {
	if g.farmPanel.mode != farmReceipt {
		items := g.farmPouch()
		if g.farmPanel.mode == farmShipping {
			switch g.farmPanel.shipFilter {
			case shipAvailable:
				return slices.DeleteFunc(items, func(id r.FarmItem) bool {
					return g.s.ItemPrice(id) <= 0 || g.s.BagQty(id) == 0
				})
			case shipQueued:
				return slices.DeleteFunc(items, func(id r.FarmItem) bool {
					return g.s.ShipQty(id) == 0
				})
			}
		}
		return items
	}
	var out []r.FarmItem
	if receipt := g.s.Economy.LatestReceipt; receipt != nil {
		for _, line := range receipt.Lines {
			out = append(out, line.Item)
		}
	}
	return out
}

func (g *riverGame) selectShippingItem(items []r.FarmItem, at int) {
	p := &g.farmPanel
	p.shipNeedsChoice = false
	if len(items) == 0 {
		p.page, p.item, p.focus = 0, -1, fShipFilter+int(p.shipFilter)
		return
	}
	at = max(0, min(at, len(items)-1))
	p.page, p.item, p.focus = at/8, items[at], fCell+at%8
}

func (g *riverGame) selectShippingFilter(filter shippingFilter) {
	p := &g.farmPanel
	item := p.item
	if p.shipFilter != filter || p.focus != fShipFilter+int(filter) || p.confirm {
		p.disarmPointer()
	}
	p.shipFilter = filter
	items := g.farmGridItems()
	g.selectShippingItem(items, slices.Index(items, item))
	p.focus = fShipFilter + int(filter)
	p.confirm, p.message = false, ""
}

func (g *riverGame) farmPenInfo() (r.Object, bool) {
	if i, ok := g.panelPenIndex(); ok {
		return g.s.Objects[i], true
	}
	return r.Object{}, false
}
func farmGoods(o r.Object) (int, int) {
	n := 0
	for _, a := range o.Herd {
		n += a.Goods
	}
	return n, o.LegacyGoods
}
func (g *riverGame) farmPageCount() int {
	switch g.farmPanel.mode {
	case farmShipping, farmReceipt:
		return max(1, (len(g.farmGridItems())+7)/8)
	case farmShop:
		return (len(r.Crops()) + 7) / 8
	case farmPen:
		if v, ok := g.panelPenStatus(); ok {
			n := max(v.LevelCapacity, v.HerdCount)
			size := g.penPanelPageSize()
			return max(1, (n+size-1)/size)
		}
	}
	return 1
}
func farmCellBox(i int) box       { return box{150 + (i%4)*144, 252 + (i/4)*103, 134, 94} }
func farmActionBox(i int) box     { return box{754 + (i%2)*174, 355 + (i/2)*51, 164, 44} }
func shippingFilterBox(i int) box { return box{151 + i*171, 220, 162, 27} }
func (g *riverGame) farmTabVisible(view farmView) bool {
	_, pen := g.farmPenInfo()
	return !(view == farmPen && !pen || view == farmOrders && pen)
}

func (g *riverGame) farmButtons() []farmButton {
	p, s := g.farmPanel, g.s
	if p.life.open {
		return g.lifeDetailButtons()
	}
	a := []farmButton{{fClose, box{1048, 91, 81, 36}, "Đóng", true}}
	tab := 0
	for i, name := range farmTabs {
		if !g.farmTabVisible(farmView(i)) {
			continue
		}
		if _, glass := g.farmGlass(); glass && farmView(i) == farmShop {
			name = "Nhà kính"
		}
		a = append(a, farmButton{fTab + i, box{150 + tab*185, 154, 176, 44}, name, true})
		tab++
	}
	add := func(i int, label string, on bool) { a = append(a, farmButton{fAct + i, farmActionBox(i), label, on}) }
	switch p.mode {
	case farmShop, farmShipping, farmReceipt:
		if p.mode == farmShipping {
			for i, label := range shipFilterLabels {
				a = append(a, farmButton{fShipFilter + i, shippingFilterBox(i), label, true})
			}
		}
		if p.mode == farmShipping && p.object >= 0 && p.object < len(s.Objects) && s.Objects[p.object].Kind == r.Stall {
			a = append(a, farmButton{fAct + 4, box{310, 449, 225, 31}, "Bán vật liệu ở quầy", s.Wood > 0})
		}
		n := len(r.Crops())
		if p.mode != farmShop {
			n = len(g.farmGridItems())
		}
		for j := 0; j < 8 && 8*p.page+j < n; j++ {
			a = append(a, farmButton{fCell + j, farmCellBox(j), "", true})
		}
		if g.farmPageCount() > 1 {
			a = append(a, farmButton{fPrev, box{150, 477, 112, 36}, "‹ Trước", p.page > 0}, farmButton{fNext, box{591, 477, 124, 36}, "Tiếp ›", p.page+1 < g.farmPageCount()})
		}
		if p.mode == farmShop {
			if _, ok := g.farmGlass(); ok {
				quote := s.PlanGreenhouseSeed(p.object, p.pick)
				label := "Tách giống"
				if p.confirm && p.greenhouseCrop == p.pick {
					label = "Xác nhận tách"
				}
				add(0, label, quote.Status == r.FarmBatchReady)
				if batch, ok := g.legacyBatchPanel(); ok {
					a = append(a, g.legacyBatchButtons(batch)...)
				}
				add(2, "Chọn để gieo", s.BagQty(r.SeedItem(p.pick)) > 0)
				break
			}
			add(0, "Chỉ đường ra phố", true)
			add(2, "Chọn để gieo", s.BagQty(r.SeedItem(p.pick)) > 0)
		} else if p.mode == farmShipping && p.item >= 0 && p.item < r.FarmItemCount {
			id := p.item
			h := s.ShipQty(id)
			enabled := !p.shipNeedsChoice
			canSend := enabled && s.MaxShip(id) > 0
			giveBack := s.MaxWithdrawShip(id)
			label := "Rút tất cả"
			if giveBack > 0 && giveBack < h {
				label = fmt.Sprintf("Rút tối đa · %d", giveBack)
			}
			add(0, "Gửi 1", canSend)
			add(1, "Gửi số lượng", canSend)
			add(2, "Rút 1", enabled && giveBack > 0)
			add(3, label, enabled && giveBack > 0)
		}
	case farmWorkshop:
		if p.timedFleetOpen {
			return append(a, g.timedFleetButtons()...)
		}
		if p.timedOpen {
			return append(a, g.timedWorkshopButtons()...)
		}
		a = append(a, farmButton{fTimedFleet, box{375, 244, 115, 35}, "Công suất", true})
		if g.timedStationAvailable() {
			a = append(a, farmButton{fTimedToggle, box{501, 244, 204, 35}, "Máy chế biến", true})
		}
		if batch, ok := g.legacyBatchPanel(); ok {
			a = append(a, g.legacyBatchButtons(batch)...)
		}
		for i, batches := range farmWorkshopSizes {
			a = append(a, farmButton{fWorkshopBatch + i, workshopBatchBox(i), fmt.Sprintf("×%d", batches), true})
		}
		for i, verb := range farmWorkshopVerbs {
			plan := g.workshopBatchPlan(i)
			add(i, verb, plan.Status == r.FarmBatchReady)
		}
		add(3, "Cắt cỏ lấy cám", s.CutFodderStatus() == r.FodderReady)
		add(4, "Tìm quầy bán cám", true)
	case farmOrders:
		offer := s.LocalOrder()
		label := "Giao đơn"
		if p.confirm && p.orderSequence == offer.Sequence {
			label = "Xác nhận giao"
		}
		add(0, label, s.CanFulfillLocalOrder(offer.Sequence))
		add(1, "Đơn cư dân", true)
	case farmPen:
		if v, ok := g.panelPenStatus(); ok {
			i, _ := g.panelPenIndex()
			collect := s.PenCollection(i)
			feed := s.PlanPenFeed(i)
			maxLabel, dawnLabel := "Nạp tối đa", "Nạp 06:00"
			if g.riverRealClockActive() {
				dawnLabel = "Nạp mẻ tới"
			}
			if feed.ToMax > 0 {
				maxLabel = fmt.Sprintf("%s · %d", maxLabel, feed.ToMax)
			}
			if feed.ForDawn > 0 {
				dawnLabel = fmt.Sprintf("%s · %d", dawnLabel, feed.ForDawn)
			}
			add(0, maxLabel, feed.ToMax > 0)
			add(1, farmPenCollectLabel(collect), collect.Taken() > 0)
			a = append(a, g.penActionButton(fAct+2, v))
			add(3, dawnLabel, feed.ForDawn > 0)
			a = append(a, g.penActionButton(fAct+4, v))
			add(5, "Xem sân", true)
			if g.farmPageCount() > 1 {
				a = append(a, farmButton{fPrev, box{159, 492, 128, 30}, "‹ Trước", p.page > 0}, farmButton{fNext, box{582, 492, 128, 30}, "Tiếp ›", p.page+1 < g.farmPageCount()})
			}
			if g.livestockPanelActive() && p.penTicket == nil {
				cols, size := g.penPanelCols(), g.penPanelPageSize()
				start := min(p.page, g.farmPageCount()-1) * size
				for slot := 0; slot < size && start+slot < v.HerdCount; slot++ {
					a = append(a, farmButton{fLifeCard + slot, penPagedCardBox(slot, cols), "", true})
				}
			}
			if p.penTicket != nil {
				action := p.penTicket.Quote().Action
				for j := range a {
					if a[j].id >= fAct && a[j].id < fAct+6 {
						if a[j].id == fAct+5 {
							a[j].label = "Hủy xác nhận"
							a[j].enabled = true
							continue
						}
						a[j].enabled = penActionFor(a[j].id, v.Mode) == action && a[j].enabled
					}
				}
			}
		}

	}
	return a
}
func farmShippingGoodsAction(id int) bool { return id >= fAct && id < fAct+4 }

func (g *riverGame) farmHit(mx, my int) int {
	p := &g.farmPanel
	for _, b := range g.farmButtons() {
		if !b.enabled && (b.id == fLegacyStart || b.id == fLegacySell || p.mode == farmWorkshop && b.id == fAct+3) {
			continue
		}
		if !b.enabled && (p.life.open || b.id >= fLifeCard) {
			continue
		}
		if !b.enabled && ((p.mode == farmPen && b.id >= fAct && b.id < fAct+6) || (p.mode == farmShipping && farmShippingGoodsAction(b.id))) {
			continue
		}
		if b.b.contains(mx, my) {
			return b.id
		}
	}
	return 0
}
func (g *riverGame) farmNavigate(dx, dy int) {
	p := &g.farmPanel
	if p.send.open {
		return
	}
	previous := p.focus
	defer func() {
		if p.focus != previous {
			p.cancelTimedPreview()
			if !p.life.open {
				p.cancelPenTicket()
			}
			p.disarmPointer()
		}
	}()
	a := g.farmButtons()
	if p.mode == farmWorkshop && dy == 0 && dx != 0 && p.focus >= fWorkshopBatch && p.focus < fWorkshopBatch+len(farmWorkshopSizes) {
		p.focus = max(fWorkshopBatch, min(fWorkshopBatch+len(farmWorkshopSizes)-1, p.focus+dx))
		return
	}
	if (p.mode == farmShipping || p.mode == farmOrders) && dy == 0 && dx != 0 {
		if p.mode == farmShipping && p.focus >= fShipFilter && p.focus < fShipFilter+len(shipFilterLabels) {
			p.focus = max(fShipFilter, min(fShipFilter+len(shipFilterLabels)-1, p.focus+dx))
			return
		}
		if p.focus >= fTab && p.focus < fTab+len(farmTabs) {
			for next := p.focus + dx; next >= fTab && next < fTab+len(farmTabs); next += dx {
				if slices.ContainsFunc(a, func(b farmButton) bool { return b.id == next && b.enabled }) {
					p.focus = next
					break
				}
			}
			return
		}
	}
	if p.mode == farmShipping || p.mode == farmShop || p.mode == farmReceipt {
		if next := farmGridNeighbor(a, p.focus, dx, dy); next != 0 {
			p.confirm = false
			p.focus = next
			g.farmChoose(next - fCell)
			return
		}
	}
	var ox, oy int
	found := false
	for _, v := range a {
		if v.id == p.focus {
			ox, oy = v.b.x+v.b.w/2, v.b.y+v.b.h/2
			found = true
		}
	}
	if !found {
		g.farmSelectFirst()
		return
	}
	score := math.Inf(1)
	best := p.focus
	for _, v := range a {
		if !v.enabled || v.id == p.focus {
			continue
		}
		x, y := v.b.x+v.b.w/2-ox, v.b.y+v.b.h/2-oy
		forward, across := x*dx+y*dy, x*dy-y*dx
		if forward <= 0 {
			continue
		}
		s := float64(forward*forward + across*across*4)
		if s < score {
			score = s
			best = v.id
		}
	}
	if best != p.focus {
		p.confirm = false
		p.legacyStartArmed = false
		p.focus = best
		if best >= fCell && best < fCell+8 {
			g.farmChoose(best - fCell)
		}
	}
}
func (g *riverGame) farmChoose(i int) {
	p := &g.farmPanel
	at := p.page*8 + i
	if p.mode == farmShop {
		c := r.Crops()
		if at < len(c) {
			p.pick = c[at]
		}
	} else if p.mode == farmShipping || p.mode == farmReceipt {
		c := g.farmGridItems()
		if at < len(c) {
			p.item = c[at]
			p.shipNeedsChoice = false
		}
	}
}
func (g *riverGame) farmPage(delta int) {
	p := &g.farmPanel
	if p.life.open {
		return
	}
	if p.mode == farmWorkshop && p.timedFleetOpen {
		g.timedFleetChangePage(delta)
		return
	}
	v := min(g.farmPageCount()-1, max(0, p.page+delta))
	if v == p.page {
		return
	}
	p.disarmPointer()
	p.page = v
	if p.mode == farmPen {
		p.cancelPenTicket()
		p.focus = fTab + int(farmPen)
		return
	}
	p.focus = fCell
	g.farmChoose(0)
	p.confirm = false
	p.legacyStartArmed = false
}
func (g *riverGame) farmActivate(id int) {
	p := &g.farmPanel
	if p.stall.open || p.send.open {
		return
	}
	if id == 0 {
		return
	}
	if p.life.open {
		g.activateLifeDetail(id)
		return
	}
	if p.mode == farmPen && id >= fLifeCard && id < fLifeCard+r.PenMaxAnimals {
		g.openLifeDetail(id)
		return
	}
	if p.mode == farmPen && id >= fAct && id < fAct+6 {
		if i, ok := g.panelPenIndex(); !ok || !g.panelPenInReach(i) {
			p.cancelPenTicket()
			p.disarmPointer()
			p.message = "Đến đúng cửa chuồng rồi mở lại"
			return
		}
	}
	if p.mode == farmPen && p.penTicket != nil {
		q := p.penTicket.Quote()
		if id == fAct+5 {
			p.cancelPenTicket()
			p.disarmPointer()
			p.focus = fTab + int(farmPen)
			p.message = "Đã hủy xác nhận"
			return
		}
		if id >= fAct && id < fAct+6 && penActionFor(id, q.Mode) != q.Action {
			p.cancelPenTicket()
			p.disarmPointer()
			p.focus = fTab + int(farmPen)
			p.message = "Đã hủy xác nhận"
			return
		}
	}
	if p.mode == farmPen && (id == fAct+2 || id == fAct+4) {
		g.activatePenAction(id)
		return
	}
	if p.mode == farmPen && id == fAct+5 {
		p.cancelPenTicket()
		if v, ok := g.panelPenStatus(); ok {
			g.penInspect = v.Ref
			g.penInspectOn = true
			g.farmActivate(fClose)
			g.say("Xem sân · E mở chuồng · Esc đóng")
			return
		}
	}
	p.cancelPenTicket()
	if p.mode == farmWorkshop {
		if id == fTimedFleet || p.timedFleetOpen && (id == fTimedFleetPrev || id == fTimedFleetNext) {
			g.timedFleetActivate(id)
			return
		}
		// A fleet page only observes other stations; hidden old actions must not run.
		if p.timedFleetOpen && id != fClose && (id < fTab || id >= fTab+len(farmTabs)) {
			return
		}
	}
	if p.mode == farmWorkshop && (id == fTimedToggle || p.timedOpen && (id >= fTimedRecipe && id <= fTimedCollect+1 || id >= fWorkshopBatch && id < fWorkshopBatch+len(farmWorkshopSizes))) {
		g.timedWorkshopActivate(id)
		return
	}
	p.cancelTimedPreview()
	if id == fLegacyStart || id == fLegacySell {
		g.legacyBatchAction(id)
		return
	}
	p.legacyStartArmed = false
	if id == fClose {
		g.farmPanel = riverFarmPanel{}
		g.held, g.armedHUD, g.pressedHUD = 0, 0, 0
		g.mouseWorld = false
		return
	}
	if id >= fTab && id < fTab+len(farmTabs) {
		mode := farmView(id - fTab)
		if (mode == farmPen || mode == farmWorkshop) && p.mode == mode && p.focus == id {
			// A repeated confirmation after a physical action must not jump to another action.
			return
		}
		if g.farmTabVisible(mode) {
			g.openFarmPanel(mode, p.object)
		}
		return
	}
	if p.mode == farmWorkshop && id >= fWorkshopBatch && id < fWorkshopBatch+len(farmWorkshopSizes) {
		if p.workshopSize != id-fWorkshopBatch || p.focus != id {
			p.disarmPointer()
		}
		p.workshopSize, p.focus, p.message = id-fWorkshopBatch, id, ""
		return
	}
	if p.mode == farmShipping && id >= fShipFilter && id < fShipFilter+len(shipFilterLabels) {
		g.selectShippingFilter(shippingFilter(id - fShipFilter))
		return
	}
	if id == fPrev {
		g.farmPage(-1)
		return
	}
	if id == fNext {
		g.farmPage(1)
		return
	}
	if id >= fCell && id < fCell+8 {
		previous, pick, item, confirmed := p.focus, p.pick, p.item, p.confirm
		p.focus = id
		p.confirm = false
		g.farmChoose(id - fCell)
		if previous != p.focus || pick != p.pick || item != p.item || confirmed {
			p.disarmPointer()
		}
		return
	}
	if id < fAct || id >= fAct+6 {
		return
	}
	enabled := false
	for _, b := range g.farmButtons() {
		if b.id == id {
			enabled = b.enabled
			break
		}
	}
	if !enabled {
		p.message = "Chưa thể dùng · Kiểm tra số lượng, chỗ trống hoặc số xu."
		if p.mode == farmShop {
			if g.inGreenhouseSeedPanel() {
				if id == fAct {
					p.message = g.greenhouseSeedHint()
				}
			} else if hint := riverSeedRecoveryHint(g.s); hint != "" {
				p.message = hint
			}
		}
		if p.mode == farmOrders && id == fAct {
			p.message = "Chưa đủ món trong túi; hàng đã gửi trong giỏ không được lấy."
			if !g.s.LocalOrder().Available {
				p.message = "Đã giao hôm nay. Quay lại sau mốc 06:00 kế tiếp."
			}
		}
		if p.mode == farmPen && id == fAct+1 {
			p.message = farmPenCollectHint(g.s.PenCollection(p.object))
		}
		if p.mode == farmWorkshop && id == fAct+3 {
			p.message = riverWorkshopFodderHelp(g.s)
		}
		if p.mode == farmWorkshop && id < fAct+r.FarmRecipeCount {
			p.message = workshopBatchFeedback(g.workshopBatchPlan(id-fAct)) + ". Không mất nguyên liệu."
		}
		if p.confirm {
			p.disarmPointer()
		}
		p.confirm = false
		return
	}
	p.disarmPointer()
	i := id - fAct
	p.focus = id
	if !(p.mode == farmPen && i == 2 || p.mode == farmOrders && i == 0 || g.inGreenhouseSeedPanel() && i == 0) {
		p.confirm = false
	}
	ok := false
	success := "Đã cập nhật."
	fail := "Không đủ chỗ hoặc nguyên liệu; không mất vật phẩm."
	switch p.mode {
	case farmShipping:
		if i == 4 && p.object >= 0 && p.object < len(g.s.Objects) {
			g.openRiverStallReview()
			return
		}
		at := slices.Index(g.farmGridItems(), p.item)
		if at < 0 {
			return
		}
		if i == 1 {
			g.openShippingSend(at)
			return
		}
		n := 1
		if i == 3 {
			n = g.s.MaxWithdrawShip(p.item)
		}
		if i <= 1 {
			ok = g.s.Ship(p.item, n)
			success = fmt.Sprintf("Đã gửi %d · %s. Trả tiền lúc %s.", n, p.item.Name(), riverShippingDeparture(g.s))
		} else {
			ok = g.s.WithdrawShip(p.item, n)
			success = fmt.Sprintf("Đã mang %d · %s về túi.", n, p.item.Name())
			if left := g.s.ShipQty(p.item); ok && left > 0 {
				success = fmt.Sprintf("Đã rút %d · %s; còn %d trong giỏ.", n, p.item.Name(), left)
			}
		}
		if ok {
			items := g.farmGridItems()
			if next := slices.Index(items, p.item); next < 0 {
				// Focus the card when the previous item drops out, but require
				// an explicit selection before another click can move goods.
				g.selectShippingItem(items, at)
				p.shipNeedsChoice = p.item >= 0
			} else if (i <= 1 && g.s.BagQty(p.item) == 0) || (i >= 2 && g.s.MaxWithdrawShip(p.item) == 0) {
				g.selectShippingItem(items, next)
			}
		}
	case farmShop:
		if g.inGreenhouseSeedPanel() {
			g.greenhouseSeedAction(i)
			return
		}
		if i == 2 {
			if !g.equipSeedItem(p.pick, 0) {
				return
			}
			g.farmActivate(fClose)
			g.say("Đang cầm hạt " + g.s.SelectedCrop.Name())
			return
		}
		if i == 0 {
			crop := p.pick
			g.showTownMerchantRoute(&crop)
		}
		return
	case farmWorkshop:
		if i < r.FarmRecipeCount {
			plan := g.workshopBatchPlan(i)
			ok = g.s.ProcessFarmBatch(i, g.workshopBatchCount())
			success = fmt.Sprintf("Đã dùng %d %s, nhận %d %s vào túi.", plan.Need, plan.Input.Name(), plan.Give, workshopItemName(plan.Output))
		} else if i == 3 {
			ok = g.s.CutFodder()
			success = fmt.Sprintf("Đã nhận %d phần cám miễn phí. Lần sau: 06:00 ngày %d.", r.DailyFodder, g.s.NextDawnDay()+1)
			fail = riverWorkshopFodderHelp(g.s)
			if ok {
				p.focus = fTab + int(farmWorkshop)
			}
		} else {
			g.showTownMerchantRoute(nil)
			return
		}
	case farmOrders:
		if i == 1 {
			g.openResidentOrders()
			return
		}
		offer := g.s.LocalOrder()
		if i != 0 {
			return
		}
		if !p.confirm || p.orderSequence != offer.Sequence {
			p.confirm, p.orderSequence = true, offer.Sequence
			p.message = fmt.Sprintf("Bấm Xác nhận giao để dùng các món trên và nhận %d xu.", offer.Reward)
			return
		}
		p.confirm = false
		ok = g.s.FulfillLocalOrder(offer.Sequence)
		success = fmt.Sprintf("Đã giao đơn cho khách và nhận %d xu. Đơn kế tiếp mở lúc 06:00.", offer.Reward)
		fail = "Đơn này chưa giao được. Không mất đồ trong túi."
		if ok {
			p.focus = fTab + int(farmOrders)
		}
	case farmPen:
		if idx, valid := g.panelPenIndex(); !valid {
			return
		} else {
			p.object = idx
		}
		if i == 0 || i == 3 {
			var n int
			if i == 3 {
				n = g.s.FeedPenForDawn(p.object)
			} else {
				n = g.s.FeedPen(p.object)
			}
			ok = n > 0
			feed := g.s.PlanPenFeed(p.object)
			success = fmt.Sprintf("Đã nạp %d phần ăn · Máng %d/%d · Túi còn %d.", n, feed.Trough, feed.Capacity, feed.Bag)
			fail = "Không cần nạp thêm hoặc túi đã hết cám."
			if ok {
				// A repeated confirm cannot pour any more or buy an animal.
				p.focus = fTab + int(farmPen)
			}
		} else if i == 1 {
			collect := g.s.CollectPenYield(p.object)
			ok = collect.Taken() > 0
			success = fmt.Sprintf("Đã thu %d sản phẩm vào túi; còn %d ở chuồng.", collect.Taken(), collect.Left())
			fail = farmPenCollectHint(collect)
			if ok && g.s.PenCollection(p.object).Taken() == 0 {
				// Keep focus on the current tab rather than a disabled action,
				// a purchase, or feeding on a repeated confirmation.
				p.focus = fTab + int(farmPen)
			}
		}
	}
	if ok {
		p.message = success
	} else {
		p.message = fail
	}
}
func farmPadTap(b e.StandardGamepadButton) bool {
	for _, pad := range e.AppendGamepadIDs(nil) {
		if e.IsStandardGamepadLayoutAvailable(pad) && inpututil.IsStandardGamepadButtonJustPressed(pad, b) {
			return true
		}
	}
	return false
}
func farmToggleTap() bool {
	return inpututil.IsKeyJustPressed(e.KeyF2) || farmPadTap(e.StandardGamepadButtonLeftStick)
}
func (g *riverGame) nextFarmTab() int {
	for step := 1; step <= len(farmTabs); step++ {
		next := (int(g.farmPanel.mode) + step) % len(farmTabs)
		if g.farmTabVisible(farmView(next)) {
			return fTab + next
		}
	}
	return fTab
}

func (g *riverGame) farmPanelInput() {
	p := &g.farmPanel
	if p.send.open {
		g.updateShippingSend()
		return
	}
	if p.stall.open {
		g.updateStallReview()
		return
	}
	if !e.IsFocused() {
		g.interruptFarmPanelInput()
		return
	}
	key := inpututil.IsKeyJustPressed
	if farmToggleTap() || key(e.KeyEscape) || farmPadTap(e.StandardGamepadButtonRightRight) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight) {
		g.farmActivate(fClose)
		return
	}
	if key(e.KeyTab) || farmPadTap(e.StandardGamepadButtonRightTop) {
		g.farmActivate(g.nextFarmTab())
		return
	}
	if key(e.KeyPageUp) || farmPadTap(e.StandardGamepadButtonFrontTopLeft) {
		g.farmPage(-1)
		return
	}
	if key(e.KeyPageDown) || farmPadTap(e.StandardGamepadButtonFrontTopRight) {
		g.farmPage(1)
		return
	}
	for _, d := range []struct {
		k    e.Key
		b    e.StandardGamepadButton
		x, y int
	}{
		{e.KeyArrowLeft, e.StandardGamepadButtonLeftLeft, -1, 0}, {e.KeyArrowRight, e.StandardGamepadButtonLeftRight, 1, 0}, {e.KeyArrowUp, e.StandardGamepadButtonLeftTop, 0, -1}, {e.KeyArrowDown, e.StandardGamepadButtonLeftBottom, 0, 1},
	} {
		if key(d.k) || farmPadTap(d.b) {
			g.farmNavigate(d.x, d.y)
			return
		}
	}
	if key(e.KeyEnter) || key(e.KeySpace) || farmPadTap(e.StandardGamepadButtonRightBottom) {
		g.farmActivate(p.focus)
		return
	}
	x, y := e.CursorPosition()
	g.farmPointer(x, y, inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft), inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft))
}

// A mouse release may only complete its original gesture. Real keyboard or
// pad navigation/activation disarms the click before it can act on new context.
func (p *riverFarmPanel) disarmPointer() {
	p.pressed, p.shipPressedItem, p.lifePressedID = 0, -1, 0
}

// Save-exit owns input while it is open. Cancel the underlying gesture and
// transaction preview before it handles Stay/Discard; an old release must not
// confirm a workshop action after the overlay goes away. Keep selection and
// gameplay, but move focus away from an armed confirmation.
func (g *riverGame) interruptFarmPanelInput() {
	p := &g.farmPanel
	if !p.open {
		return
	}
	timed, legacy, pen := p.timedStart != nil || p.timedCollect != nil, p.legacyStartArmed, p.penTicket != nil || p.life.open
	p.disarmPointer()
	p.cancelPenTicket()
	p.send.down, p.stall.down = 0, 0
	p.confirm = false
	p.cancelTimedPreview()
	p.legacyStartArmed = false
	if pen {
		p.focus = fTab + int(farmPen)
		p.message = "Đã hủy xác nhận. Hãy xem trước lại."
	} else if timed && p.timedOpen {
		p.focus = fTimedRecipe + p.timedKind
		p.message = "Đã hủy xác nhận. Hãy xem trước lại."
	} else if legacy {
		p.focus = fWorkshopBatch + p.workshopSize
		p.message = "Đã hủy xác nhận. Hãy xem trước lại."
	}
}

func (g *riverGame) farmPointer(x, y int, pressed, released bool) {
	p := &g.farmPanel
	if p.stall.open || p.send.open {
		return
	}
	h := g.farmHit(x, y)
	if pressed {
		if p.mode == farmPen && p.penTicket != nil && h != fAct+5 && penActionFor(h, p.penTicket.Quote().Mode) != p.penTicket.Quote().Action {
			p.cancelPenTicket()
			p.disarmPointer()
			p.message = "Đã hủy xác nhận"
			// A press outside the quote cannot become a feed, buy, or yard action
			// when the old confirmation disappears beneath the pointer.
			if h == 0 || h >= fAct && h < fAct+6 {
				return
			}
		}
		if p.timedOpen && h != fTimedStart && h != fTimedCollect && h != fTimedCollect+1 {
			p.cancelTimedPreview()
		}
		p.disarmPointer()
		if h != fLegacyStart {
			p.legacyStartArmed = false
		}
		if p.mode == farmOrders && h != fAct {
			p.confirm = false
		}
		p.pressed = h
		if p.mode == farmPen && !p.life.open {
			p.lifePressedID = g.lifeCardID(h)
		}
		if p.mode == farmShipping && farmShippingGoodsAction(h) {
			p.shipPressedItem = p.item
		}
	}
	if released {
		prev, item, lifeID := p.pressed, p.shipPressedItem, p.lifePressedID
		p.disarmPointer()
		if p.timedOpen && prev != h {
			p.cancelTimedPreview()
		}
		if prev == fLegacyStart && h != fLegacyStart {
			p.legacyStartArmed = false
		}
		if prev != 0 && prev == h {
			if h >= fLifeCard && h < fLifeCard+r.PenMaxAnimals && (lifeID == 0 || lifeID != g.lifeCardID(h)) {
				return
			}
			if p.mode == farmShipping && farmShippingGoodsAction(h) && item != p.item {
				return
			}
			g.farmActivate(h)
		}
	}
}

func farmName(id r.FarmItem) string {
	if id < 0 || id >= r.FarmItemCount {
		return "Chưa có vật phẩm"
	}
	return id.Name()
}
func (g *riverGame) farmIcon(dst *e.Image, id r.FarmItem, x, y float64) {
	for _, c := range r.Crops() {
		if id == r.SeedItem(c) || id == r.ProduceItem(c) {
			if g.crop != nil && g.crop.DrawIcon(dst, c, id == r.SeedItem(c), x, y, 2) {
				return
			}
			break
		}
	}
	// Reuse the River hotbar's No Outline sheet and the verified itemart
	// coordinates. Only fall back for items without a known sprite.
	im := g.art[surfaceResourceIcon(id)]
	if food := g.originalFoodIcon(id); food != nil {
		im = food
	}
	if sheet := g.art["hotbarFood"]; sheet != nil {
		switch id {
		case r.EggItem:
			im = cutRiver(sheet, 96, 16, 16, 16)
		case r.OmeletteItem:
			if sheet.Bounds().Dx() >= 128 && sheet.Bounds().Dy() >= 192 {
				im = cutRiver(sheet, 112, 16, 16, 16)
			}
		case r.MilkItem:
			im = cutRiver(sheet, 112, 144, 16, 16)
		case r.CheeseItem:
			im = cutRiver(sheet, 96, 128, 16, 16)
		case r.BerryJamItem:
			im = cutRiver(sheet, 112, 128, 16, 16)
		case r.FruitJuiceItem:
			im = cutRiver(sheet, 112, 112, 16, 16)
		case r.CommonFishItem, r.RiverFishItem, r.RareFishItem:
			if sheet.Bounds().Dx() >= 128 && sheet.Bounds().Dy() >= 192 {
				x := map[r.FarmItem]int{r.CommonFishItem: 0, r.RiverFishItem: 48, r.RareFishItem: 112}[id]
				im = cutRiver(sheet, x, 32, 16, 16)
			}
		}
	}
	if id == r.RationItem {
		im = g.art["hay"]
	}
	if im != nil {
		op := e.DrawImageOptions{Filter: e.FilterNearest}
		op.GeoM.Scale(2, 2)
		op.GeoM.Translate(x-16, y-16)
		dst.DrawImage(im, &op)
		return
	}
	// Verified product art may be absent in minimal installations; keep the
	// item label, not an invented product icon.
	if id == r.OmeletteItem || id == r.BerryJamItem || id == r.FruitJuiceItem || id == r.CommonFishItem || id == r.RiverFishItem || id == r.RareFishItem {
		return
	}
	// Small geometric stamps are legible even without a corresponding atlas icon.
	c, mark := farmGreen, "•"
	switch id {
	case r.MilkItem:
		c, mark = farmBlue, "S"
	case r.EggItem:
		c, mark = rgb{180, 134, 69, 255}, "T"
	case r.RationItem:
		c, mark = moss, "C"
	case r.FlourItem:
		c, mark = oak, "B"
	case r.CheeseItem:
		c, mark = clay, "P"
	case r.LegacyItem:
		c, mark = oak, "L"
	}
	fill(dst, x-12, y-12, 24, 24, c)
	g.ui.center(dst, x, y-10, mark, 15, white)
}
func (g *riverGame) drawFarmPanel(dst *e.Image) {
	p := g.farmPanel
	if !p.open {
		return
	}
	if p.life.open {
		g.drawLifeDetail(dst)
		return
	}
	if p.send.open {
		g.drawShippingSend(dst)
		return
	}
	if p.stall.open {
		g.drawStallReview(dst)
		return
	}
	s, u := g.s, g.ui
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 175})
	fill(dst, 123, 80, 1046, 558, rgb{20, 33, 24, 128})
	if p.mode == farmShipping {
		mocLaDraw(dst, "panel_paper", box{116, 72, 1046, 558})
		mocLaDraw(dst, "panel_forest", box{126, 82, 1026, 62})
	} else {
		bevel(dst, 116, 72, 1046, 558, farmCream)
		fill(dst, 126, 82, 1026, 62, farmGreen)
	}
	u.label(dst, 151, 88, "Sổ nông vụ", 30, farmCream)
	bagSpace, showBagRoom := g.farmBagSpaceReadout()
	u.fitLabel(dst, 323, 103, 377, riverBagSpaceHeader(bagSpace, s), 17, farmCream)
	u.fitLabel(dst, 718, 99, 300, fmt.Sprintf("Ngày %d    ·    %d xu", s.Minutes/r.Day+1, s.Coins), 21, farmCream)
	if p.mode == farmShipping {
		mocLaDrawScale(dst, "panel_tooltip", box{145, 215, 581, 318}, 1)
		mocLaDrawScale(dst, "panel_tooltip", box{746, 215, 385, 318}, 1)
	} else {
		fill(dst, 145, 215, 581, 318, invField)
		fill(dst, 746, 215, 385, 318, invLight)
		border(dst, 145, 215, 581, 318, 1, farmLine)
		border(dst, 746, 215, 385, 318, 1, farmLine)
	}
	if p.mode != farmShipping {
		u.label(dst, 159, 217, []string{"", "GIỐNG CÂY   /   DANH MỤC", "SỔ TAY CHẾ BIẾN", "NHẬT KÝ CHUỒNG", "HÀNG ĐÃ GIAO", "YÊU CẦU CỦA KHÁCH"}[p.mode], 15, farmGreen)
	}
	rightTitle := []string{"PHIẾU GIAO HÀNG", "TIỆM GIỐNG  /  TRONG PHỐ", "BÀN CHẾ BIẾN", "CHĂM ĐÀN", "BIÊN NHẬN GẦN NHẤT", "GIAO TRỰC TIẾP"}[p.mode]
	glass := g.inGreenhouseSeedPanel()
	if glass {
		rightTitle = "NHÀ KÍNH  /  TÁCH GIỐNG"
	}
	u.label(dst, 762, 218, rightTitle, 15, farmGreen)
	if showBagRoom {
		u.fitLabel(dst, 947, 218, 170, riverBagItemRoom(bagSpace), 16, farmGreen)
	}
	switch p.mode {
	case farmShop:
		if glass {
			g.drawGreenhouseSeedDetails(dst)
			break
		}
		c := p.pick
		u.fitLabel(dst, 764, 254, 346, c.Name(), 27, bark)
		u.fitLabel(dst, 764, 297, 350, unitCropDetail(s, c), 17, bark)
		u.fitLabel(dst, 764, 323, 349, g.riverRealtimeCropSchedule(c), 15, farmMuted)
	case farmShipping:
		id := p.item
		u.fitLabel(dst, 763, 253, 344, farmName(id), 26, bark)
		if id >= 0 && id < r.FarmItemCount {
			info := fmt.Sprintf("Trong túi %d     •     Trong giỏ %d", s.BagQty(id), s.ShipQty(id))
			u.label(dst, 763, 293, info, 17, bark)
			value := "Giữ lại để dùng, không giao bán."
			if s.ItemPrice(id) > 0 {
				value = fmt.Sprintf("Giá giao: %d xu / đơn vị", s.ItemPrice(id))
			}
			if p.shipNeedsChoice {
				value = "Chọn ô món hàng để thao tác tiếp."
			}
			u.fitLabel(dst, 763, 318, 350, value, 15, farmMuted)
		}
		if len(g.farmGridItems()) == 0 {
			title, hint := "Chưa có vật phẩm", "Gặt cây chín hoặc thu sản phẩm ở chuồng."
			switch p.shipFilter {
			case shipAvailable:
				title, hint = "Trong túi chưa có món bán được", "Chọn Trong giỏ để xem hàng đang chờ chuyến."
			case shipQueued:
				title, hint = "Giỏ đang trống", "Chọn Có thể gửi để thêm hàng cho chuyến "+riverShippingDeparture(g.s)+"."
			}
			u.center(dst, 436, 319, title, 23, bark)
			u.center(dst, 436, 356, hint, 16, farmMuted)
		}
		fill(dst, 757, 465, 362, 52, farmGreen)
		u.fitLabel(dst, 771, 478, 337, fmt.Sprintf("Chuyến %s   •   Dự kiến %d xu", riverShippingDeparture(g.s), s.ShipmentValue()), 20, white)
	case farmReceipt:
		g.drawLatestFarmReceipt(dst)
	case farmOrders:
		g.drawFarmOrders(dst)
	case farmWorkshop:
		g.drawFarmWorkshop(dst)
	case farmPen:
		g.drawPenPanel(dst)
	}
	mx, my := e.CursorPosition()
	items := g.farmGridItems()
	crops := r.Crops()
	for _, c := range g.farmButtons() {
		b := c.b
		if c.id >= fLifeCard && c.id < fLifeCard+r.PenMaxAnimals {
			if p.focus == c.id || b.contains(mx, my) {
				border(dst, float64(b.x+1), float64(b.y+1), float64(b.w-2), float64(b.h-2), 2, farmGreen)
			}
			continue
		}
		if p.mode == farmWorkshop && c.id >= fWorkshopBatch && c.id < fWorkshopBatch+len(farmWorkshopSizes) {
			g.drawWorkshopBatchButton(dst, c, p.focus == c.id, b.contains(mx, my))
			continue
		}
		x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		isItem := c.id >= fCell && c.id < fCell+8
		bg := paper
		fg := bark
		if c.id >= fTab && c.id < fTab+len(farmTabs) && c.id == fTab+int(p.mode) || p.mode == farmShipping && c.id == fShipFilter+int(p.shipFilter) {
			bg = farmGreen
			fg = white
		}
		if isItem {
			bg = farmCream
		}
		if p.mode == farmWorkshop && p.timedOpen && c.id == fTimedRecipe+p.timedKind {
			bg, fg = farmGreen, white
		}
		if !c.enabled {
			bg = invField
			fg = farmMuted
		}
		if c.id == fClose {
			bg = invGreen
			fg = white
		}
		if p.mode == farmShipping {
			if isItem {
				mocLaDrawScale(dst, "slot_normal", b, 1)
			} else {
				fg = mocLaButton(dst, b, bg == farmGreen || c.id == fClose, c.enabled, false, b.contains(mx, my))
			}
		} else {
			fill(dst, x, y, w, h, bg)
			border(dst, x, y, w, h, 1, farmLine)
		}
		if isItem {
			at := p.page*8 + c.id - fCell
			var id r.FarmItem
			var selected bool
			name, detail := "", ""
			if p.mode == farmShop {
				crop := crops[at]
				id = r.SeedItem(crop)
				name = crop.Name()
				selected = crop == p.pick
				detail = fmt.Sprintf("Có %d · %d xu", s.BagQty(id), s.SeedUnitPrice(crop))
				if glass {
					id = r.ProduceItem(crop)
					detail = fmt.Sprintf("Có %d nông sản", s.BagQty(id))
				}
			} else if p.mode == farmReceipt {
				line := s.Economy.LatestReceipt.Lines[at]
				id, name = line.Item, line.Item.Name()
				selected = id == p.item
				detail = fmt.Sprintf("%d món · %d xu", line.Quantity, line.Quantity*line.UnitPrice)
			} else {
				id = items[at]
				name = id.Name()
				selected = id == p.item
				detail = fmt.Sprintf("Túi %d · Giỏ %d", s.BagQty(id), s.ShipQty(id))
			}
			if selected {
				if p.mode == farmShipping {
					mocLaDrawScale(dst, "slot_selected", b, 1)
				} else {
					fill(dst, x+1, y+1, w-2, h-2, rgb{235, 230, 179, 255})
				}
				fill(dst, x+2, y+2, 5, h-4, farmGreen)
			}
			g.farmIcon(dst, id, x+w/2, y+22)
			u.fitLabel(dst, x+10, y+43, w-18, name, 17, bark)
			u.fitLabel(dst, x+10, y+69, w-18, detail, 14, farmMuted)
		} else {
			u.center(dst, x+w/2, y+(h-23)/2, c.label, 17, fg)
		}
		if p.focus == c.id {
			border(dst, x+2, y+2, w-4, h-4, 3, farmGreen)
			if bg == farmGreen {
				border(dst, x+3, y+3, w-6, h-6, 1, farmAmber)
			}
		} else if c.enabled && b.contains(mx, my) {
			border(dst, x+2, y+2, w-4, h-4, 2, oak)
		}
	}
	if p.mode == farmShop || p.mode == farmShipping || p.mode == farmReceipt {
		u.center(dst, 433, 482, fmt.Sprintf("%d / %d", p.page+1, g.farmPageCount()), 17, bark)
	}
	msg := p.message
	if msg == "" {
		switch p.mode {
		case farmShipping:
			msg = "Có thể rút hàng trước " + riverShippingDeparture(g.s) + "."
		case farmReceipt:
			msg = "Lưu chuyến gần nhất có hàng. Xem biên nhận không thay đổi tiền hay túi đồ."
		case farmShop:
			if glass {
				msg = g.greenhouseSeedHint()
			} else {
				msg = riverSeedRecoveryHint(s)
				if msg == "" {
					msg = "Mua tại tiệm giống trong phố. Chọn Chỉ đường ra phố để ghim cổng trên bản đồ."
				}
			}
		case farmOrders:
			msg = "Chọn Giao đơn khi đủ đồ trong túi. Có thể để dành đơn cho ngày khác."
		case farmWorkshop:
			if p.timedFleetOpen {
				msg = "Chỉ xem công suất · Đến cửa máy để nạp hoặc nhận mẻ."
			} else {
				msg = "Chọn cỡ mẻ rồi bấm công thức. Không đủ nguyên liệu/chỗ thì không trừ đồ."
			}
		case farmPen:
			msg = "Nạp 06:00 chỉ bù phần thiếu. Nạp tối đa để dự trữ thêm."
			if g.livestockPanelActive() {
				msg = "Chọn con vật để xem tuổi, mẻ tới hoặc cho nghỉ. Nạp mẻ tới chỉ bù phần thiếu."
			} else if g.riverRealClockActive() {
				msg = "Nạp mẻ tới chỉ bù phần thiếu. Nạp tối đa để dự trữ thêm."
			}
		}
	}
	fill(dst, 146, 545, 985, 40, invGreen)
	u.fitLabel(dst, 160, 552, 956, msg, 18, white)
	u.fitLabel(dst, 151, 593, 969, "Phím mũi tên / D-pad: chọn   ·   Enter / A: dùng   ·   Tab / Y: đổi mục   ·   PgUp/PgDn / LB/RB: lật trang   ·   Esc / B: đóng", 15, farmMuted)
	g.drawTimedWorkshopFlights(dst)
}
func (g *riverGame) drawLatestFarmReceipt(dst *e.Image) {
	u, economy := g.ui, g.s.Economy
	receipt := economy.LatestReceipt
	if receipt == nil {
		u.center(dst, 436, 319, "Chưa lưu chi tiết chuyến nào", 23, bark)
		u.center(dst, 436, 356, "Gửi hàng rồi chờ chuyến "+riverShippingDeparture(g.s)+".", 16, farmMuted)
		if economy.LastPayment > 0 {
			u.fitLabel(dst, 763, 260, 345, fmt.Sprintf("Đã nhận %d xu lúc 06:00", economy.LastPayment), 24, bark)
			u.fitLabel(dst, 763, 303, 345, "Bản lưu cũ không có danh sách món.", 16, farmMuted)
		}
		return
	}
	u.fitLabel(dst, 763, 250, 345, fmt.Sprintf("Ngày %d  ·  06:00", receipt.PaidDay+1), 23, bark)
	label := fmt.Sprintf("%d loại vật phẩm đã giao", len(receipt.Lines))
	if receipt.LegacyLot {
		label += " · lô cũ"
	}
	u.fitLabel(dst, 763, 287, 346, label, 17, farmMuted)
	for _, line := range receipt.Lines {
		if line.Item == g.farmPanel.item {
			u.fitLabel(dst, 763, 337, 344, line.Item.Name(), 23, bark)
			u.fitLabel(dst, 763, 373, 345, fmt.Sprintf("%d × %d xu = %d xu", line.Quantity, line.UnitPrice, line.Quantity*line.UnitPrice), 18, farmMuted)
			break
		}
	}
	fill(dst, 757, 465, 362, 52, farmGreen)
	u.fitLabel(dst, 771, 478, 337, fmt.Sprintf("Đã nhận   +%d xu", receipt.Total), 22, white)
}

func (g *riverGame) farmInfoRow(dst *e.Image, x, y float64, n, from, to string) {
	fill(dst, x, y, 539, 40, farmCream)
	g.ui.label(dst, x+10, y+9, n, 15, farmMuted)
	g.ui.label(dst, x+67, y+7, from, 18, bark)
	g.ui.label(dst, x+326, y+7, "→   "+to, 18, farmGreen)
}
func farmCropTiming(c r.Crop) string {
	days := func(d float64) string {
		return strings.ReplaceAll(strings.TrimSuffix(fmt.Sprintf("%.1f", d), ".0"), ".", ",")
	}
	schedule := c.IdealHarvestSchedule()
	if schedule.RecurringWetDays > 0 {
		return fmt.Sprintf("Đủ ẩm: lứa đầu ~%s ngày · lứa sau ~%s ngày", days(schedule.FirstWetDays), days(schedule.RecurringWetDays))
	}
	return fmt.Sprintf("Đủ ẩm: ~%s ngày · thu một vụ", days(schedule.FirstWetDays))
}

// The original badge rectangles are fixed, opaque pixel art. All ordinary
// world badge anchors are integral logical pixels; precompose them into one
// small immutable atlas so each badge submits just one image draw. The
// fractional path retains legacy vector rasterization for any unusual caller.
type farmWorldBadgeRect struct {
	x, y, w, h int
	tint       rgb
}

var (
	farmWorldRipeRects = [...]farmWorldBadgeRect{
		{-6, -17, 13, 13, bark},
		{-4, -15, 9, 9, farmAmber},
		{-3, -12, 2, 3, farmGreen},
		{-1, -10, 2, 2, farmGreen},
		{1, -13, 2, 4, farmGreen},
	}
	farmWorldWaterRects = [...]farmWorldBadgeRect{
		{-1, -18, 3, 3, white},
		{-3, -15, 7, 4, white},
		{-4, -11, 9, 4, farmBlue},
		{-2, -8, 5, 2, farmBlue},
	}
	farmWorldBadgeOnce                        sync.Once
	farmWorldRipeSprite, farmWorldWaterSprite *e.Image
)

func bakeFarmWorldBadges() *image.RGBA {
	// Ripe bounds [-6,-17) to (7,-4), water [-4,-18) to (5,-6).
	// Two disjoint cells sharing one texture; transparent pixels remain zero.
	atlas := image.NewRGBA(image.Rect(0, 0, 22, 13))
	paint := func(rects []farmWorldBadgeRect, dx, dy int) {
		for _, r := range rects {
			dst := image.Rect(r.x+dx, r.y+dy, r.x+dx+r.w, r.y+dy+r.h)
			draw.Draw(atlas, dst, image.NewUniform(color.RGBA(r.tint)), image.Point{}, draw.Src)
		}
	}
	paint(farmWorldRipeRects[:], 6, 17)
	paint(farmWorldWaterRects[:], 17, 18)
	return atlas
}

func farmWorldBadge(dst *e.Image, x, y float64, ripe bool) {
	if x != math.Trunc(x) || y != math.Trunc(y) {
		rects := farmWorldWaterRects[:]
		if ripe {
			rects = farmWorldRipeRects[:]
		}
		for _, r := range rects {
			fill(dst, x+float64(r.x), y+float64(r.y), float64(r.w), float64(r.h), r.tint)
		}
		return
	}
	farmWorldBadgeOnce.Do(func() {
		atlas := e.NewImageFromImage(bakeFarmWorldBadges())
		farmWorldRipeSprite = atlas.SubImage(image.Rect(0, 0, 13, 13)).(*e.Image)
		farmWorldWaterSprite = atlas.SubImage(image.Rect(13, 0, 22, 12)).(*e.Image)
	})
	sprite, dx, dy := farmWorldWaterSprite, -4., -18.
	if ripe {
		sprite, dx, dy = farmWorldRipeSprite, -6, -17
	}
	var op e.DrawImageOptions
	op.Filter = e.FilterNearest
	op.GeoM.Translate(x+dx, y+dy)
	dst.DrawImage(sprite, &op)
}
func (g *riverGame) drawFarmFieldHUD(dst *e.Image, ox, oy int, reservedGrid box) {
	if g.help || g.build || g.inv.open || g.cropPicker || g.farmPanel.open {
		return
	}
	for row := max(0, oy/32); row <= min(r.Rows-1, (oy+598)/32); row++ {
		for col := max(0, ox/32); col <= min(r.Cols-1, (ox+1279)/32); col++ {
			f, ok := g.s.Fields[r.At(row, col).ID()]
			if !ok || !f.Planted {
				continue
			}
			if f.Growth >= 1 || (g.tool == r.Pour && f.Moist < 60) {
				farmWorldBadge(dst, float64(col*32-ox+23), float64(row*32-oy+18), f.Growth >= 1)
			}
		}
	}
	for _, o := range g.s.Objects {
		if o.Kind == r.House {
			q := farmBinCell(o)
			if world.Dist2(q.Center(), g.s.Player) <= 72*72 {
				x, y := q.Col*32-ox, q.Row*32-oy
				fill(dst, float64(x-14), float64(y-24), 62, 22, farmGreen)
				g.ui.center(dst, float64(x+17), float64(y-22), "Giao hàng", 12, farmCream)
			}
		}
		if !o.Kind.Pen() {
			continue
		}
		c := o.Door()
		x, y := c.Col*32-ox, c.Row*32-oy
		if x < 0 || x > 1243 || y < 122 || y > 555 {
			continue
		}
		n, l := farmGoods(o)
		if n+l == 0 && o.Feed >= len(o.Herd) {
			continue
		}
		label := "!"
		bg := farmAmber
		if n+l > 0 {
			label = fmt.Sprint(n + l)
			bg = mint
		}
		fill(dst, float64(x+3), float64(y-4), 24, 23, bark)
		fill(dst, float64(x+5), float64(y-2), 20, 19, bg)
		g.ui.center(dst, float64(x+15), float64(y-4), label, 15, bark)
	}
	g.drawCropHover(dst, ox, oy, reservedGrid)
}

func (g *riverGame) farmPaymentNotice(previous int) {
	if g.s.Economy.LastPaidDay != previous && g.s.Economy.LastPayment > 0 {
		g.guidePaid = true
		g.say(fmt.Sprintf("Chuyến hàng 06:00 · Đã nhận %d xu", g.s.Economy.LastPayment))
	}
}

func (g *riverGame) farmInspectTarget(ox, oy int) r.Cell {
	if g.inspectMouse && g.hoveredHUD != 0 {
		return r.At(-1, -1)
	}
	if g.pointer && g.held == 0 && g.swing == nil {
		return r.Locate((riverCamera{x: ox, y: oy}).worldAt(g.mouseX, g.mouseY))
	}
	return g.aim
}

func farmRemaining(wetDays float64, speed int) string {
	mul := max(1, min(120, speed))
	mins := max(1, int(math.Ceil(wetDays*float64(r.Day)/float64(mul))))
	var dur string
	if mins >= r.Day {
		dur = fmt.Sprintf("%d ngày %d giờ", mins/r.Day, mins%r.Day/60)
	} else if mins >= 60 {
		dur = fmt.Sprintf("%d giờ %d phút", mins/60, mins%60)
	} else {
		dur = fmt.Sprintf("%d phút", mins)
	}
	if mul > 1 {
		return fmt.Sprintf("~%s đủ ẩm · debug ×%d", dur, mul)
	}
	return "~" + dur + " nếu giữ đủ ẩm"
}

func farmBinCell(o r.Object) r.Cell { return r.Locate(o.Anchor().Add(world.Vec{X: r.Tile})) }
func (g *riverGame) farmBinAt(q r.Cell) (int, bool) {
	if !q.Valid() {
		return -1, false
	}
	i := g.s.Index(q)
	if i < 0 {
		return -1, false
	}
	o := g.s.Objects[i]
	if o.Kind != r.House || farmBinCell(o) != q {
		return -1, false
	}
	return i, world.Dist2(q.Center(), g.s.Player) <= 32*32
}
