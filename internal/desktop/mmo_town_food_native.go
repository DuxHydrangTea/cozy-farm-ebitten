//go:build !js

package desktop

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const ttChoiceBase = 300

func townKitchenChoiceBox(i int) box { return box{665, 285 + i*29, 441, 27} }

func mmoResidentOrderRows(s *r.State) []r.ResidentOrderOffer {
	if s == nil {
		return nil
	}
	offers := s.ResidentOffers()
	if s.AtResidentOrderBoard() {
		return offers
	}
	out := make([]r.ResidentOrderOffer, 0, len(offers))
	for _, o := range offers {
		if o.ResidentID != "hoa" {
			continue
		}
		switch o.TemplateID {
		case "hoa-omelette", "hoa-bread", "hoa-salad", "hoa-fish-dish", "hoa-fruit-tart":
			out = append(out, o)
		}
	}
	return out
}
func mmoFoodProof(x any) [32]byte { raw, _ := json.Marshal(x); return sha256.Sum256(raw) }
func quoteMMOTownFood(s *r.State, kind string, index, qty int, choiceIndices [3]int) mmoTownServiceQuote {
	q := mmoTownServiceQuote{qty: qty, reason: "Không có dịch vụ hợp lệ", coinsBefore: s.Coins, coinsAfter: s.Coins}
	switch kind {
	case "orders":
		rows := mmoResidentOrderRows(s)
		if index < 0 || index >= len(rows) || qty != 1 {
			return q
		}
		o := rows[index]
		v, why := s.QuoteResidentDelivery(o.ID)
		q.kind, q.id, q.name, q.note = protocol.CommandResidentDelivery, o.ID, "Đơn · "+o.ResidentID, fmt.Sprintf("Thưởng %d xu", o.RewardCoins)
		if o.RewardItem != nil {
			q.note += fmt.Sprintf(" + %d %s", o.RewardItem.Quantity, o.RewardItem.Item.Name())
		}
		q.proof = mmoFoodProof(v)
		q.ready, q.reason = v.Ready, why
		q.coinsAfter = s.Coins + o.RewardCoins
		if len(v.Have) == len(o.Needs) {
			for i, n := range o.Needs {
				if i < 3 {
					q.details[i] = fmt.Sprintf("%s: %d/%d", n.Item.Name(), v.Have[i], n.Quantity)
				}
			}
		}
	case "kitchen":
		rows := r.KitchenRecipes()
		if index < 0 || index >= len(rows) {
			return q
		}
		recipe := rows[index]
		q.kind, q.id, q.name, q.limit = protocol.CommandKitchenStart, string(recipe.ID), recipe.Name, recipe.MaxBatch
		q.choiceCount = len(recipe.Ingredients)
		choices := make([]r.FarmItem, q.choiceCount)
		for i, slot := range recipe.Ingredients {
			n := choiceIndices[i]
			if n < 0 || n >= len(slot.Allowed) {
				return q
			}
			choices[i] = slot.Allowed[n]
			q.choices[i] = int(choices[i])
			q.details[i] = fmt.Sprintf("%d. %s: %s", i+1, slot.Label, choices[i].Name())
		}
		q.note = fmt.Sprintf("%d/%d mẻ đang dùng", len(s.KitchenJobs()), r.ProcessingQueueCapacity)
		if !s.AtKitchen() {
			return q
		}
		if !s.KitchenUnlocks().Allows(recipe.Unlock) {
			q.limit = 0
			q.reason = "Chưa mở món · gặp Hoa / hoàn thành điều kiện"
			return q
		}
		preview, err := r.PlanCookingCandidate(s, recipe.ID, choices, qty, s.KitchenUnlocks())
		if err != nil {
			q.reason = "Mẻ hoặc nguyên liệu không hợp lệ"
			return q
		}
		for i, slot := range recipe.Ingredients {
			need, have := 0, 0
			for _, line := range preview.Inputs {
				if line.Item == choices[i] {
					need, have = line.Need, line.Have
					break
				}
			}
			q.details[i] = fmt.Sprintf("%d. %s: %s (%d/%d)", i+1, slot.Label, choices[i].Name(), have, need)
		}
		for _, line := range preview.Inputs {
			if line.Need > 0 && qty > 0 {
				q.limit = min(q.limit, line.Have/(line.Need/qty))
			}
		}
		q.note += fmt.Sprintf(" · %d sản phẩm · %d phút", preview.OutputUnits, preview.DurationMinutes)
		q.proof = mmoFoodProof(struct {
			Preview r.CookingPreview
			Jobs    []r.ProcessingJob
		}{preview, s.KitchenJobs()})
		if len(s.KitchenJobs()) >= r.ProcessingQueueCapacity {
			q.limit = 0
			q.reason = "Hàng chờ đầy; thu món đã xong"
			return q
		}
		if !preview.CanSupply {
			q.reason = "Chưa đủ nguyên liệu trong túi"
			return q
		}
		q.ready, q.reason = true, ""
	case "kitchen_collect":
		jobs := s.KitchenJobs()
		if index < 0 || index >= len(jobs) || qty != 1 || !s.AtKitchen() {
			return q
		}
		job := jobs[index]
		q.kind, q.jobID, q.name = protocol.CommandKitchenCollect, job.ID, r.KitchenJobName(job)
		q.note = fmt.Sprintf("Mẻ %d · job %d", job.Batch, job.ID)
		q.proof = mmoFoodProof(job)
		if job.Phase(s.Minutes) != r.ProcessingReady {
			q.reason = fmt.Sprintf("Còn %d phút", max(0, job.ReadyMinute-s.Minutes))
			return q
		}
		for i, out := range job.Outputs {
			if i < 3 {
				q.details[i] = fmt.Sprintf("+%d %s · túi còn chỗ %d", out.Quantity, out.Item.Name(), s.ItemRoom(out.Item))
			}
			if s.ItemRoom(out.Item) < out.Quantity {
				q.reason = "Túi đầy, chưa thu được"
				return q
			}
		}
		q.ready, q.reason = true, ""
	}
	return q
}

