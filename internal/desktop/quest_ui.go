package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/quests"
	"cozyfarm.local/golang/internal/town"
	"github.com/hajimehoshi/ebiten/v2"
)

type questAction uint8

const (
	questNoAction questAction = iota
	questAccept
	questDeliver
)

const (
	questFirstHit = 91
	questBackHit  = 91
	questApplyHit = 92
	questRow1Hit  = 93
	questRow2Hit  = 94
	questLastHit  = 94
)

type questQuote struct {
	npc, row, day, bag, coins int
	record                    quests.Record
	reach                     bool
	action                    questAction
	delivery                  quests.Availability
}

type questView struct {
	npc, row          int
	open, painted     bool
	quote, pressQuote questQuote
	pressReady        bool
	result            string
}

func (g *Game) openQuest(npc int) {
	g.openFavorNeighbor()
	g.questClear()
	g.questsView = questView{}
	if npc < 0 || npc >= len(g.state.Quests) {
		g.enter(playing)
		return
	}
	g.questsView = questView{
		npc:  npc,
		row:  g.state.Quests.DefaultSlot(npc, g.state.Day, g.state.Coins, g.state.Inv),
		open: true,
	}
}

func (g *Game) questClear() {
	v := &g.questsView
	v.painted, v.pressReady = false, false
	v.result = ""
	if g.pressedButton >= questFirstHit && g.pressedButton <= questLastHit {
		g.pressedButton = 0
	}
}

func (g *Game) questLive() questQuote {
	v := &g.questsView
	u := questQuote{npc: v.npc, row: v.row, day: g.state.Day, coins: g.state.Coins}
	if !v.open || v.npc < 0 || v.npc >= len(g.state.Quests) || v.row < 0 || v.row >= len(g.state.Quests[v.npc]) {
		return u
	}
	q := g.state.Quests[v.npc][v.row]
	u.record = q
	if q.Item > 0 && q.Item < len(g.state.Inv) {
		u.bag = g.state.Inv[q.Item]
	}
	if g.state.Area == farm.Town && g.neighborIndex == v.npc {
		t := g.nearTarget()
		u.reach = t.Kind == "npc" && t.Index == v.npc
	}
	if !q.Valid(u.day) {
		return u
	}
	u.delivery = g.state.Quests.DeliveryState(v.npc, v.row, u.day, u.coins, g.state.Inv)
	if !u.reach {
		return u
	}
	switch {
	case q.Status == quests.Offered && q.OfferDay == u.day && u.day < farm.LastDay:
		u.action = questAccept
	case u.delivery == quests.Ready:
		u.action = questDeliver
	}
	return u
}

func (g *Game) questPaint() questQuote {
	q := g.questLive()
	g.questsView.quote, g.questsView.painted = q, true
	return q
}

type questLayout struct {
	panel, back, apply box
	rows               [2]box
}

func questBoxes(w int) questLayout {
	x := (w - 708) / 2
	return questLayout{
		panel: box{x, 108, 708, 391},
		back:  box{x + 592, 129, 90, 32},
		apply: box{x + 486, 350, 192, 40},
		rows:  [2]box{{x + 23, 205, 304, 58}, {x + 23, 274, 304, 58}},
	}
}

func (q questLayout) hit(x, y int) int {
	switch {
	case q.back.contains(x, y):
		return questBackHit
	case q.apply.contains(x, y):
		return questApplyHit
	case q.rows[0].contains(x, y):
		return questRow1Hit
	case q.rows[1].contains(x, y):
		return questRow2Hit
	}
	return 0
}

func (g *Game) questExit() {
	g.questClear()
	g.questsView.open = false
	g.enter(playing)
}

func (g *Game) questInput(i input) error {
	v := &g.questsView
	if !v.open || i.back || i.pause {
		g.questExit()
		return nil
	}
	if g.favorInput(i) {
		return nil
	}
	navigate := i.up || i.down || i.nav || i.roll != 0 || i.slot == 0 || i.slot == 1
	confirm := i.ok || i.interact
	if (i.click && i.release) || ((i.click || i.release || i.mouseHold) && (confirm || navigate)) {
		g.questClear()
		return nil
	}
	if i.click || i.release {
		h := questBoxes(g.w).hit(i.mx, i.my)
		if i.click {
			v.pressReady = h == questApplyHit && v.painted
			v.pressQuote = v.quote
		}
		if !g.clickButton(i, h) {
			if i.release {
				v.pressReady = false
			}
			return nil
		}
		mouseReady := v.pressReady && v.pressQuote == v.quote
		v.pressReady = false
		switch h {
		case questBackHit:
			g.questExit()
		case questRow1Hit, questRow2Hit:
			g.questClear()
			v.row = h - questRow1Hit
		case questApplyHit:
			if mouseReady {
				g.questConfirm()
			} else {
				g.questClear()
			}
		}
		return nil
	}
	if i.mouseHold {
		return nil
	}
	if navigate {
		g.questClear()
		if i.up && i.down {
			return nil
		}
		if i.slot == 0 || i.slot == 1 {
			v.row = i.slot
		} else {
			v.row = 1 - v.row
		}
		return nil
	}
	if confirm {
		g.questConfirm()
	}
	return nil
}

