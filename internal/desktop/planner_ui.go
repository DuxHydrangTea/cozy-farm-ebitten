package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/planner"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
)

type planStage uint8

const (
	planCalendar planStage = iota
	planDraft
	planPrep
)

type planCmd uint8

const (
	planNoCmd planCmd = iota
	planEdit
	planKept
	planPlotsMinus
	planPlotsPlus
	planFertMinus
	planFertPlus
	planStarter
	planDay
	planKeep
	planUndo
	planPlainMinus
	planPlainPlus
	planCareMinus
	planCarePlus
	planPickup
	planRedo
	planForget
	planConfirm
	planCancel
)

type plannerView struct {
	mode, prepBack     planStage
	origin             panel
	row                int
	focus              planCmd
	draft              planner.Draft
	prep               planner.Prep
	review             planner.PickupReview
	epoch              uint64
	forget             bool
	fresh, chestDirect bool
	smokeReview        bool
	shown              planner.Pickup
	result             string
}

func (g *Game) planClear() {
	v := &g.planning
	armed := v.review.Quote().Status == planner.PickupReady || v.forget
	v.review.Clear()
	v.epoch++
	v.fresh, v.forget = false, false
	v.result = ""
	if armed || v.focus == planConfirm || v.focus == planCancel {
		v.focus = planDefault(v.mode)
	}
	if g.pressedButton >= planHitBack && g.pressedButton <= planHitCmd+int(planCancel) {
		g.pressedButton = 0
	}
}

func planDefault(m planStage) planCmd {
	switch m {
	case planDraft:
		return planPlotsPlus
	case planPrep:
		return planPlainPlus
	}
	return planEdit
}

func (g *Game) planMode(m planStage) {
	g.planClear()
	v := &g.planning
	v.mode, v.focus = m, planDefault(m)
	if v.row < 1 || v.row >= planner.CropCount {
		v.row = farm.CropWheat
	}
}

func (g *Game) planOpen() {
	if g.menu != playing {
		return
	}
	g.planMode(planCalendar)
	g.planning.origin, g.planning.chestDirect = playing, false
	g.enter(planning)
}

func (g *Game) planOpenPrepFromChest() {
	if g.menu != chest || g.activities.armed {
		return
	}
	if !world.ChestNear(world.Area(g.state.Area), g.state.Player) {
		g.activities.result = g.tr("Stand by the farmhouse chest.", "Hãy đến gần rương cạnh nhà.")
		return
	}
	if !g.planning.prep.Kept() {
		g.activities.result = g.tr("Keep a sowing list in the Calendar first.", "Hãy lưu danh sách gieo trong Lịch trước.")
		return
	}
	g.planMode(planPrep)
	if n := g.planning.prep.Plan.Focus; n > 0 && n < planner.CropCount {
		g.planning.row = n
	}
	g.planning.origin, g.planning.chestDirect = chest, true
	g.enter(planning)
}

func (g *Game) planContext() planner.PickupContext {
	v := &g.planning
	return planner.PickupContext{FromChest: g.menu == planning && v.mode == planPrep && v.origin == chest && v.chestDirect,
		ChestBusy: g.activities.armed, ProfileRevision: v.epoch}
}

func (g *Game) planPaint() {
	if g.opt.Smoke && g.planning.smokeReview {
		// Establish the synthetic display after the window's first Layout has
		// cleared presentation state. Never confirm or move any stock here.
		v := &g.planning
		v.smokeReview = false
		if v.review.Begin(&g.state, v.prep, g.planContext()) == planner.PickupReviewed {
			v.focus = planCancel
		}
	}
	v := &g.planning
	v.fresh = true
	v.shown = planner.Pickup{}
	if v.mode == planPrep {
		v.shown = planner.PickupQuote(&g.state, v.prep, g.planContext())
	}
}

func (g *Game) planExit() {
	v := &g.planning
	if v.review.Quote().Status == planner.PickupReady || v.forget {
		g.planClear()
		return
	}
	if v.origin == chest && v.mode == planDraft {
		v.draft = planner.Draft{}
		g.planMode(planPrep)
		return
	}
	if v.origin == chest {
		g.planClear()
		g.activityClear()
		g.enter(chest)
		return
	}
	if v.mode == planPrep {
		g.planMode(v.prepBack)
		return
	}
	if v.mode == planDraft {
		v.draft = planner.Draft{}
		g.planMode(planCalendar)
		return
	}
	g.planClear()
	if v.origin == plazaPanel {
		g.plaza.wait = true
		g.plazaCancelPointer()
		g.enter(plazaPanel)
		return
	}
	g.enter(playing)
}

