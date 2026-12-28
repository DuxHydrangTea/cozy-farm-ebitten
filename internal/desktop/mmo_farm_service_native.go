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

type mmoFarmServiceModel struct {
	warehouse               r.WarehouseView
	maxDeposit, maxWithdraw map[r.FarmItem]int
	silo                    r.SiloView
	legacy                  r.LegacyBatchPlan
	jobs                    []r.ProcessingJob
}
type mmoServiceChoice struct {
	item   r.FarmItem
	crop   r.Crop
	recipe int
}
type mmoFarmServiceSelection struct {
	choice         mmoServiceChoice
	selected       bool
	page, quantity int
	jobID          uint64
	withdraw       bool
}

func mmoFarmServiceKind(k r.Kind) bool {
	switch k {
	case r.Shed, r.Silo, r.Glass, r.Mill, r.Windmill, r.Stall:
		return true
	}
	return false
}
func mmoFarmServiceRead(s *r.State, i int) mmoFarmServiceModel {
	m := mmoFarmServiceModel{}
	switch s.Objects[i].Kind {
	case r.Shed:
		m.warehouse = s.WarehouseView(i)
		m.maxDeposit = make(map[r.FarmItem]int)
		m.maxWithdraw = make(map[r.FarmItem]int)
		for _, choice := range mmoFarmServiceChoices(s, r.Shed) {
			item := choice.item
			m.maxDeposit[item] = s.WarehouseMaxDeposit(i, item)
			m.maxWithdraw[item] = s.WarehouseMaxWithdraw(i, item)
		}
	case r.Silo:
		m.silo = s.SiloView(i)
	case r.Glass:
		m.legacy = s.PlanLegacyBatch(i)
	case r.Mill, r.Windmill:
		m.legacy = s.PlanLegacyBatch(i)
		m.jobs = s.ProcessingJobs(i)
	}
	return m
}
func mmoFarmServiceChoices(s *r.State, k r.Kind) []mmoServiceChoice {
	var choices []mmoServiceChoice
	switch k {
	case r.Shed:
		for i := 0; i <= int(r.HoneyItem); i++ {
			item := r.FarmItem(i)
			if item.Valid() && (s.BagQty(item) > 0 || s.WarehouseQty(item) > 0) {
				choices = append(choices, mmoServiceChoice{item: item})
			}
		}
	case r.Glass:
		for _, crop := range r.Crops() {
			choices = append(choices, mmoServiceChoice{crop: crop, item: r.ProduceItem(crop)})
		}
	case r.Mill, r.Windmill:
		for kind := 0; kind < 2; kind++ {
			for _, crop := range r.TimedRecipeCrops(kind) {
				choices = append(choices, mmoServiceChoice{crop: crop, recipe: kind, item: r.ProduceItem(crop)})
			}
		}
	}
	return choices
}
func mmoFarmServiceSelectionDefault(s *r.State, k r.Kind, m mmoFarmServiceModel) mmoFarmServiceSelection {
	q := mmoFarmServiceSelection{quantity: 1}
	choices := mmoFarmServiceChoices(s, k)
	if len(choices) > 0 {
		q.choice = choices[0]
		q.selected = true
	}
	if len(m.jobs) > 0 {
		q.jobID = m.jobs[0].ID
	}
	return q
}
func mmoServiceAmountList(lines []r.ItemAmount) string {
	var labels []string
	for _, a := range lines {
		labels = append(labels, fmt.Sprintf("%d %s", a.Quantity, a.Item.Name()))
	}
	return strings.Join(labels, " + ")
}
func mmoServiceExchangeLabel(plan r.FarmBatchPlan) string {
	return fmt.Sprintf("%d %s -> %d %s", plan.Need, plan.Input.Name(), plan.Give, plan.Output.Name())
}
func mmoFarmServiceQuote(v mmoFarmActionView, target mmoProductiveTarget, action protocol.CommandType, q mmoFarmServiceSelection) (mmoProductiveReview, string) {
	read, i, ok := mmoProductiveResolve(v, target)
	if !ok || !mmoFarmServiceKind(target.kind) {
		return mmoProductiveReview{}, "Đứng trước đúng cửa công trình"
	}
	o := read.Objects[i]
	ref := mmoBuildRef(o)
	p := mmoProductiveReview{view: v, action: action}
	fail := func(reason string) (mmoProductiveReview, string) { return mmoProductiveReview{}, reason }
	switch action {
	case protocol.CommandWarehouseDeposit, protocol.CommandWarehouseWithdraw:
		if target.kind != r.Shed || !q.selected || !q.choice.item.Valid() {
			return fail("Chọn vật phẩm trong kho/túi")
		}
		a := r.WarehouseDeposit
		if action == protocol.CommandWarehouseWithdraw {
			a = r.WarehouseWithdraw
		}
		quote := read.QuoteWarehouseAction(i, a, q.choice.item, q.quantity)
		if !quote.Enabled {
			return fail("Số lượng không hợp lệ hoặc kho/túi không đủ chỗ")
		}
		p.payload = protocol.WarehouseTransferPayload{WarehouseID: target.id, Row: target.foot.Row, Col: target.foot.Col, ItemID: int(q.choice.item), Quantity: q.quantity}
		p.label = fmt.Sprintf("%d %s · Túi %d -> %d · Kho %d -> %d", q.quantity, q.choice.item.Name(), quote.Bag, quote.BagAfter, quote.Stored, quote.StoredAfter)
	case protocol.CommandSiloDeposit, protocol.CommandSiloWithdraw, protocol.CommandSiloToggleAuto:
		if target.kind != r.Silo {
			return fail("Không đúng silo")
		}
		a := r.SiloDeposit
		n := q.quantity
		if action == protocol.CommandSiloWithdraw {
			a = r.SiloWithdraw
		}
		if action == protocol.CommandSiloToggleAuto {
			a = r.SiloToggleAuto
			n = 0
		}
		quote := read.QuoteSiloAction(i, a, n)
		if !quote.Enabled {
			return fail("Số lượng cám hoặc sức chứa không đủ")
		}
		if a == r.SiloToggleAuto {
			p.payload = protocol.SiloTogglePayload{Target: ref}
			label := "Tắt"
			if quote.NewAuto {
				label = "Bật"
			}
			p.label = label + " cấp cám tự động"
		} else {
			p.payload = protocol.SiloTransferPayload{Target: ref, Quantity: n}
			verb := "Cất"
			if a == r.SiloWithdraw {
				verb = "Lấy"
			}
			p.label = fmt.Sprintf("%s %d cám dự trữ chung", verb, n)
		}
	case protocol.CommandGreenhouseSeed:
		if target.kind != r.Glass || !q.selected || !q.choice.crop.Valid() {
			return fail("Chọn giống cây")
		}
		plan := read.PlanGreenhouseSeed(i, q.choice.crop)
		if plan.Status != r.FarmBatchReady {
			return fail("Thiếu nông sản hoặc túi đầy")
		}
		p.payload = protocol.GreenhouseSeedPayload{Target: ref, CropID: uint8(q.choice.crop)}
		p.label = mmoServiceExchangeLabel(plan)
	case protocol.CommandStationStart:
		if target.kind != r.Mill && target.kind != r.Windmill || !q.selected {
			return fail("Chọn công thức chế biến")
		}
		// Native PreviewStationStart constructs only a transient read quote
		// ticket. Extract the value job and discard/cancel immediately; it
		// never reaches Commit, the shell, or the wire.
		ticket, e := read.PreviewStationStart(i, q.choice.recipe, q.choice.crop, q.quantity)
		if e != nil {
			return fail("Thiếu nguyên liệu hoặc hàng đợi đã đầy")
		}
		job := ticket.Job()
		ticket.Cancel()
		p.payload = protocol.StationStartPayload{Target: ref, RecipeKind: uint8(q.choice.recipe), CropID: uint8(q.choice.crop), Batches: q.quantity}
		p.label = fmt.Sprintf("Nạp %s · dự kiến %s · %s", mmoServiceAmountList(job.Inputs), mmoServiceAmountList(job.Outputs), mmoMinutesETA(read.Minutes, job.ReadyMinute))
	case protocol.CommandStationCollect:
		if target.kind != r.Mill && target.kind != r.Windmill || ref.StationID == "" || q.jobID == 0 {
			return fail("Chọn mẻ chế biến đã xong")
		}
		var job r.ProcessingJob
		for _, j := range read.ProcessingJobs(i) {
			if j.ID == q.jobID {
				job = j
				break
			}
		}
		if job.ID == 0 || job.Phase(read.Minutes) != r.ProcessingReady {
			return fail("Mẻ chưa hoàn thành")
		}
		ticket, e := read.PreviewStationCollect(i, q.jobID)
		if e != nil {
			return fail("Túi không đủ chỗ để thu mẻ")
		}
		ticket.Cancel()
		p.payload = protocol.StationCollectPayload{Target: ref, JobID: q.jobID}
		p.label = "Thu " + mmoServiceAmountList(job.Outputs)
	case protocol.CommandLegacyBatchStart, protocol.CommandLegacyBatchSell:
		if target.kind != r.Glass && target.kind != r.Mill && target.kind != r.Windmill {
			return fail("Không có mẻ gỗ ở đây")
		}
		plan := read.PlanLegacyBatch(i)
		if action == protocol.CommandLegacyBatchStart {
			if !plan.CanStart {
				return fail("Mẻ cũ đang chạy hoặc chưa đủ gỗ")
			}
			p.label = fmt.Sprintf("Bắt đầu mẻ cũ · %d gỗ", plan.Cost)
		} else {
			if !plan.CanSell {
				return fail("Mẻ cũ chưa hoàn thành")
			}
			p.label = fmt.Sprintf("Bán %d hàng cũ · +%d xu", plan.Stored, plan.Value)
		}
		p.payload = protocol.LegacyBatchPayload{Kind: int(target.kind), Row: target.foot.Row, Col: target.foot.Col}
	case protocol.CommandStallMaterialSell:
		if target.kind != r.Stall {
			return fail("Không đúng quầy vật liệu")
		}
		plan := read.PlanStallMaterialSale(i, q.quantity)
		if !plan.Ready {
			return fail("Thiếu gỗ hoặc vượt giới hạn xu")
		}
		p.payload = protocol.StallMaterialSalePayload{Row: target.foot.Row, Col: target.foot.Col, Quantity: q.quantity}
		p.label = fmt.Sprintf("Bán %d gỗ · +%d xu · còn %d gỗ", plan.Quantity, plan.Value, plan.Keep)
	default:
		return fail("Lệnh không hỗ trợ tại công trình này")
	}
	return p, ""
}
func (g *mmoShell) beginMMOFarmService(action protocol.CommandType) {
	v, ok := g.plainFarmView()
	if !ok {
		g.notice = "Chờ server xác nhận đã dừng."
		return
	}
	p, reason := mmoFarmServiceQuote(v, g.productive.target, action, g.productive.selection)
	if reason != "" {
		g.notice = reason
		return
	}
	g.productive.review = &p
	g.notice = p.label
}