func (g *Game) questConfirm() {
	v := &g.questsView
	if !v.painted {
		return
	}
	q := g.questLive()
	if q != v.quote {
		g.questClear()
		v.result = g.tr("The order changed. Review it again.", "Đơn đã thay đổi. Hãy xem lại.")
		return
	}
	if q.action == questNoAction {
		return
	}
	g.questClear()
	switch q.action {
	case questAccept:
		if g.state.Quests.Accept(q.npc, q.row, q.day) {
			v.result = g.tr("Order accepted. Come back to deliver.", "Đã nhận đơn. Hãy quay lại để giao.")
		}
	case questDeliver:
		if g.state.Quests.Deliver(q.npc, q.row, q.day, &g.state.Coins, &g.state.Inv) {
			v.result = fmt.Sprintf(g.tr("Delivered. Received %d coins.", "Đã giao. Nhận %d xu."), q.record.Reward)
		}
	}
}

func (g *Game) questStatus(q quests.Record, day int) string {
	switch q.Status {
	case quests.Offered:
		return g.tr("Available", "Có thể nhận")
	case quests.Active:
		if day <= q.Deadline {
			return g.tr("In progress", "Đang thực hiện")
		}
		return g.tr("Expired", "Quá hạn")
	case quests.Complete:
		return g.tr("Delivered", "Đã giao")
	case quests.Expired:
		return g.tr("Expired", "Quá hạn")
	}
	return g.tr("No order", "Chưa có đơn")
}

func (g *Game) questDetail(q questQuote) (string, string, string, string) {
	r := q.record
	if r.Status == quests.Empty || !r.Valid(q.day) {
		return g.tr("No order in this slot", "Ô này chưa có đơn"), "", "", ""
	}
	bag := fmt.Sprintf(g.tr("Bag: %d / %d", "Túi: %d / %d"), q.bag, r.Qty)
	reward := fmt.Sprintf(g.tr("Reward: %d coins", "Thưởng: %d xu"), r.Reward)
	timing := ""
	switch r.Status {
	case quests.Offered:
		if r.OfferDay == q.day && q.day < farm.LastDay {
			timing = fmt.Sprintf(g.tr("If accepted, due through day %d", "Nếu nhận, hạn đến hết ngày %d"), q.day+1)
		}
	case quests.Active:
		timing = fmt.Sprintf(g.tr("Due through day %d", "Hạn đến hết ngày %d"), r.PlayableDeadline())
	case quests.Complete:
		timing = fmt.Sprintf(g.tr("Delivered on day %d", "Đã giao ngày %d"), r.ClosedDay)
	case quests.Expired:
		timing = fmt.Sprintf(g.tr("Closed on day %d", "Đã đóng ngày %d"), r.ClosedDay)
	}
	return fmt.Sprintf("%d × %s", r.Qty, g.item(r.Item)), bag, reward, timing
}

func (g *Game) questHint(q questQuote) string {
	switch {
	case !q.reach:
		return g.tr("Move closer to this neighbor.", "Hãy đến gần người này hơn.")
	case q.record.Status == quests.Empty || !q.record.Valid(q.day):
		return g.tr("Check back later.", "Hãy quay lại sau.")
	case q.record.Status == quests.Offered && q.day >= farm.LastDay:
		return g.tr("No new orders on the final day.", "Ngày cuối không nhận đơn mới.")
	case q.record.Status == quests.Offered && q.record.OfferDay != q.day:
		return g.tr("This offer is from an earlier day.", "Đơn này được đăng từ ngày trước.")
	case q.action == questAccept:
		return g.tr("Accepting takes no items.", "Nhận đơn không làm mất vật phẩm.")
	case q.delivery == quests.BagShort:
		return g.tr("Bring the goods in your bag.", "Hãy mang đủ hàng trong túi.")
	case q.delivery == quests.PouchFull:
		return g.tr("Your coin pouch is too full.", "Túi tiền không đủ chỗ nhận thưởng.")
	case q.delivery == quests.Ready:
		return g.tr("Delivery uses goods from your bag.", "Giao hàng lấy vật phẩm trong túi.")
	case q.delivery == quests.Late:
		return g.tr("The deadline has passed.", "Đơn đã quá hạn giao.")
	}
	return ""
}