const (
	planHitBack = 105
	planHitRow  = 106
	planHitCmd  = 115
)

func planBox(w int) box       { return box{(w - 744) / 2, 62, 744, 476} }
func planBackBox(w int) box   { b := planBox(w); return box{b.x + 637, b.y + 20, 82, 33} }
func planRowBox(w, c int) box { b := planBox(w); return box{b.x + 22, b.y + 100 + (c-1)*39, 307, 34} }
func planCmdBox(w, index, count int) box {
	b := planBox(w)
	cell := 698 / count
	return box{b.x + 23 + index*cell, b.y + 403, cell - 7, 36}
}

func (g *Game) planCommands() []planCmd {
	v := &g.planning
	if v.forget || v.review.Quote().Status == planner.PickupReady {
		return []planCmd{planConfirm, planCancel}
	}
	switch v.mode {
	case planCalendar:
		return []planCmd{planEdit, planKept}
	case planDraft:
		return []planCmd{planPlotsMinus, planPlotsPlus, planFertMinus, planFertPlus, planStarter, planDay, planUndo, planKeep}
	case planPrep:
		if v.prep.Day < g.state.Day {
			return []planCmd{planRedo, planForget}
		}
		if v.origin == chest && v.chestDirect {
			return []planCmd{planPlainMinus, planPlainPlus, planCareMinus, planCarePlus, planPickup, planForget}
		}
		return []planCmd{planPlainMinus, planPlainPlus, planCareMinus, planCarePlus, planForget}
	}
	return nil
}

func (g *Game) planHit(x, y int) int {
	v := &g.planning
	if planBackBox(g.w).contains(x, y) {
		return planHitBack
	}
	if !v.forget && v.review.Quote().Status != planner.PickupReady {
		for c := 1; c < planner.CropCount; c++ {
			if planRowBox(g.w, c).contains(x, y) {
				return planHitRow + c
			}
		}
	}
	list := g.planCommands()
	for n, cmd := range list {
		if planCmdBox(g.w, n, len(list)).contains(x, y) {
			return planHitCmd + int(cmd)
		}
	}
	return 0
}

func (g *Game) planCan(cmd planCmd) bool {
	v := &g.planning
	switch cmd {
	case planEdit, planStarter, planCancel, planConfirm:
		return true
	case planKept, planForget:
		return v.prep.Kept()
	case planRedo:
		return v.prep.Kept() && v.prep.Day < g.state.Day
	case planPlotsMinus:
		return v.draft.Plots[v.row] > 0
	case planPlotsPlus:
		return v.draft.Plots[v.row] < planner.MaxPlots
	case planFertMinus:
		return v.draft.Amended[v.row] > 0
	case planFertPlus:
		return v.draft.Amended[v.row] < v.draft.Plots[v.row]
	case planDay:
		return g.state.Day < farm.LastDay
	case planUndo:
		return v.draft.CanUndo()
	case planKeep:
		for c := 1; c < planner.CropCount; c++ {
			if v.draft.Plots[c] > 0 {
				return true
			}
		}
	case planPlainMinus, planPlainPlus, planCareMinus, planCarePlus:
		if v.prep.Day != g.state.Day {
			return false
		}
		count, limit := v.prep.MarkBounds(v.row, cmd == planCareMinus || cmd == planCarePlus)
		if cmd == planPlainPlus || cmd == planCarePlus {
			return count < limit
		}
		return count > 0
	case planPickup:
		return planner.PickupQuote(&g.state, v.prep, g.planContext()).Status == planner.PickupReady
	}
	return false
}

