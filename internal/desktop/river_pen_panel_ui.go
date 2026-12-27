package desktop

import (
	"fmt"
	"strings"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func penText(vi bool, vietnamese, english string) string {
	if vi {
		return vietnamese
	}
	return english
}
func penLayoutReason(reason r.PenReason, vi bool) string {
	switch reason {
	case r.PenReady:
		return penText(vi, "Sân hợp lệ", "Valid pasture")
	case r.PenOpenBoundary:
		return penText(vi, "Hở rào · Khép kín sân", "Open fence · Close the pasture")
	case r.PenDiagonalGap:
		return penText(vi, "Hở góc chéo · Nối rào", "Diagonal gap · Join fences")
	case r.PenSharedRegion, r.PenStandardConflict:
		return penText(vi, "Chung sân · Tách riêng chuồng", "Shared pasture · Separate pens")
	case r.PenNoGate:
		return penText(vi, "Thiếu cổng hợp lệ", "Missing valid gate")
	case r.PenNoSafePath:
		return penText(vi, "Lối vào hoặc máng bị chặn", "Blocked door or trough")
	case r.PenSeedBlocked:
		return penText(vi, "Cửa chuồng bị chặn", "Blocked shelter door")
	case r.PenRegionTooLarge:
		return penText(vi, "Sân quá rộng · Chia khu", "Pasture too large · Divide it")
	case r.PenProtectedConflict:
		return penText(vi, "Lấn khu vực công cộng", "Overlaps protected ground")
	case r.PenSpatialConflict:
		return penText(vi, "Vướng vật thể hoặc luống", "Obstructed by object or plot")
	case r.PenInsufficientMaterials:
		return penText(vi, "Thiếu rào hoặc cổng trong kho", "Need fence or gate stock")
	case r.PenStaleRef:
		return penText(vi, "Chuồng đã thay đổi · Mở lại", "Pen changed · Reopen")
	default:
		return penText(vi, "Sân không hợp lệ", "Invalid pasture")
	}
}
func penActionReason(q r.PenActionQuote, vi bool) string {
	switch q.Reason {
	case r.PenActionAvailable:
		return ""
	case r.PenActionFull:
		return penText(vi, "Đã đủ sức chứa · Mở rộng sân hoặc nâng cấp", "At capacity · Expand or upgrade")
	case r.PenActionNeedCustom:
		return penText(vi, "Chuyển sân tự do trước", "Convert to custom first")
	case r.PenActionMaxLevel:
		return penText(vi, "Đã đạt cấp tối đa", "Maximum level")
	case r.PenActionNeedsSpace:
		return penText(vi, "Cần thêm ô hoặc vị trí an toàn", "More usable tiles or safe anchors needed")
	case r.PenActionLayoutBlocked:
		return penLayoutReason(q.LayoutReason, vi)
	case r.PenActionFunds:
		return penText(vi, "Không đủ xu", "Not enough coins")
	case r.PenActionMaterials:
		return penText(vi, "Thiếu nguyên liệu", "Missing materials")
	case r.PenActionStock:
		return penText(vi, "Thiếu rào/cổng trong kho", "Insufficient fence/gate stock")
	case r.PenActionStale:
		return penLayoutReason(r.PenStaleRef, vi)
	default:
		return penText(vi, "Chưa thể thực hiện", "Action unavailable")
	}
}
func (g *riverGame) penVI() bool { return true } // River is currently Vietnamese; English labels are ready for a shared locale switch.
func (p *riverFarmPanel) cancelPenTicket() {
	p.cancelLifeReview()
	if p.penTicket != nil {
		p.penTicket.Cancel()
		p.penTicket = nil
	}
	if p.mode == farmPen {
		p.confirm = false
	}
}
func (g *riverGame) panelPenIndex() (int, bool) {
	p := &g.farmPanel
	if p.penBound {
		return g.s.ResolvePenRef(p.penRef)
	}
	// Non-pen tabs carry an object reference only for legacy entry.
	if p.object >= 0 && p.object < len(g.s.Objects) && g.s.Objects[p.object].Kind.Pen() {
		return p.object, true
	}
	return -1, false
}
func (g *riverGame) bindPanelPen(i int) bool {
	p := &g.farmPanel
	ref, ok := g.s.PenRefAt(i)
	if !ok {
		return false
	}
	p.penRef, p.penBound, p.object = ref, true, i
	return true
}
func (g *riverGame) panelPenStatus() (r.PenStatus, bool) {
	i, ok := g.panelPenIndex()
	if !ok {
		return r.PenStatus{}, false
	}
	return g.s.PenStatusAt(i)
}
func (g *riverGame) panelPenInReach(i int) bool {
	if g.s.InTown() || g.s.InInterior() || i < 0 || i >= len(g.s.Objects) {
		return false
	}
	return world.Dist2(g.s.Player, g.s.Objects[i].Door().Center()) <= 25*25
}
func penActionFor(id int, mode r.PenMode) r.PenAction {
	if id == fAct+2 {
		return r.PenBuyAnimal
	}
	if id == fAct+4 {
		if mode == r.PenStandard {
			return r.PenConvertCustom
		}
		return r.PenUpgrade
	}
	return 0
}
func penPriceText(q r.PenActionQuote, vi bool) string {
	var parts []string
	if q.Cost.Coins > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", q.Cost.Coins, penText(vi, "xu", "coins")))
	}
	if q.Cost.Wood > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", q.Cost.Wood, penText(vi, "gỗ", "wood")))
	}
	if q.Cost.Stone > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", q.Cost.Stone, penText(vi, "đá", "stone")))
	}
	if q.RequiredFence > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", q.RequiredFence, penText(vi, "rào", "rails")))
	}
	if q.RequiredGate > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", q.RequiredGate, penText(vi, "cổng", "gates")))
	}
	if len(parts) == 0 {
		return penText(vi, "Không phí công", "No service fee")
	}
	return strings.Join(parts, " · ")
}