func (g *Game) questDraw(s *ebiten.Image) {
	v := &g.questsView
	q, b := g.questPaint(), questBoxes(g.w)
	x, y := float64(b.panel.x), float64(b.panel.y)
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{30, 39, 30, 155})
	fill(s, x+5, y+6, float64(b.panel.w), float64(b.panel.h), rgb{30, 42, 31, 150})
	fill(s, x, y, float64(b.panel.w), float64(b.panel.h), cream)
	border(s, x, y, float64(b.panel.w), float64(b.panel.h), 3, deep)
	fill(s, x+18, y+16, 5, 48, gold)
	g.label(s, x+31, y+16, g.tr("TOWN NEIGHBOR  /  OPTIONAL ORDERS", "NGƯỜI PHỐ CHỢ  /  ĐƠN TÙY CHỌN"), 11, wood)
	g.label(s, x+31, y+34, town.Name(v.npc), 23, deep)
	g.fitLabel(s, x+153, y+40, 261, town.PhaseLabel(q.day, g.state.Clock, v.npc, g.vi), 15, wood)
	if !g.favor.story {
		g.label(s, x+24, y+75, g.tr("ORDERS", "ĐƠN HÀNG"), 12, wood)
		g.label(s, x+354, y+75, g.tr("ORDER DETAILS", "CHI TIẾT ĐƠN"), 12, wood)
	}

	button := func(r box, label string, primary bool) {
		c, t := trackDark, deep
		if primary {
			c, t = deep, cream
		}
		fill(s, float64(r.x), float64(r.y), float64(r.w), float64(r.h), c)
		g.center(s, float64(r.x+r.w/2), float64(r.y)+(float64(r.h)-17)/2, label, 15, t)
	}
	button(b.back, g.tr("Back", "Quay lại"), true)
	if g.favorDraw(s, b) {
		return
	}
	if v.npc >= 0 && v.npc < len(g.state.Quests) {
		for n, r := range b.rows {
			rec := g.state.Quests[v.npc][n]
			rx, ry := float64(r.x), float64(r.y)
			c, t := track, deep
			if n == v.row {
				c, t = deep, cream
			}
			fill(s, rx, ry, float64(r.w), float64(r.h), c)
			if n == v.row {
				fill(s, rx+2, ry+3, 3, float64(r.h)-6, gold)
			}
			title := fmt.Sprintf(g.tr("Order %d", "Đơn %d"), n+1)
			if rec.Status != quests.Empty && rec.Valid(q.day) {
				title += fmt.Sprintf("  ·  %d × %s", rec.Qty, g.item(rec.Item))
			}
			g.fitLabel(s, rx+14, ry+8, float64(r.w-28), title, 16, t)
			g.fitLabel(s, rx+14, ry+33, float64(r.w-28), g.questStatus(rec, q.day), 14, t)
		}
	}
	fill(s, x+340, y+96, 1, 183, trackDark)
	title, bag, reward, timing := g.questDetail(q)
	g.fitLabel(s, x+354, y+98, 314, title, 18, deep)
	g.fitLabel(s, x+354, y+133, 314, reward, 15, deep)
	g.fitLabel(s, x+354, y+156, 314, bag, 15, deep)
	g.fitLabel(s, x+354, y+179, 314, timing, 15, deep)
	g.fitLabel(s, x+354, y+208, 314, g.questHint(q), 14, wood)
	if q.record.Status == quests.Offered || q.record.Status == quests.Active {
		label := g.tr("Accept order", "Nhận đơn")
		if q.record.Status == quests.Active {
			label = g.tr("Deliver order", "Giao hàng")
		}
		button(b.apply, label, q.action != questNoAction)
	}
	g.fitLabel(s, x+24, y+229, 313, g.tr("Orders never block your day.", "Không cần làm đơn để sang ngày."), 14, wood)
	g.fitLabel(s, x+24, y+311, 640, v.result, 15, deep)
	fill(s, x+22, y+333, 665, 1, trackDark)
	hint := g.tr("↑ / ↓ or 1 / 2: select   •   Enter: accept or deliver   •   Esc: back", "↑ / ↓ hoặc 1 / 2: chọn   •   Enter: nhận hoặc giao   •   Esc: quay lại")
	if g.activePad {
		hint = g.tr("D-pad: select   •   A: accept or deliver   •   B: back", "D-pad: chọn   •   A: nhận hoặc giao   •   B: quay lại")
	}
	g.fitLabel(s, x+24, y+347, 652, hint, 14, deep)
}