func (g *Game) planApply(cmd planCmd) {
	v := &g.planning
	if !v.fresh || !g.planCan(cmd) {
		return
	}
	v.result = ""
	switch cmd {
	case planEdit:
		v.draft = planner.Draft{Plan: planner.Plan{Focus: v.row}}
		g.planMode(planDraft)
	case planKept:
		v.prepBack = planCalendar
		if n := v.prep.Plan.Focus; n > 0 && n < planner.CropCount {
			v.row = n
		}
		g.planMode(planPrep)
	case planPlotsMinus, planPlotsPlus, planFertMinus, planFertPlus:
		delta := -1
		if cmd == planPlotsPlus || cmd == planFertPlus {
			delta = 1
		}
		v.draft.Adjust(v.row, delta, cmd == planFertMinus || cmd == planFertPlus)
	case planStarter:
		v.draft.Starter(&g.state)
		v.row = farm.CropWheat
	case planDay:
		v.draft.Tomorrow = !v.draft.Tomorrow
	case planUndo:
		if v.draft.Undo() && v.draft.Focus > 0 && v.draft.Focus < planner.CropCount {
			v.row = v.draft.Focus
		}
	case planKeep:
		v.draft.Focus = v.row
		if v.prep.Keep(&g.state, v.draft) {
			v.prepBack = planDraft
			v.chestDirect = false
			g.planMode(planPrep)
		}
	case planPlainMinus, planPlainPlus, planCareMinus, planCarePlus:
		delta := -1
		if cmd == planPlainPlus || cmd == planCarePlus {
			delta = 1
		}
		v.prep.Mark(&g.state, v.row, cmd == planCareMinus || cmd == planCarePlus, delta)
	case planRedo:
		if v.prep.NewDraft(&g.state, &v.draft) {
			v.row = v.draft.Focus
			v.chestDirect = false
			g.planMode(planDraft)
		}
	case planPickup:
		if v.shown == planner.PickupQuote(&g.state, v.prep, g.planContext()) &&
			v.review.Begin(&g.state, v.prep, g.planContext()) == planner.PickupReviewed {
			v.focus = planCancel // no automatic transfer when confirming again
		}
	case planForget:
		v.forget, v.focus = true, planCancel
	case planCancel:
		g.planClear()
	case planConfirm:
		if v.forget {
			v.prep = planner.Prep{}
			g.planClear()
			g.planExit()
			return
		}
		status := v.review.Confirm(&g.state, v.prep, g.planContext())
		if status == planner.PickupDone || status == planner.PickupStale {
			g.planClear()
			if status == planner.PickupDone {
				v.result = g.tr("Supplies moved to your bag.", "Đã chuyển đồ sang túi.")
			} else {
				v.result = g.tr("The plan changed. Review it again.", "Kế hoạch đã đổi. Hãy xem lại.")
			}
		}
	}
	v.fresh = false
}

func (g *Game) planInput(i input) error {
	v := &g.planning
	if i.back || i.pause || i.openCalendar {
		g.planExit()
		return nil
	}
	held := i.confirm || i.padHeld || i.click || i.release || i.mouseHold || i.ok || i.interact
	if !held {
		v.review.ObserveNeutral()
	}
	selecting := i.planPrev || i.planNext || i.up || i.down || i.roll != 0
	confirm := i.ok || i.interact
	if (i.click && i.release) || ((i.click || i.release || i.mouseHold) && (confirm || selecting)) {
		g.planClear()
		return nil
	}
	if i.click || i.release {
		h := g.planHit(i.mx, i.my)
		if !g.clickButton(i, h) {
			return nil
		}
		if h == planHitBack {
			g.planExit()
			return nil
		}
		if h > planHitRow && h < planHitRow+planner.CropCount {
			v.row = h - planHitRow
			v.fresh = false
			return nil
		}
		if h > planHitCmd {
			v.focus = planCmd(h - planHitCmd)
			g.planApply(v.focus)
		}
		return nil
	}
	if i.mouseHold {
		return nil
	}
	if selecting {
		v.fresh = false
		if i.planPrev != i.planNext {
			list := g.planCommands()
			if len(list) == 0 {
				return nil
			}
			idx := 0
			for n, c := range list {
				if c == v.focus {
					idx = n
					break
				}
			}
			if i.planPrev {
				idx--
			} else {
				idx++
			}
			v.focus = list[(idx+len(list))%len(list)]
		} else if !v.forget && v.review.Quote().Status != planner.PickupReady && (i.up != i.down || i.roll != 0) {
			if i.up || i.roll < 0 {
				v.row--
			} else {
				v.row++
			}
			if v.row < 1 {
				v.row = planner.CropCount - 1
			} else if v.row >= planner.CropCount {
				v.row = 1
			}
		}
		return nil
	}
	if confirm {
		for _, cmd := range g.planCommands() {
			if cmd == v.focus {
				g.planApply(cmd)
				break
			}
		}
	}
	return nil
}