// The preview on a detached town projection can create a short-lived local
// ticket but never stores or commits it. It validates the exact queue and
// economy checks only on review / confirmation, never on drawing frames.
func validateMMOKitchenQuote(s *r.State, q mmoTownServiceQuote) bool {
	// Copy the relevant queue/economy and stock before invoking the native
	// preview so that even temporary ticket ownership cannot alias the rendered
	// farm ledger. Other world fields are only read by these APIs.
	if q.kind == protocol.CommandKitchenStart || q.kind == protocol.CommandKitchenCollect {
		if s == nil || s.Economy == nil {
			return false
		}
		view, ledger := *s, *s.Economy
		ledger.Bag = maps.Clone(s.Economy.Bag)
		if s.Economy.Kitchen != nil {
			queue := *s.Economy.Kitchen
			queue.Jobs = s.KitchenJobs()
			ledger.Kitchen = &queue
		}
		view.Economy = &ledger
		s = &view
	}
	switch q.kind {
	case protocol.CommandKitchenStart:
		if q.choiceCount < 1 || q.choiceCount > 3 {
			return false
		}
		items := make([]r.FarmItem, q.choiceCount)
		for i := range items {
			items[i] = r.FarmItem(q.choices[i])
		}
		ticket, err := s.PreviewKitchenStart(r.CookingID(q.id), items, q.qty)
		if err != nil || ticket == nil {
			return false
		}
		defer ticket.Cancel()
		job := ticket.Job()
		return job.RecipeID == q.id && job.Batch == q.qty
	case protocol.CommandKitchenCollect:
		ticket, err := s.PreviewKitchenCollect(q.jobID)
		if err != nil || ticket == nil {
			return false
		}
		defer ticket.Cancel()
		return ticket.Job().ID == q.jobID && ticket.Collecting()
	}
	return true
}
func (g *mmoShell) cycleMMOKitchenChoice(s *r.State, i int) {
	p := &g.townShop
	if p.special != "kitchen" || p.serviceReview != nil || i < 0 || i >= 3 {
		return
	}
	rows := r.KitchenRecipes()
	if p.index < 0 || p.index >= len(rows) || i >= len(rows[p.index].Ingredients) {
		return
	}
	n := len(rows[p.index].Ingredients[i].Allowed)
	if n > 0 {
		p.serviceChoices[i] = (p.serviceChoices[i] + 1) % n
		p.message = ""
	}
}
func (g *mmoShell) drawMMOTownFood(dst *e.Image) {
	p, u := &g.townShop, g.ui
	s, ok := mmoTownProjection(g.preview.s, g.town.frame)
	if !ok {
		return
	}
	title, tab := "Hải · Đơn cư dân", "Nông sản · Tab"
	if p.special == "kitchen" {
		title, tab = "Hoa · Bếp quán trọ", "Mẻ đang nấu · Tab"
	}
	if p.special == "kitchen_collect" {
		title, tab = "Hoa · Mẻ đang nấu", "Đơn hàng · Tab"
	}
	if p.special == "orders" && s.AtKitchen() {
		title, tab = "Hoa · Đơn món ăn", "Công thức · Tab"
	}
	accent := rgb{108, 70, 47, 255}
	locked := g.townShopLocked()
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 155})
	bevel(dst, 98, 90, 1084, 535, farmCream)
	fill(dst, 108, 100, 1064, 65, accent)
	u.label(dst, 128, 108, title, 31, farmCream)
	u.fitLabel(dst, 700, 122, 332, fmt.Sprintf("Ví server: %d xu", s.Coins), 22, farmCream)
	button := func(id int, label string, focus, enabled bool) {
		g.preview.drawTradeButton(dst, id, label, focus, enabled && !locked, accent)
	}
	button(ttBack, "Đóng", false, true)
	button(ttTrees, tab, false, true)
	u.label(dst, 125, 176, "Danh sách", 23, accent)
	u.label(dst, 661, 176, "Phiếu giao dịch server", 23, accent)
	count, start := mmoTownServiceRows(s, p.special), max(0, p.index/3*3)
	for i := 0; i < 3 && start+i < count; i++ {
		q := quoteMMOTownService(s, p.special, start+i, 1)
		b := treeShopRow(i)
		x, y := float64(b.x), float64(b.y)
		bg, edge := invLight, farmLine
		if start+i == p.index {
			bg, edge = rgb{241, 226, 172, 255}, accent
		}
		fill(dst, x, y, float64(b.w), float64(b.h), bg)
		border(dst, x, y, float64(b.w), float64(b.h), 2, edge)
		var icon r.FarmItem = -1
		if p.special == "kitchen" {
			icon, _ = r.KitchenProduct(r.CookingID(q.id))
		}
		if p.special == "kitchen_collect" {
			jobs := s.KitchenJobs()
			if len(jobs[start+i].Outputs) > 0 {
				icon = jobs[start+i].Outputs[0].Item
			}
		}
		if p.special == "orders" {
			rows := mmoResidentOrderRows(s)
			if len(rows[start+i].Needs) > 0 {
				icon = rows[start+i].Needs[0].Item
			}
		}
		if icon >= 0 {
			g.preview.farmIcon(dst, icon, x+36, y+36)
		}
		u.fitLabel(dst, x+70, y+10, 370, q.name, 22, bark)
		d := q.note
		if !q.ready && q.reason != "" {
			d = q.reason
		}
		u.fitLabel(dst, x+70, y+43, 370, d, 17, farmMuted)
	}
	if count == 0 {
		u.fitLabel(dst, 138, 245, 434, "Chưa có đơn / mẻ nào.", 23, farmMuted)
	}
	button(ttPrev, "‹ Trước", false, start > 0)
	button(ttNext, "Sau ›", false, start+3 < count)
	q := quoteMMOTownServiceChoices(s, p.special, p.index, p.quantity, p.serviceChoices)
	u.fitLabel(dst, 662, 225, 445, q.name, 26, bark)
	u.fitLabel(dst, 662, 264, 445, q.note, 17, farmMuted)
	for i, d := range q.details {
		if d == "" {
			continue
		}
		b := townKitchenChoiceBox(i)
		if p.special == "kitchen" {
			fill(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), invLight)
		}
		u.fitLabel(dst, float64(b.x+5), float64(b.y+3), 430, d, 16, bark)
	}
	if p.special == "kitchen" {
		button(ttDown, "−", false, p.quantity > 1)
		button(ttOne, "×1", false, true)
		button(ttFive, "×5", false, q.limit >= 5)
		button(ttMax, "Tối đa", false, q.limit > 0)
		button(ttUp, "+", false, p.quantity < q.limit)
		u.fitLabel(dst, 662, 432, 445, fmt.Sprintf("Chọn %d mẻ", p.quantity), 20, accent)
	}
	if !q.ready {
		u.fitLabel(dst, 662, 465, 445, q.reason, 18, clay)
	}
	button(ttReview, "Xem phiếu", false, q.ready && g.town.frame.Snapshot.Sequence > p.afterStopSeq)
	msg := p.message
	if locked || msg == "" {
		msg = g.notice
	}
	if msg == "" {
		msg = "Chưa đổi túi/ví đến khi server xác nhận."
	}
	u.fitLabel(dst, 125, 558, 988, msg, 18, accent)
	u.fitLabel(dst, 125, 594, 1010, "Tab: mục · PgUp/PgDn: trang · 1/2/3: đổi nguyên liệu · −/+: mẻ · Enter: xem phiếu", 15, farmMuted)
	if p.serviceReview == nil {
		return
	}
	q = p.serviceReview.quote
	fill(dst, 0, 0, 1280, 720, rgb{13, 24, 20, 182})
	bevel(dst, 301, 164, 679, 375, farmCream)
	fill(dst, 312, 174, 657, 58, accent)
	u.label(dst, 336, 183, "Xác nhận giao dịch server", 28, farmCream)
	u.fitLabel(dst, 339, 247, 601, q.name+" · "+q.note, 21, bark)
	for i, d := range q.details {
		if strings.TrimSpace(d) != "" {
			u.fitLabel(dst, 339, float64(293+34*i), 601, d, 19, bark)
		}
	}
	u.fitLabel(dst, 339, 429, 601, "Server kiểm tra lại đơn, nguyên liệu, túi và phiên.", 16, farmMuted)
	button(ttCancel, "Quay lại", !p.confirmFocus, true)
	button(ttConfirm, "Xác nhận", p.confirmFocus, true)
}