type riverPenQuoteCache struct {
	ref                                   r.PenRef
	action                                r.PenAction
	coins, wood, stone, fence, gate, herd int
	seq, nextID                           uint64
	nextAnimal                            int
	result                                r.PenActionQuote
	valid                                 bool
}

func (g *riverGame) displayPenQuote(v r.PenStatus, action r.PenAction) r.PenActionQuote {
	s := g.s
	if action < r.PenBuyAnimal || action > r.PenConvertCustom || s.Economy == nil {
		return r.PenActionQuote{Reason: r.PenActionInvalid}
	}
	key := riverPenQuoteCache{ref: v.Ref, action: action, coins: s.Coins, wood: s.Wood, stone: s.BagQty(r.StoneItem), fence: s.Stock[r.Fence], gate: s.Stock[r.Gate], herd: v.HerdCount, seq: s.Economy.TransactionSeq, nextID: s.NextPenID, nextAnimal: s.NextAnimal, valid: true}
	cache := &g.farmPanel.penQuotes[int(action)-1]
	old := *cache
	old.result = r.PenActionQuote{}
	if old == key {
		return cache.result
	}
	key.result = s.QuotePenAction(v.Ref, action)
	*cache = key
	return key.result
}
func (g *riverGame) penActionButton(id int, status r.PenStatus) farmButton {
	vi := g.penVI()
	act := penActionFor(id, status.Mode)
	q := g.displayPenQuote(status, act)
	label := penText(vi, "Mua con", "Buy animal")
	if act == r.PenBuyAnimal && g.livestockPanelActive() {
		label = "Mua con non"
	}
	if act == r.PenConvertCustom {
		label = penText(vi, "Sân tự do", "Custom pasture")
	}
	if act == r.PenUpgrade {
		label = penText(vi, "Nâng cấp", "Upgrade")
	}
	if act == r.PenBuyAnimal && q.Cost.Coins > 0 {
		label = fmt.Sprintf("%s · %d", label, q.Cost.Coins)
	}
	if t := g.farmPanel.penTicket; t != nil && t.Quote().Action == act {
		label = penText(vi, "Xác nhận?", "Confirm?")
	}
	return farmButton{id, farmActionBox(id - fAct), label, q.Enabled}
}
func (g *riverGame) activatePenAction(id int) {
	p := &g.farmPanel
	vi := g.penVI()
	i, ok := g.panelPenIndex()
	if !ok || !g.panelPenInReach(i) {
		p.cancelPenTicket()
		p.message = penText(vi, "Đến cửa chuồng rồi mở lại", "Return to the pen door")
		return
	}
	v, ok := g.s.PenStatusAt(i)
	if !ok {
		return
	}
	action := penActionFor(id, v.Mode)
	if action == 0 {
		return
	}
	if p.penTicket != nil && p.penTicket.Quote().Action == action {
		t := p.penTicket
		p.penTicket = nil
		p.confirm = false
		p.disarmPointer()
		q, err := g.s.CommitPenAction(t)
		if err != nil {
			p.message = penText(vi, "Giao dịch đã đổi · Xem lại", "Quote changed · Review again")
			return
		}
		// Successful conversion preserves the object index, but ref and foot change.
		// Never borrow a ref from a preview clone.
		if !g.bindPanelPen(i) {
			g.farmActivate(fClose)
			return
		}
		g.s.PreparePenLayouts()
		p.focus = fTab + int(farmPen)
		switch q.Action {
		case r.PenBuyAnimal:
			p.message = penText(vi, "Đã đón thêm vật nuôi.", "New animal arrived.")
			if g.livestockPanelActive() {
				p.message = "Đã đón con non · Nạp cám để lớn; chưa có sản phẩm."
			}
		case r.PenUpgrade:
			p.message = fmt.Sprintf("%s %d · %d -> %d", penText(vi, "Đã nâng cấp", "Upgraded"), q.NewLevel, q.Capacity, q.NewCapacity)
		case r.PenConvertCustom:
			// Conversion moves the interaction door by four tiles. Close the modal
			// and require a fresh physical interaction from the new door.
			g.farmActivate(fClose)
			g.say(penText(vi, "Đã chuyển sân tự do · Đàn giữ nguyên · E tại cửa nhà mới", "Custom pasture created · Herd preserved · Reopen at new door"))
		}
		return
	}
	p.cancelPenTicket()
	q := g.s.QuotePenAction(v.Ref, action)
	if !q.Enabled {
		p.message = penActionReason(q, vi)
		return
	}
	t, err := g.s.BeginPenAction(v.Ref, action)
	if err != nil {
		p.message = penText(vi, "Giao dịch đã đổi · Xem lại", "Quote changed · Review again")
		return
	}
	p.penTicket, p.confirm, p.focus = t, true, id
	p.message = fmt.Sprintf("%s · %s · %d -> %d", penText(vi, "Xác nhận chi", "Confirm"), penPriceText(t.Quote(), vi), q.Capacity, q.NewCapacity)
	if action == r.PenBuyAnimal && g.livestockPanelActive() {
		p.message = "Xác nhận " + penPriceText(t.Quote(), vi) + " · " + livestockPurchaseText(g.s.PenLifecycleRules(g.s.Objects[i].Kind))
	}
}
func (g *riverGame) penPanelCols() int {
	w := int(uint32(g.motionViewport.Load() >> 32))
	if w > 0 && w <= 880 {
		return 2
	}
	if w > 0 && w < 1050 {
		return 3
	}
	return 4
}
func (g *riverGame) penPanelPageSize() int {
	if c := g.penPanelCols(); c < 4 {
		return c * 2
	}
	return 12
}
func penPagedCardBox(slot, cols int) box {
	if cols >= 4 {
		return penCardBox(slot)
	}
	width := 552 / cols
	return box{159 + (slot%cols)*width, 301 + (slot/cols)*91, width - 8, 84}
}
func penCardBox(slot int) box { return box{159 + (slot%4)*138, 301 + (slot/4)*72, 130, 67} }
func penHudLabel(v r.PenStatus, vi bool) string {
	label := fmt.Sprintf("%s %d · %d/%d %s", penText(vi, "Cấp", "Tier"), v.Level, v.HerdCount, v.Capacity, penText(vi, "con", "animals"))
	if v.Overcrowded() {
		label += penText(vi, " · Quá tải", " · Crowded")
	}
	if v.Reason != r.PenReady {
		label += " · " + penLayoutReason(v.Reason, vi)
	}
	return label
}
func (g *riverGame) drawPenPanel(dst *e.Image) {
	p := &g.farmPanel
	s, u := g.s, g.ui
	vi := g.penVI()
	i, ok := g.panelPenIndex()
	if !ok {
		u.fitLabel(dst, 159, 259, 540, penLayoutReason(r.PenStaleRef, vi), 22, bark)
		return
	}
	o := s.Objects[i]
	v, ok := s.PenStatusAt(i)
	if !ok {
		return
	}
	species, good, sprite := penText(vi, "Bò", "Cow"), penText(vi, "sữa", "milk"), farm.Cow
	if o.Kind == r.Coop {
		species, good, sprite = penText(vi, "Gà", "Hen"), penText(vi, "trứng", "eggs"), farm.Chicken
	}
	goodsCap := unitPenCapacity(s, o.Kind)
	n, legacy := farmGoods(o)
	forecast := s.NextPenDawn(i)
	mode := penText(vi, "Sân có sẵn", "Standard")
	if v.Mode == r.PenCustom {
		mode = penText(vi, "Sân tự do", "Custom")
	}
	u.fitLabel(dst, 159, 247, 550, mode+" · "+penHudLabel(v, vi), 22, bark)
	detail := fmt.Sprintf("%s: %d · 06:00: %d %s", penText(vi, "Trần cấp", "Tier cap"), v.LevelCapacity, forecast.Producing, good)
	if v.Mode == r.PenCustom {
		detail = fmt.Sprintf("%d %s · %s %d/%d · 06:00: %d", v.UsableTiles, penText(vi, "ô", "tiles"), penText(vi, "trần", "tier"), v.Capacity, v.LevelCapacity, forecast.Producing)
	}
	if g.riverRealClockActive() {
		cycle := "Chưa có mẻ"
		if forecast.Minute > 0 {
			cycle = "Mẻ sau còn " + realtimeDuration(forecast.Minute-s.Minutes)
		}
		if v.Mode == r.PenCustom {
			detail = fmt.Sprintf("%d ô · trần %d/%d · %s", v.UsableTiles, v.Capacity, v.LevelCapacity, cycle)
		} else {
			detail = fmt.Sprintf("Trần cấp: %d · %s · %d/%d %s", v.LevelCapacity, cycle, forecast.Producing, forecast.Due, good)
		}
	}
	life := g.livestockPanelActive()
	var views []r.AnimalLifecycleView
	if life {
		views = s.PenAnimalLifecycle(i)
		var counts [4]int
		nearExpiry := 0
		for _, a := range views {
			if a.NearExpiry {
				nearExpiry++
			}
			if int(a.Stage) < len(counts) {
				counts[a.Stage]++
			}
		}
		detail = fmt.Sprintf("Non %d · Lớn %d · Hết %d · Sắp hết %d", counts[r.AnimalJuvenile], counts[r.AnimalAdult], counts[r.AnimalRetired], nearExpiry)
		if forecast.Minute > 0 {
			detail += " · Mẻ/sự kiện sau " + realtimeDuration(forecast.Minute-s.Minutes)
		}
	}
	u.fitLabel(dst, 159, 275, 550, detail, 16, farmMuted)
	cols, size := g.penPanelCols(), g.penPanelPageSize()
	start := min(p.page, g.farmPageCount()-1) * size
	for j := start; j < min(start+size, max(v.LevelCapacity, len(o.Herd))) && j < r.PenMaxAnimals; j++ {
		b := penPagedCardBox(j-start, cols)
		x, y := float64(b.x), float64(b.y)
		fill(dst, x, y, float64(b.w), float64(b.h), farmCream)
		border(dst, x, y, float64(b.w), float64(b.h), 1, farmLine)
		if j >= len(o.Herd) {
			u.fitLabel(dst, x+7, y+20, 116, penText(vi, "Ô trống", "Empty slot"), 15, farmMuted)
			continue
		}
		a := o.Herd[j]
		if life && j < len(views) {
			vv := views[j]
			textWidth := float64(b.w - 14)
			if g.animals != nil {
				textWidth = float64(b.w - 42)
				g.animals.Draw(dst, sprite, x+float64(b.w)-21, y+29, 1, 0, a.ID, true, 0, false)
			}
			stageLabel := "Lớn"
			switch vv.Stage {
			case r.AnimalJuvenile:
				stageLabel = "Non"
			case r.AnimalRetired:
				stageLabel = "Nghỉ"
			}
			u.fitLabel(dst, x+7, y+4, textWidth, fmt.Sprintf("#%d · %s", a.ID, stageLabel), 15, farmGreen)
			row := fmt.Sprintf("%d/%d %s", a.Goods, goodsCap, good)
			if vv.Stage == r.AnimalJuvenile {
				row = fmt.Sprintf("Lớn: %d/%d bữa", vv.GrowthMeals, vv.GrowthRequired)
			}
			u.fitLabel(dst, x+7, y+23, textWidth, row, 14, bark)
			status, tint := livestockForecastText(vv, forecast.Status[j]), invField
			if vv.Stage == r.AnimalAdult && vv.Goods >= goodsCap {
				status = "Đầy · Thu để tiếp tục"
			}
			if vv.Stage == r.AnimalRetired || vv.NearExpiry {
				tint = farmAmber
			}
			if vv.NearExpiry {
				status = "Hết tuổi: " + realtimeDuration(vv.MinutesToRetire)
			}
			fill(dst, x+4, y+float64(b.h)-24, float64(b.w)-8, 20, tint)
			u.fitLabel(dst, x+8, y+float64(b.h)-23, float64(b.w)-16, status, 12, bark)
			continue
		}
		u.fitLabel(dst, x+7, y+4, float64(b.w-42), fmt.Sprintf("%s #%d", species, a.ID), 15, farmGreen)
		u.fitLabel(dst, x+7, y+23, float64(b.w-42), fmt.Sprintf("%d / %d %s", a.Goods, goodsCap, good), 14, bark)
		if g.animals != nil {
			g.animals.Draw(dst, sprite, x+float64(b.w)-21, y+29, 1, 0, a.ID, true, 0, false)
		}
		status, tint := penText(vi, "Thiếu cám", "Needs feed"), farmAmber
		if j < len(forecast.Status) {
			switch forecast.Status[j] {
			case r.PenWillProduce:
				status, tint = penText(vi, "Sẽ cho "+good, "Ready at dawn"), mint
				if g.riverRealClockActive() {
					status = penText(vi, "Sẽ cho "+good, "Ready next cycle")
				}
			case r.PenNotDue:
				status, tint = penText(vi, "Chờ tới mẻ", "Waiting for cycle"), invField
			case r.PenStorageFull:
				status, tint = penText(vi, "Đã đầy", "Storage full"), invField
			}
		}
		if v.Mode == r.PenCustom && j >= v.Capacity {
			status, tint = penText(vi, "Đang trú", "Sheltered"), farmAmber
		}
		fill(dst, x+4, y+float64(b.h)-24, float64(b.w)-8, 20, tint)
		u.fitLabel(dst, x+8, y+float64(b.h)-23, float64(b.w)-16, status, 12, bark)
	}
	if g.farmPageCount() > 1 {
		u.center(dst, 434, 500, fmt.Sprintf("%d / %d", min(p.page+1, g.farmPageCount()), g.farmPageCount()), 15, bark)
	}
	feed := s.PlanPenFeed(i)
	u.fitLabel(dst, 763, 247, 352, fmt.Sprintf("%s: %d %s", penText(vi, "Sẵn sàng", "Ready"), n+legacy, good), 23, bark)
	u.fitLabel(dst, 763, 277, 351, fmt.Sprintf("%s %d/%d · %s %d", penText(vi, "Máng", "Feed"), feed.Trough, feed.Capacity, penText(vi, "Túi", "Bag"), feed.Bag), 17, farmMuted)
	warning := penLayoutReason(v.Reason, vi)
	if v.Overcrowded() {
		warning = fmt.Sprintf("%d %s · %s", v.HerdCount-v.Capacity, penText(vi, "con trú nhà", "sheltered"), warning)
	}
	if p.penTicket != nil {
		q := p.penTicket.Quote()
		warning = penPriceText(q, vi)
		fill(dst, 754, 297, 366, 51, farmAmber)
		if life && q.Action == r.PenBuyAnimal {
			u.fitLabel(dst, 763, 325, 351, "Xác nhận mua · Thêm 1 con non", 15, bark)
		} else {
			u.fitLabel(dst, 763, 325, 351, fmt.Sprintf("Xác nhận · %d -> %d con · Cấp %d -> %d", q.Capacity, q.NewCapacity, q.Level, q.NewLevel), 15, bark)
		}
	} else {
		mx, my := e.CursorPosition()
		for _, id := range []int{fAct + 2, fAct + 4} {
			if farmActionBox(id-fAct).contains(mx, my) || p.focus == id {
				q := g.displayPenQuote(v, penActionFor(id, v.Mode))
				if !q.Enabled {
					warning = penActionReason(q, vi)
				} else {
					warning = penPriceText(q, vi) + fmt.Sprintf(" · %d->%d", q.Capacity, q.NewCapacity)
				}
				break
			}
		}
	}
	u.fitLabel(dst, 763, 305, 352, warning, 16, bark)
	if v.Mode == r.PenCustom && v.Reason == r.PenReady && !v.Overcrowded() && p.penTicket == nil && !life {
		u.fitLabel(dst, 763, 327, 351, fmt.Sprintf("%s %d · %s %d", penText(vi, "Theo đất", "By area"), v.AreaCapacity, penText(vi, "Neo", "Anchors"), v.AnchorCapacity), 15, farmMuted)
	}
	if life && p.penTicket == nil {
		u.fitLabel(dst, 763, 327, 351, fmt.Sprintf("Sự kiện tới: %d lớn · %d sản phẩm · %d hết tuổi", forecast.Growing, forecast.Producing, forecast.Retiring), 15, farmMuted)
	}
	u.fitLabel(dst, 763, 511, 352, farmPenCollectHint(s.PenCollection(i)), 14, farmMuted)
}