func (g *Game) planCmdLabel(c planCmd) string {
	switch c {
	case planEdit:
		return g.tr("Sowing draft", "Bản nháp gieo")
	case planKept:
		return g.tr("Kept list", "Danh sách đã lưu")
	case planPlotsMinus:
		return g.tr("Plot −", "Ô −")
	case planPlotsPlus:
		return g.tr("Plot +", "Ô +")
	case planFertMinus:
		return g.tr("Fert. −", "Phân −")
	case planFertPlus:
		return g.tr("Fert. +", "Phân +")
	case planStarter:
		return g.tr("Starter", "Gợi ý")
	case planDay:
		if g.planning.draft.Tomorrow {
			return g.tr("Today", "Hôm nay")
		}
		return g.tr("Tomorrow", "Ngày mai")
	case planKeep:
		return g.tr("Keep list", "Lưu danh sách")
	case planUndo:
		return g.tr("Undo", "Hoàn tác")
	case planPlainMinus:
		return g.tr("Plain −", "Thường −")
	case planPlainPlus:
		return g.tr("Plain +", "Thường +")
	case planCareMinus:
		return g.tr("Amended −", "Có phân −")
	case planCarePlus:
		return g.tr("Amended +", "Có phân +")
	case planPickup:
		return g.tr("Review pickup", "Xem đồ cần lấy")
	case planRedo:
		return g.tr("New draft from list", "Tạo nháp từ danh sách")
	case planForget:
		return g.tr("Forget list", "Bỏ danh sách")
	case planConfirm:
		return g.tr("Confirm", "Xác nhận")
	case planCancel:
		return g.tr("Cancel", "Hủy")
	}
	return ""
}

func (g *Game) planStateName(s planner.Status) string {
	switch s {
	case planner.Locked:
		return g.tr("Upgrade needed", "Cần nâng cấp")
	case planner.OutOfSeason:
		return g.tr("Out of season", "Trái mùa")
	case planner.NoSeed:
		return g.tr("No seed in bag", "Túi chưa có hạt")
	case planner.NoPlot:
		return g.tr("No empty plot", "Không còn ô trống")
	case planner.RecoverySeed:
		return g.tr("One recovery seed", "Một hạt cứu hộ")
	case planner.PlantNow:
		return g.tr("Can sow", "Có thể gieo")
	case planner.NoFutureSeason:
		return g.tr("No later season", "Không còn vụ sau")
	}
	return ""
}

func (g *Game) planDate(d planner.Date) string {
	if d.Day <= 0 {
		return g.tr("No forecast", "Chưa thể dự báo")
	}
	return fmt.Sprintf(g.tr("day %d, %d:%02d from dawn", "ngày %d, %d:%02d từ bình minh"), d.Day, d.Second/60, d.Second%60)
}
func (g *Game) planSeason(season int) string {
	switch season {
	case 0:
		return g.tr("Spring", "Xuân")
	case 1:
		return g.tr("Summer", "Hạ")
	case 2:
		return g.tr("Autumn", "Thu")
	case 3:
		return g.tr("Winter", "Đông")
	}
	return g.tr("All seasons", "Mọi mùa")
}