var mmoServiceQtyBoxes = [6]box{{190, 417, 80, 38}, {278, 417, 80, 38}, {366, 417, 80, 38}, {454, 417, 80, 38}, {542, 417, 80, 38}, {630, 417, 109, 38}}
var mmoServicePagePrev = box{190, 378, 130, 32}
var mmoServicePageNext = box{608, 378, 131, 32}

func mmoServiceChoiceBox(i int) box { return box{190 + (i%2)*279, 198 + (i/2)*29, 274, 27} }

// Warehouse rows use the original 32px item icon, with room for its shadow;
// input and Draw share exactly the same expanded cell.
func mmoServiceChoiceArea(k r.Kind, i int) box {
	if k == r.Shed {
		return box{190 + (i%3)*298, 195 + (i/3)*44, 288, 40}
	}
	return mmoServiceChoiceBox(i)
}
func mmoServiceJobBox(i int) box { return box{760, 240 + i*76, 326, 67} }

const mmoServicePageSize = 12

func mmoServiceMax(s *r.State, target mmoProductiveTarget, q mmoFarmServiceSelection, m mmoFarmServiceModel) int {
	switch target.kind {
	case r.Shed:
		if !q.selected {
			return 0
		}
		if q.withdraw {
			return m.maxWithdraw[q.choice.item]
		}
		return m.maxDeposit[q.choice.item]
	case r.Silo:
		if q.withdraw {
			return m.silo.WithdrawMax
		}
		return m.silo.DepositMax
	case r.Stall:
		return max(0, min(s.Wood, (s.CoinBalanceLimit()-s.Coins)/max(1, s.StallMaterialUnitPrice())))
	case r.Mill, r.Windmill:
		return 10
	default:
		return 1
	}
}
func (g *mmoShell) updateMMOFarmService(x, y int, click bool) bool {
	p := &g.productive
	s := p.model.state
	q := &p.selection
	k := p.target.kind
	m := p.model.service
	choices := mmoFarmServiceChoices(s, k)
	pages := max(1, (len(choices)+mmoServicePageSize-1)/mmoServicePageSize)
	q.page = min(q.page, pages-1)
	if click && mmoServicePagePrev.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyPageUp) {
		q.page = max(0, q.page-1)
		return true
	}
	if click && mmoServicePageNext.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyPageDown) {
		q.page = min(pages-1, q.page+1)
		return true
	}
	for i := q.page * mmoServicePageSize; i < min(len(choices), (q.page+1)*mmoServicePageSize); i++ {
		if click && mmoServiceChoiceArea(k, i%mmoServicePageSize).contains(x, y) {
			q.choice = choices[i]
			q.selected = true
			q.quantity = 1
			return true
		}
	}
	for i, j := range m.jobs {
		if click && mmoServiceJobBox(i).contains(x, y) {
			q.jobID = j.ID
			return true
		}
	}
	if k != r.Glass {
		for i, b := range mmoServiceQtyBoxes {
			if click && b.contains(x, y) {
				maximum := max(1, mmoServiceMax(s, p.target, *q, m))
				switch i {
				case 0:
					q.quantity = 1
				case 1:
					q.quantity = max(1, q.quantity-1)
				case 2:
					q.quantity = min(maximum, q.quantity+1)
				case 3:
					if k == r.Mill || k == r.Windmill {
						q.quantity = min(maximum, 5)
					} else {
						q.quantity = min(maximum, 10)
					}
				case 4:
					if k == r.Mill || k == r.Windmill {
						q.quantity = min(maximum, 10)
					} else {
						q.quantity = min(maximum, 100)
					}
				case 5:
					q.quantity = maximum
				}
				return true
			}
		}
	}
	button := func(i int, key e.Key) bool {
		return click && mmoProductiveButtons[i].contains(x, y) || inpututil.IsKeyJustPressed(key)
	}
	switch k {
	case r.Shed, r.Silo:
		if button(0, e.KeyD) {
			q.withdraw = false
			q.quantity = 1
			return true
		}
		if button(1, e.KeyW) {
			q.withdraw = true
			q.quantity = 1
			return true
		}
		if button(2, e.KeyC) {
			action := protocol.CommandWarehouseDeposit
			if k == r.Silo {
				action = protocol.CommandSiloDeposit
			}
			if q.withdraw {
				if k == r.Silo {
					action = protocol.CommandSiloWithdraw
				} else {
					action = protocol.CommandWarehouseWithdraw
				}
			}
			g.beginMMOFarmService(action)
			return true
		}
		if k == r.Silo && button(3, e.KeyT) {
			g.beginMMOFarmService(protocol.CommandSiloToggleAuto)
			return true
		}
	case r.Glass:
		if button(0, e.KeyG) {
			g.beginMMOFarmService(protocol.CommandGreenhouseSeed)
			return true
		}
		if button(2, e.KeyL) {
			g.beginMMOFarmService(protocol.CommandLegacyBatchStart)
			return true
		}
		if button(3, e.KeyS) {
			g.beginMMOFarmService(protocol.CommandLegacyBatchSell)
			return true
		}
	case r.Mill, r.Windmill:
		if button(0, e.KeyG) {
			g.beginMMOFarmService(protocol.CommandStationStart)
			return true
		}
		if button(1, e.KeyC) {
			g.beginMMOFarmService(protocol.CommandStationCollect)
			return true
		}
		if button(2, e.KeyL) {
			g.beginMMOFarmService(protocol.CommandLegacyBatchStart)
			return true
		}
		if button(3, e.KeyS) {
			g.beginMMOFarmService(protocol.CommandLegacyBatchSell)
			return true
		}
	case r.Stall:
		if button(0, e.KeyC) {
			g.beginMMOFarmService(protocol.CommandStallMaterialSell)
			return true
		}
	}
	return true
}
func (g *mmoShell) drawMMOFarmService(dst *e.Image) {
	p := g.productive
	s := p.model.state
	q := p.selection
	k := p.target.kind
	m := p.model.service
	switch k {
	case r.Shed:
		g.ui.fitLabel(dst, 190, 153, 895, fmt.Sprintf("Kho chung %d/%d ô · Trống %d · Gỗ cũ %d (chưa có lệnh online)", m.warehouse.Used, m.warehouse.Capacity, m.warehouse.Free, m.warehouse.StoredWood), 20, mocLaInk)
	case r.Silo:
		auto := "Tắt"
		if m.silo.Auto {
			auto = "Bật"
		}
		g.ui.fitLabel(dst, 190, 153, 895, fmt.Sprintf("Cám chung %d/%d · Túi %d · Tự động: %s · %d chuồng trong vùng", m.silo.Reserve, m.silo.Capacity, m.silo.Bag, auto, m.silo.CoveredPens), 20, mint)
	case r.Glass:
		g.ui.label(dst, 190, 153, "Tách giống từ nông sản", 20, mint)
	case r.Mill, r.Windmill:
		g.ui.fitLabel(dst, 190, 153, 895, fmt.Sprintf("Hàng đợi %d/%d · Mẻ đã hoàn thành mới thu vào túi", len(m.jobs), r.ProcessingQueueCapacity), 20, mint)
	case r.Stall:
		g.ui.label(dst, 190, 153, fmt.Sprintf("Gỗ %d · %d xu mỗi gỗ", s.Wood, s.StallMaterialUnitPrice()), 22, mint)
	}
	choices := mmoFarmServiceChoices(s, k)
	pages := max(1, (len(choices)+mmoServicePageSize-1)/mmoServicePageSize)
	page := min(q.page, pages-1)
	for i := page * mmoServicePageSize; i < min(len(choices), (page+1)*mmoServicePageSize); i++ {
		v := choices[i]
		b := mmoServiceChoiceArea(k, i%mmoServicePageSize)
		c := track
		if q.selected && q.choice == v {
			c = maize
		}
		if k == r.Shed {
			sprite := "slot_normal"
			if q.selected && q.choice == v {
				sprite = "slot_selected"
			}
			mocLaDrawScale(dst, sprite, b, 1)
		} else {
			mmoRect(dst, b, c)
		}
		iconX, iconY, labelY := b.x+17, b.y+13, b.y+4
		if k == r.Shed {
			iconX, iconY, labelY = b.x+22, b.y+20, b.y+10
		}
		g.preview.farmIcon(dst, v.item, float64(iconX), float64(iconY))
		label := v.item.Name()
		if k == r.Shed {
			label += fmt.Sprintf(" · Túi %d / Kho %d", s.BagQty(v.item), s.WarehouseQty(v.item))
		} else if k == r.Glass {
			label += fmt.Sprintf(" · %d", s.BagQty(v.item))
		} else {
			label = v.crop.Name()
		}
		start := 38
		if k == r.Shed {
			start = 44
		}
		g.ui.fitLabel(dst, float64(b.x+start), float64(labelY), float64(b.w-start-5), label, 16, ink)
	}
	if pages > 1 {
		g.button(dst, mmoServicePagePrev, "PgUp · Trước", false)
		g.button(dst, mmoServicePageNext, "PgDn · Sau", false)
		color := cream
		if k == r.Shed {
			color = mocLaInk
		}
		g.ui.label(dst, 425, 382, fmt.Sprintf("%d/%d", page+1, pages), 17, color)
	}
	if k == r.Glass && q.selected {
		plan := s.PlanGreenhouseSeed(s.Index(p.target.foot), q.choice.crop)
		g.ui.fitLabel(dst, 760, 200, 326, mmoServiceExchangeLabel(plan), 18, cream)
	}
	if k == r.Mill || k == r.Windmill {
		for i, j := range m.jobs {
			b := mmoServiceJobBox(i)
			g.button(dst, b, fmt.Sprintf("#%d · %s", j.ID, mmoMinutesETA(s.Minutes, j.ReadyMinute)), q.jobID == j.ID)
			g.ui.fitLabel(dst, float64(b.x+8), float64(b.y+38), float64(b.w-16), mmoServiceAmountList(j.Outputs), 16, ink)
		}
	}
	if k == r.Glass || k == r.Mill || k == r.Windmill {
		g.ui.fitLabel(dst, 760, 396, 326, fmt.Sprintf("Mẻ cũ: %d hàng · %dp còn lại", m.legacy.Stored, m.legacy.MinutesLeft), 17, cream)
	}
	if p.review != nil {
		return
	}
	if k != r.Glass {
		labels := [6]string{"1", "-1", "+1", "10", "100", "Tối đa"}
		if k == r.Mill || k == r.Windmill {
			labels[3], labels[4] = "5", "10"
		}
		for i, b := range mmoServiceQtyBoxes {
			g.button(dst, b, labels[i], false)
		}
		color := cream
		if k == r.Shed {
			color = mocLaInk
		}
		g.ui.fitLabel(dst, 760, 425, 320, fmt.Sprintf("Số lượng %d", q.quantity), 19, color)
	}
	switch k {
	case r.Shed, r.Silo:
		g.button(dst, mmoProductiveButtons[0], "D · Cất", !q.withdraw)
		g.button(dst, mmoProductiveButtons[1], "W · Lấy", q.withdraw)
		g.button(dst, mmoProductiveButtons[2], "C · Xem chuyển", false)
		if k == r.Silo {
			g.button(dst, mmoProductiveButtons[3], "T · Cám tự động", false)
		}
	case r.Glass:
		g.button(dst, mmoProductiveButtons[0], "G · Tách giống", false)
		g.button(dst, mmoProductiveButtons[2], "L · Bắt đầu mẻ cũ", false)
		g.button(dst, mmoProductiveButtons[3], "S · Bán mẻ cũ", false)
	case r.Mill, r.Windmill:
		g.button(dst, mmoProductiveButtons[0], "G · Bắt đầu mẻ", false)
		g.button(dst, mmoProductiveButtons[1], "C · Thu mẻ", false)
		g.button(dst, mmoProductiveButtons[2], "L · Bắt đầu mẻ cũ", false)
		g.button(dst, mmoProductiveButtons[3], "S · Bán mẻ cũ", false)
	case r.Stall:
		g.button(dst, mmoProductiveButtons[0], "C · Bán gỗ", false)
	}
}
