//go:build !js

package desktop

import (
	"fmt"
	"math"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Persistent target identity comes only from the verified snapshot. For
// legacy Standard pens ID=0 is exact nil metadata, never a wildcard.
type mmoProductiveTarget struct {
	kind      r.Kind
	foot      r.Cell
	id        uint64
	stationID string
}
type mmoProductiveReview struct {
	view    mmoFarmActionView
	action  protocol.CommandType
	payload any
	label   string
}
type mmoProductiveModel struct {
	state     *r.State
	object    r.Object
	pen       r.PenStatus
	feed      r.PenFeedPlan
	products  r.PenCollectPlan
	life      r.PenLifecycleSchedule
	lifecycle []r.AnimalLifecycleView
	hive      r.HiveView
	service   mmoFarmServiceModel
}
type mmoProductiveUI struct {
	open      bool
	target    mmoProductiveTarget
	model     mmoProductiveModel
	animalID  int
	review    *mmoProductiveReview
	selection mmoFarmServiceSelection
}

func mmoProductiveRef(s *r.State, i int) (mmoProductiveTarget, bool) {
	if s == nil || i < 0 || i >= len(s.Objects) {
		return mmoProductiveTarget{}, false
	}
	o := s.Objects[i]
	if o.Kind.Pen() {
		id := uint64(0)
		if o.Pen != nil {
			id = o.Pen.ID
		}
		return mmoProductiveTarget{kind: o.Kind, foot: o.Foot, id: id}, true
	}
	if o.Kind == r.Hive && o.Hive != nil {
		return mmoProductiveTarget{kind: o.Kind, foot: o.Foot, id: o.Hive.ID}, true
	}
	if mmoFarmServiceKind(o.Kind) {
		ref := mmoBuildRef(o)
		return mmoProductiveTarget{kind: o.Kind, foot: o.Foot, id: ref.ObjectID, stationID: ref.StationID}, true
	}
	return mmoProductiveTarget{}, false
}
func mmoProductiveResolve(v mmoFarmActionView, target mmoProductiveTarget) (*r.State, int, bool) {
	if v.state == nil || !target.foot.Valid() {
		return nil, -1, false
	}
	// A private read-only projection provides live feet to the domain's
	// exact door checks, never the persisted or interpolated camera position.
	read := *v.state
	read.Player = v.position
	i := read.Index(target.foot)
	actual, ok := mmoProductiveRef(&read, i)
	if !ok || actual != target {
		return nil, -1, false
	}
	if target.kind.Pen() {
		ref, ok := read.PenRefAt(i)
		return &read, i, ok && read.PenAtDoor(ref)
	}
	if target.kind == r.Hive {
		return &read, i, read.HiveAtDoor(target.id)
	}
	if target.kind == r.Shed {
		return &read, i, read.WarehouseView(i).Near
	}
	return &read, i, read.FarmServiceAtDoor(i)
}
func mmoProductiveNear(v mmoFarmActionView) (mmoProductiveTarget, bool) {
	if v.state == nil {
		return mmoProductiveTarget{}, false
	}
	bestD := 25.*25. + 1
	var target mmoProductiveTarget
	found := false
	for i, o := range v.state.Objects {
		t, ok := mmoProductiveRef(v.state, i)
		if !ok {
			continue
		}
		d := world.Dist2(o.Door().Center(), v.position)
		if d >= bestD {
			continue
		}
		if _, _, ok = mmoProductiveResolve(v, t); ok {
			target, bestD, found = t, d, true
		}
	}
	return target, found
}
func mmoProductiveRead(v mmoFarmActionView, target mmoProductiveTarget) (mmoProductiveModel, bool) {
	read, i, ok := mmoProductiveResolve(v, target)
	if !ok {
		return mmoProductiveModel{}, false
	}
	m := mmoProductiveModel{state: v.state, object: read.Objects[i]}
	if target.kind.Pen() {
		m.pen, ok = read.PenStatusAt(i)
		if !ok {
			return mmoProductiveModel{}, false
		}
		m.feed = read.PlanPenFeed(i)
		m.products = read.PenCollection(i)
		m.life = read.PenLifecycleSchedule(i)
		m.lifecycle = read.PenAnimalLifecycle(i)
	} else if target.kind == r.Hive {
		m.hive, ok = read.HiveViewAt(target.foot)
		if !ok {
			return mmoProductiveModel{}, false
		}
	} else {
		m.service = mmoFarmServiceRead(read, i)
	}
	return m, true
}
func mmoProductiveQuote(v mmoFarmActionView, target mmoProductiveTarget, action protocol.CommandType, animalID int) (mmoProductiveReview, string) {
	read, i, ok := mmoProductiveResolve(v, target)
	if !ok {
		return mmoProductiveReview{}, "Đứng trước đúng cửa công trình"
	}
	p := mmoProductiveReview{view: v, action: action}
	if target.kind.Pen() {
		ref, ok := read.PenRefAt(i)
		if !ok {
			return mmoProductiveReview{}, "Chuồng đã đổi"
		}
		q := protocol.PenTargetPayload{Row: target.foot.Row, Col: target.foot.Col, PenID: target.id}
		p.payload = q
		switch action {
		case protocol.CommandPenBuy, protocol.CommandPenUpgrade, protocol.CommandPenConvert:
			a := r.PenBuyAnimal
			if action == protocol.CommandPenUpgrade {
				a = r.PenUpgrade
			}
			if action == protocol.CommandPenConvert {
				a = r.PenConvertCustom
			}
			quote := read.QuotePenAction(ref, a)
			if !quote.Enabled {
				return mmoProductiveReview{}, penActionReason(quote, true)
			}
			if action == protocol.CommandPenBuy {
				if int64(read.NextAnimal) >= math.MaxInt32 {
					return mmoProductiveReview{}, "Đã đạt giới hạn ID vật nuôi"
				}
				p.label = fmt.Sprintf("Mua 1 con · %d xu · %d/%d", quote.Cost.Coins, quote.HerdCount+1, quote.Capacity)
			} else if action == protocol.CommandPenUpgrade {
				p.label = fmt.Sprintf("Nâng cấp %d -> %d · %d xu + %d gỗ + %d đá · sức chứa %d -> %d", quote.Level, quote.NewLevel, quote.Cost.Coins, quote.Cost.Wood, quote.Cost.Stone, quote.Capacity, quote.NewCapacity)
			} else {
				p.payload = protocol.PenConvertPayload{Row: q.Row, Col: q.Col, PenID: q.PenID, Confirm: true}
				p.label = fmt.Sprintf("Chuyển sân tự do · %d rào + %d cổng · sức chứa %d -> %d", quote.RequiredFence, quote.RequiredGate, quote.Capacity, quote.NewCapacity)
			}
		case protocol.CommandPenFeed, protocol.CommandPenFeedNext:
			plan := read.PlanPenFeed(i)
			n := plan.ToMax
			if action == protocol.CommandPenFeedNext {
				n = plan.ForDawn
			}
			if n <= 0 {
				return mmoProductiveReview{}, "Không cần thêm cám hoặc túi không có cám"
			}
			p.label = fmt.Sprintf("Chuyển %d cám vào máng · %d -> %d", n, plan.Trough, plan.Trough+n)
		case protocol.CommandPenCollect:
			plan := read.PenCollection(i)
			if plan.Taken() <= 0 {
				return mmoProductiveReview{}, "Chưa có sản phẩm hoặc túi đầy"
			}
			p.label = fmt.Sprintf("Thu %d %s + %d hàng cũ · còn %d trong chuồng", plan.ProductToBag, plan.Item.Name(), plan.LegacyToBag, plan.Left())
		case protocol.CommandPenRetire:
			quote := read.QuotePenRetire(ref, animalID)
			if !quote.Enabled {
				if quote.Reason == r.PenActionGoodsRemaining {
					return mmoProductiveReview{}, "Thu hết sản phẩm của con này trước"
				}
				return mmoProductiveReview{}, "Chỉ cho nghỉ con đã hết tuổi và không còn sản phẩm"
			}
			p.payload = protocol.PenRetirePayload{Row: q.Row, Col: q.Col, PenID: q.PenID, AnimalID: animalID, Confirm: true}
			p.label = fmt.Sprintf("Cho con #%d nghỉ vĩnh viễn · đàn %d -> %d · không hoàn xu", animalID, quote.HerdCount, quote.HerdCount-1)
		default:
			return mmoProductiveReview{}, "Lệnh không hỗ trợ tại chuồng"
		}
		return p, ""
	}
	if target.kind != r.Hive {
		return mmoProductiveReview{}, "Không có dịch vụ này"
	}
	p.payload = protocol.HiveTargetPayload{Row: target.foot.Row, Col: target.foot.Col, HiveID: target.id}
	a := r.HiveCollect
	if action == protocol.CommandHiveUpgrade {
		a = r.HiveUpgrade
	} else if action != protocol.CommandHiveCollect {
		return mmoProductiveReview{}, "Lệnh không hỗ trợ tại tổ ong"
	}
	quote, e := read.QuoteHiveAction(r.HiveActionRequest{Action: a, HiveID: target.id, FromCell: target.foot})
	if e != nil || !quote.Ready {
		return mmoProductiveReview{}, quote.Reason
	}
	if a == r.HiveCollect {
		p.label = fmt.Sprintf("Thu %d mật vào túi", quote.Quantity)
	} else {
		p.label = fmt.Sprintf("Nâng tổ %d -> %d · %d xu · sức chứa %d -> %d", quote.LevelBefore, quote.LevelAfter, quote.Price, read.HiveCapacity(quote.LevelBefore), read.HiveCapacity(quote.LevelAfter))
	}
	return p, ""
}

var mmoProductivePanel = box{170, 94, 940, 522}
var mmoProductiveClose = box{980, 106, 118, 42}
var mmoProductiveConfirm = box{785, 556, 300, 45}
var mmoProductiveCancel = box{579, 556, 190, 45}
var mmoProductiveButtons = [7]box{{190, 472, 208, 42}, {407, 472, 208, 42}, {624, 472, 208, 42}, {841, 472, 245, 42}, {190, 521, 208, 42}, {407, 521, 208, 42}, {624, 521, 208, 42}}

func mmoAnimalBox(i int) box { return box{190 + (i%3)*300, 199 + (i/3)*61, 292, 54} }
func (g *mmoShell) closeMMOProductive() {
	g.farmModalClosed(g.productive.open)
	g.productive = mmoProductiveUI{}
}
func (g *mmoShell) beginMMOProductive(action protocol.CommandType) {
	v, ok := g.plainFarmView()
	if !ok {
		g.notice = "Chờ server xác nhận đã dừng."
		return
	}
	p, reason := mmoProductiveQuote(v, g.productive.target, action, g.productive.animalID)
	if reason != "" {
		g.notice = reason
		return
	}
	g.productive.review = &p
	g.notice = p.label
}
func (g *mmoShell) confirmMMOProductive() {
	p := g.productive.review
	if p == nil {
		return
	}
	if !g.sameFarmReviewContext(p.view) {
		g.productive.review = nil
		g.notice = "Trạng thái đã đổi. Chọn lại."
		return
	}
	if g.sendPlainFarmAction(p.view, p.action, p.payload) {
		g.productive.review = nil
	} else if !g.sameFarmReviewContext(p.view) {
		g.productive.review = nil
	} else {
		g.notice = "Chờ server xác nhận đã dừng. Bấm xác nhận lại."
	}
}
func (g *mmoShell) updateMMOProductive(x, y int, click, esc bool) bool {
	p := &g.productive
	if g.townBlocksFarm() || g.journal.ui.open || g.journal.read != nil || g.townShop.open || g.building.open || g.shipping.open || !g.commandAvailable() || !g.loaded.Farm.ModeCommandsBound {
		g.closeMMOProductive()
		return false
	}
	openKey := inpututil.IsKeyJustPressed(e.KeyE)
	if !p.open {
		if !openKey {
			return false
		}
		if mmoMovementInputDown() {
			g.notice = "Dừng lại trước khi tương tác."
			return true
		}
		v, ok := g.plainFarmView()
		if !ok {
			g.notice = "Chờ server xác nhận đã dừng."
			return true
		}
		target, ok := mmoProductiveNear(v)
		if !ok {
			return false
		} // next E specialist (e.g. well/shore)
		model, ok := mmoProductiveRead(v, target)
		if !ok {
			return true
		}
		*p = mmoProductiveUI{open: true, target: target, model: model}
		if mmoFarmServiceKind(target.kind) {
			p.selection = mmoFarmServiceSelectionDefault(model.state, target.kind, model.service)
		}
		if len(model.object.Herd) > 0 {
			p.animalID = model.object.Herd[0].ID
		}
		g.notice = ""
		return true
	}
	if openKey || esc || p.target.kind == r.Shed && inpututil.IsKeyJustPressed(e.KeyI) || click && mmoProductiveClose.contains(x, y) {
		g.closeMMOProductive()
		return true
	}
	if g.inputFocusBlocked || g.commands.retry != nil {
		g.closeMMOProductive()
		return false
	}
	if p.review != nil && !g.sameFarmReviewContext(p.review.view) {
		p.review = nil
		g.notice = "Dữ liệu đã đổi. Chọn lại."
	}
	if p.model.state != g.preview.s {
		v, ok := g.plainFarmView()
		if !ok {
			return true
		}
		m, ok := mmoProductiveRead(v, p.target)
		if !ok {
			g.closeMMOProductive()
			g.notice = "Công trình đã đổi. Đến cửa và mở lại."
			return true
		}
		p.model = m
	}
	if p.review != nil {
		if click && mmoProductiveCancel.contains(x, y) {
			p.review = nil
			return true
		}
		if inpututil.IsKeyJustPressed(e.KeyEnter) || click && mmoProductiveConfirm.contains(x, y) {
			g.confirmMMOProductive()
		}
		return true
	}
	if click && (mmoLogoutBox.contains(x, y)) {
		g.closeMMOProductive()
		return false
	}
	if p.target.kind.Pen() {
		for i, a := range p.model.object.Herd {
			if click && mmoAnimalBox(i).contains(x, y) {
				p.animalID = a.ID
				return true
			}
		}
		if inpututil.IsKeyJustPressed(e.KeyTab) {
			herd := p.model.object.Herd
			if len(herd) > 0 {
				i := 0
				for j, a := range herd {
					if a.ID == p.animalID {
						i = j
						break
					}
				}
				p.animalID = herd[(i+1)%len(herd)].ID
			}
			return true
		}
		keys := [7]e.Key{e.KeyN, e.KeyF, e.KeyD, e.KeyC, e.KeyU, e.KeyV, e.KeyR}
		actions := [7]protocol.CommandType{protocol.CommandPenBuy, protocol.CommandPenFeed, protocol.CommandPenFeedNext, protocol.CommandPenCollect, protocol.CommandPenUpgrade, protocol.CommandPenConvert, protocol.CommandPenRetire}
		for i, action := range actions {
			if inpututil.IsKeyJustPressed(keys[i]) || click && mmoProductiveButtons[i].contains(x, y) {
				g.beginMMOProductive(action)
				return true
			}
		}
	} else if p.target.kind == r.Hive {
		if inpututil.IsKeyJustPressed(e.KeyC) || click && mmoProductiveButtons[0].contains(x, y) {
			g.beginMMOProductive(protocol.CommandHiveCollect)
		}
		if inpututil.IsKeyJustPressed(e.KeyU) || click && mmoProductiveButtons[1].contains(x, y) {
			g.beginMMOProductive(protocol.CommandHiveUpgrade)
		}
	} else {
		return g.updateMMOFarmService(x, y, click)
	}
	return true
}
func mmoLifeStage(a r.AnimalLifeStage) string {
	switch a {
	case r.AnimalJuvenile:
		return "Con non"
	case r.AnimalRetired:
		return "Hết tuổi"
	default:
		return "Trưởng thành"
	}
}
func mmoMinutesETA(now, target int) string {
	if target <= 0 {
		return "--"
	}
	if target <= now {
		return "Đến hạn"
	}
	n := target - now
	return fmt.Sprintf("%dh %02dp", n/60, n%60)
}
func (g *mmoShell) drawMMOProductive(dst *e.Image) {
	p := g.productive
	if !p.open || g.preview == nil || g.townBlocksFarm() {
		return
	}
	m := p.model
	if p.target.kind == r.Shed {
		mocLaDraw(dst, "panel_paper", mmoProductivePanel)
		mocLaDraw(dst, "panel_forest", box{182, 102, 916, 47})
		g.ui.label(dst, 190, 110, "Kho nông trại", 26, mocLaCream)
		g.drawShipButton(dst, mmoProductiveClose, "I / E · Đóng", true, false)
	} else {
		mmoRect(dst, mmoProductivePanel, dark)
		mmoBorder(dst, mmoProductivePanel, wood)
		g.ui.label(dst, 190, 110, r.Catalog[p.target.kind].Name, 26, cream)
		g.button(dst, mmoProductiveClose, "E · Đóng", false)
	}
	if p.target.kind.Pen() {
		nearExpiry := 0
		for _, a := range m.lifecycle {
			if a.NearExpiry {
				nearExpiry++
			}
		}
		g.ui.fitLabel(dst, 190, 149, 780, fmt.Sprintf("Cấp %d · %d/%d con · Non %d / Lớn %d / Hết tuổi %d / Sắp hết %d", m.pen.Level, m.pen.HerdCount, m.pen.Capacity, m.life.Juvenile, m.life.Adult, m.life.Retired, nearExpiry), 20, mint)
		g.ui.fitLabel(dst, 190, 176, 880, fmt.Sprintf("Máng %d/%d cám · Túi %d · Sản phẩm %d · Sự kiện tiếp theo %s", m.feed.Trough, m.feed.Capacity, m.feed.Bag, m.products.Stored(), mmoMinutesETA(m.state.Minutes, m.life.NextEventMinute)), 18, cream)
		for i, a := range m.object.Herd {
			b := mmoAnimalBox(i)
			c := track
			if p.animalID == a.ID {
				c = maize
			}
			mmoRect(dst, b, c)
			// Reuse the actual adult chicken/cow art for every life stage,
			// just like the existing offline panel (no invented juvenile sprite).
			if g.preview.animals != nil {
				sprite := farm.Chicken
				if p.target.kind == r.Barn {
					sprite = farm.Cow
				}
				g.preview.animals.Draw(dst, sprite, float64(b.x+22), float64(b.y+31), 1, 0, a.ID, true, 0, false)
			} else if m.products.Item >= 0 {
				g.preview.farmIcon(dst, m.products.Item, float64(b.x+20), float64(b.y+24))
			}
			label := fmt.Sprintf("#%d · %s · %d/%d", a.ID, mmoLifeStage(a.LifeStage), a.Goods, m.state.PenGoodsCapacity(p.target.kind))
			status := fmt.Sprintf("Sự kiện %s · Hết tuổi %s", mmoMinutesETA(m.state.Minutes, m.life.Animals[i].NextEventMinute), mmoMinutesETA(m.state.Minutes, m.life.Animals[i].NextExpiryMinute))
			if i < len(m.lifecycle) {
				v := m.lifecycle[i]
				if v.Stage == r.AnimalJuvenile {
					label = fmt.Sprintf("#%d · Non · Đã ăn %d/%d bữa", a.ID, v.GrowthMeals, v.GrowthRequired)
				}
				if v.Stage == r.AnimalAdult && v.Goods >= m.state.PenGoodsCapacity(p.target.kind) {
					status = "Đầy · Thu để tiếp tục · Hết tuổi " + mmoMinutesETA(m.state.Minutes, v.RetireMinute)
				}
				if v.Stage == r.AnimalRetired {
					if v.Goods > 0 {
						status = "Hết tuổi · Thu hết sản phẩm trước"
					} else {
						status = "Hết tuổi · Có thể cho nghỉ"
					}
				}
			}
			g.ui.fitLabel(dst, float64(b.x+43), float64(b.y+4), float64(b.w-49), label, 17, ink)
			g.ui.fitLabel(dst, float64(b.x+43), float64(b.y+28), float64(b.w-49), status, 15, ink)
		}
		g.ui.fitLabel(dst, 190, 448, 895, fmt.Sprintf("Kỳ tới: dự kiến %d con tạo sản phẩm · cần thêm %d cám", m.life.Forecast.Producing, m.life.Forecast.NeedsFeed), 17, cream)
		if p.review == nil {
			labels := [7]string{"N · Mua con", fmt.Sprintf("F · Đầy máng +%d", m.feed.ToMax), fmt.Sprintf("D · Cám kỳ tới +%d", m.feed.ForDawn), fmt.Sprintf("C · Thu %d", m.products.Taken()), "U · Nâng cấp", "V · Sân tự do", "R · Cho nghỉ con"}
			for i, label := range labels {
				g.button(dst, mmoProductiveButtons[i], label, false)
			}
		}
	} else if p.target.kind == r.Hive {
		g.ui.label(dst, 190, 153, fmt.Sprintf("Cấp %d · %d ong · %d/%d mật", m.hive.Level, m.hive.Bees, m.hive.Honey, m.hive.Capacity), 23, mint)
		g.preview.farmIcon(dst, r.HoneyItem, 230, 228)
		g.ui.label(dst, 270, 207, fmt.Sprintf("Kỳ tiếp theo %s", mmoMinutesETA(m.state.Minutes, m.hive.NextReadyMinute)), 22, cream)
		if p.review == nil {
			g.button(dst, mmoProductiveButtons[0], "C · Thu mật", false)
			g.button(dst, mmoProductiveButtons[1], "U · Nâng cấp", false)
		}
	} else {
		g.drawMMOFarmService(dst)
	}
	if p.review != nil {
		reviewColor := maize
		if p.target.kind == r.Shed {
			reviewColor = mocLaInk
		}
		g.ui.fitLabel(dst, 190, 488, 892, p.review.label, 21, reviewColor)
		g.button(dst, mmoProductiveConfirm, "Enter · Xác nhận", true)
		g.button(dst, mmoProductiveCancel, "Hủy", false)
	} else {
		label := "Theo lần đọc server · Thời gian tự cập nhật khi kết nối"
		if p.target.kind.Pen() {
			label = "Tab chọn con · Giờ theo lần đọc server · Tự cập nhật khi kết nối"
		}
		textColor := cream
		if p.target.kind == r.Shed {
			textColor = mocLaMuted
		}
		g.ui.fitLabel(dst, 190, 580, 865, label, 17, textColor)
	}
}