func (g *Game) planDraw(s *ebiten.Image) {
	v := &g.planning
	g.planPaint()
	b := planBox(g.w)
	x, y := float64(b.x), float64(b.y)
	w, h := float64(b.w), float64(b.h)
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{30, 39, 30, 155})
	fill(s, x+5, y+6, w, h, rgb{30, 42, 31, 150})
	fill(s, x, y, w, h, cream)
	border(s, x, y, w, h, 3, deep)
	fill(s, x+18, y+17, 5, 47, gold)
	g.label(s, x+32, y+17, g.tr("FARM LEDGER  /  PLANNING", "SỔ NÔNG TRẠI  /  KẾ HOẠCH"), 11, wood)
	title := g.tr("Planting Calendar", "Lịch gieo trồng")
	subtitle := ""
	var fwd planner.CalendarView
	var draft planner.DraftView
	var prep planner.PrepView
	switch v.mode {
	case planCalendar:
		fwd = planner.Calendar(&g.state)
		subtitle = fmt.Sprintf(g.tr("%s %d  ·  Day %d  ·  %d free plots", "%s %d  ·  Ngày %d  ·  %d ô trống"), g.planSeason(fwd.Season), fwd.SeasonDay, fwd.Day, fwd.Free)
	case planDraft:
		title = g.tr("Field Sowing Draft", "Bản nháp gieo trồng")
		draft = v.draft.Forecast(&g.state)
		when := g.tr("Today", "Hôm nay")
		if draft.Tomorrow {
			when = g.tr("Tomorrow", "Ngày mai")
		}
		subtitle = fmt.Sprintf(g.tr("%s  ·  Day %d  ·  %d legal / %d free", "%s  ·  Ngày %d  ·  %d hợp lệ / %d ô trống"), when, draft.Day, draft.Legal, draft.Free)
	case planPrep:
		title = g.tr("Kept Field Prep", "Danh sách chuẩn bị gieo")
		prep = v.prep.View(&g.state)
		when := g.tr("Today", "Hôm nay")
		if prep.Phase == planner.Future {
			when = g.tr("Future", "Sắp tới")
		} else if prep.Phase == planner.Past {
			when = g.tr("Past", "Đã qua")
		}
		subtitle = fmt.Sprintf(g.tr("%s  ·  Day %d  ·  %d/%d marked", "%s  ·  Ngày %d  ·  đánh dấu %d/%d"), when, prep.Day, prep.Done, prep.Plots)
	}
	g.label(s, x+32, y+34, title, 23, deep)
	g.fitLabel(s, x+25, y+68, 665, subtitle, 15, wood)
	btn := func(r box, label string, on, focused bool) {
		c, t := track, deep
		if on {
			c = trackDark
		}
		if focused && on {
			c, t = deep, cream
		}
		rx, ry := float64(r.x), float64(r.y)
		fill(s, rx, ry, float64(r.w), float64(r.h), c)
		if focused {
			border(s, rx, ry, float64(r.w), float64(r.h), 2, wood)
		}
		// Localized compact buttons keep their label inside the distinct hit box.
		fsize := 14.
		if m := g.measure(label, fsize); m > float64(r.w-10) {
			fsize *= float64(r.w-10) / m
		}
		g.center(s, rx+float64(r.w)/2, ry+(float64(r.h)-fsize)/2, label, fsize, t)
	}
	back := g.tr("Back", "Quay lại")
	if v.forget || v.review.Quote().Status == planner.PickupReady {
		back = g.tr("Cancel", "Hủy")
	}
	btn(planBackBox(g.w), back, true, false)

	right := func(row int, str string, c rgb) {
		if str != "" {
			g.fitLabel(s, x+353, y+105+float64(row*27), 361, str, 15, c)
		}
	}
	fill(s, x+340, y+102, 1, 262, trackDark)
	if v.forget {
		right(0, g.tr("Forget this kept list?", "Bỏ danh sách đã lưu?"), deep)
		right(2, g.tr("Only this session checklist will be removed.", "Chỉ danh sách của phiên này bị xóa."), wood)
		right(3, g.tr("Your farm and items stay unchanged.", "Nông trại và vật phẩm không đổi."), wood)
	} else if q := v.review.Quote(); q.Status == planner.PickupReady {
		right(0, fmt.Sprintf(g.tr("Review: %d items from the chest", "Xem lại: lấy %d vật phẩm từ rương"), q.Total), deep)
		row := 1
		for item, amount := range q.Amounts {
			if amount <= 0 {
				continue
			}
			right(row, fmt.Sprintf("%d × %s", amount, g.item(item)), deep)
			row++
		}
		right(row, g.tr("No purchase or planting.", "Không mua hay gieo trồng."), wood)
	} else {
		for c := 1; c < planner.CropCount; c++ {
			r := planRowBox(g.w, c)
			rx, ry := float64(r.x), float64(r.y)
			color, tc := track, deep
			if c == v.row {
				color, tc = deep, cream
			}
			fill(s, rx, ry, float64(r.w), float64(r.h), color)
			if c == v.row {
				fill(s, rx+2, ry+3, 3, float64(r.h)-6, gold)
			}
			g.fitLabel(s, rx+13, ry+8, 148, g.item(farm.Rule(c).Produce), 15, tc)
			rhs := ""
			switch v.mode {
			case planCalendar:
				rhs = g.planStateName(fwd.Rows[c].Status)
			case planDraft:
				q := draft.Rows[c]
				rhs = fmt.Sprintf(g.tr("%d plots  ·  %d fert.", "%d ô  ·  %d phân"), q.Plots, q.Fertilized)
			case planPrep:
				q := prep.Rows[c]
				rhs = fmt.Sprintf(g.tr("Marked %d / %d", "Đã đánh dấu %d / %d"), q.Done, q.Plots)
			}
			g.fitLabel(s, rx+174, ry+9, 126, rhs, 14, tc)
		}
		c := v.row
		r := farm.Rule(c)
		right(0, g.item(r.Produce), deep)
		switch v.mode {
		case planCalendar:
			q := fwd.Rows[c]
			right(1, fmt.Sprintf(g.tr("Seeds: %d in bag, %d in chest", "Hạt: %d trong túi, %d trong rương"), q.BagSeeds, q.ChestSeeds), deep)
			right(2, fmt.Sprintf(g.tr("Season: %s  ·  Land level %d", "Mùa: %s  ·  Đất cấp %d"), g.planSeason(q.Season), q.Unlock), deep)
			if q.DaysUntilSeason > 0 {
				right(3, fmt.Sprintf(g.tr("In season in %d days", "Đúng mùa sau %d ngày"), q.DaysUntilSeason), wood)
			}
			if q.LastSeasonDay > 0 {
				right(4, fmt.Sprintf(g.tr("Last sowing day in season: %d", "Ngày gieo cuối vụ: %d"), q.LastSeasonDay), wood)
			}
			right(5, g.tr("Harvest: ", "Thu hoạch: ")+g.planDate(q.Harvest), deep)
			if q.AmendedHarvest.Day > 0 {
				right(6, g.tr("With fertilizer: ", "Có phân: ")+g.planDate(q.AmendedHarvest), deep)
			}
			right(8, g.tr("Preview only. It doesn't use any stock.", "Chỉ xem. Không dùng vật phẩm."), wood)
		case planDraft:
			q := draft.Rows[c]
			right(1, g.planStateName(q.Status), deep)
			right(2, fmt.Sprintf(g.tr("Seeds: %d bag / %d fetch / %d short", "Hạt: %d túi / %d lấy / %d thiếu"), q.Bag, q.Fetch, q.Missing), deep)
			if q.BuyLater > 0 {
				right(3, g.tr("Buy after the season opens.", "Chỉ mua khi đúng mùa."), wood)
			}
			right(4, g.tr("Earliest: ", "Sớm nhất: ")+g.planDate(q.Early), deep)
			right(5, g.tr("Latest: ", "Muộn nhất: ")+g.planDate(q.Late), deep)
			right(6, fmt.Sprintf(g.tr("Seed budget: %d coins  ·  Gap %d", "Mua hạt: %d xu  ·  Thiếu %d"), draft.Cost, draft.CoinGap), wood)
			right(7, fmt.Sprintf(g.tr("Invalid: %d  ·  Over space: %d", "Không hợp lệ: %d  ·  Thiếu ô: %d"), draft.Invalid, draft.Over), wood)
			right(8, fmt.Sprintf(g.tr("Fertilizer: %d needed  ·  %d in bag", "Phân: cần %d  ·  có %d trong túi"), draft.Fertilizer, draft.FertilizerRoom), wood)
		case planPrep:
			q := prep.Rows[c]
			if prep.Phase == planner.Past {
				right(2, g.tr("This list is past. Reuse as a new draft.", "Danh sách đã quá hạn. Có thể tạo nháp mới."), wood)
			} else {
				right(1, fmt.Sprintf(g.tr("Left to mark: %d  ·  Harvestable: %d", "Chưa đánh dấu: %d  ·  Thu được: %d"), q.Left, q.Harvest), deep)
				if q.Left > 0 {
					right(2, g.planStateName(q.Status), wood)
				}
				right(3, fmt.Sprintf(g.tr("Seeds: %d bag  ·  %d fetch  ·  %d buy", "Hạt: %d túi  ·  %d lấy  ·  %d mua"), q.Bag, q.Fetch, q.Buy), deep)
				right(4, fmt.Sprintf(g.tr("Fertilizer: %d bag  ·  %d fetch  ·  %d short", "Phân: %d túi  ·  %d lấy  ·  %d thiếu"), prep.FertBag, prep.FertFetch, prep.FertShort), deep)
				right(5, fmt.Sprintf(g.tr("Buy now: %d coins  ·  Later: %d", "Mua hôm nay: %d xu  ·  Sau: %d"), prep.TodayCost, prep.LaterCost), wood)
				if prep.Blocked {
					right(6, fmt.Sprintf(g.tr("Blocked: %d invalid, %d over, %d too late", "Vướng: %d không hợp lệ, %d thiếu ô, %d quá muộn"), prep.Invalid, prep.Over, prep.Unreachable), wood)
				}
			}
			switch v.shown.Status {
			case planner.PickupReady:
				right(8, fmt.Sprintf(g.tr("%d items available to review", "Có thể xem trước %d món"), v.shown.Total), wood)
			case planner.PickupNothing:
				right(8, g.tr("No supplies to pick up.", "Không có đồ cần lấy."), wood)
			default:
				right(8, g.tr("Pickup only from Chest, on the planned day.", "Chỉ lấy từ Rương đúng ngày đã định."), wood)
			}
		}
	}
	g.fitLabel(s, x+25, y+379, 687, v.result, 15, deep)
	cmds := g.planCommands()
	for n, c := range cmds {
		btn(planCmdBox(g.w, n, len(cmds)), g.planCmdLabel(c), g.planCan(c), v.focus == c)
	}
	hint := g.tr("↑ ↓ crops   ·   ← → controls   ·   Enter: use   ·   Esc: back", "↑ ↓ giống   ·   ← → nút   ·   Enter: dùng   ·   Esc: quay lại")
	if g.activePad {
		hint = g.tr("D-pad: crops or controls   ·   A: use   ·   B: back", "D-pad: chọn giống hoặc nút   ·   A: dùng   ·   B: quay lại")
	}
	g.fitLabel(s, x+25, y+449, 687, hint, 14, wood)
}

func (g *Game) setupPlanningSmoke(scene string) error {
	if !g.opt.Smoke {
		return fmt.Errorf("planning fixture requires smoke mode")
	}
	switch scene {
	case "calendar", "planner":
		g.planOpen()
		return nil
	case "draft", "prep", "pickup":
	default:
		return fmt.Errorf("unknown planning smoke scene %q", scene)
	}
	d := planner.Draft{Plan: planner.Plan{Focus: farm.CropBerry}}
	d.Plots[farm.CropWheat], d.Plots[farm.CropBerry] = 3, 2
	d.Amended[farm.CropWheat] = 2
	g.state.Player = world.ChestPos
	g.state.Inv[farm.WheatSeed], g.state.Stash[farm.WheatSeed] = 1, 2
	g.state.Inv[farm.BerrySeed], g.state.Stash[farm.BerrySeed] = 0, 1
	g.state.Inv[farm.Fertilizer], g.state.Stash[farm.Fertilizer] = 0, 2
	g.planning.row = farm.CropBerry
	if scene == "draft" {
		g.planOpen()
		g.planMode(planDraft)
		g.planning.draft = d
		return nil
	}
	if !g.planning.prep.Keep(&g.state, d) {
		return fmt.Errorf("could not keep synthetic plan")
	}
	g.openActivity(true)
	g.planOpenPrepFromChest()
	if g.menu != planning {
		return fmt.Errorf("could not open synthetic chest plan")
	}
	if scene == "pickup" {
		if planner.PickupQuote(&g.state, g.planning.prep, g.planContext()).Status != planner.PickupReady {
			return fmt.Errorf("could not prepare synthetic pickup")
		}
		g.planning.smokeReview = true
	}
	return nil
}
