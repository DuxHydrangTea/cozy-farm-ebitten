package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"errors"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"slices"
)

const (
	kitchenClose = 1 + iota
	kitchenBatch1
	kitchenBatch5
	kitchenBatch10
	kitchenStart
	kitchenOrders
	kitchenCancel
	kitchenConfirm
	kitchenRecipe  = 30
	kitchenChoice  = 40
	kitchenCollect = 60
	kitchenOption  = 80
)

const kitchenDefaultReceipt = "Nạp nguyên liệu · chơi tiếp · nhận món. Hủy xem trước không mất đồ."

type riverKitchenPanel struct {
	owner                         *r.State
	recipe, batch, focus, pressed int
	choices                       []r.FarmItem
	picker                        int // one-based slot; zero means recipe screen
	pointer                       kitchenPress
	viewport                      [2]int
	ticket                        *r.KitchenTicket
	message                       string
	flash                         int
}

type kitchenPress struct {
	recipe, batch, picker int
	minute                int
	seq                   uint64
	jobID                 uint64
	ticket                *r.KitchenTicket
	choices               []r.FarmItem
}

func (g *riverGame) kitchenSelect(i int) {
	p := &g.kitchenPanel
	catalog := r.KitchenRecipes()
	if i < 0 || i >= len(catalog) || i == p.recipe && len(p.choices) > 0 {
		return
	}
	p.recipe = i
	p.choices = nil
	needed := map[r.FarmItem]int{}
	for _, slot := range catalog[i].Ingredients {
		item := slot.Allowed[0]
		for _, a := range slot.Allowed {
			if g.s.BagQty(a) >= needed[a]+g.s.AmountUnits(r.ItemAmount{Item: a, Quantity: slot.Units * p.batch}).Quantity {
				item = a
				break
			}
		}
		needed[item] += g.s.AmountUnits(r.ItemAmount{Item: item, Quantity: slot.Units * p.batch}).Quantity
		p.choices = append(p.choices, item)
	}
}

// Counts the actual combined bag need, including the proposed current slot.
func (g *riverGame) kitchenNeed(c r.CookingCandidate, index int, item r.FarmItem) int {
	p := &g.kitchenPanel
	n := c.Ingredients[index].Units
	for i, other := range p.choices {
		if i != index && other == item {
			n += c.Ingredients[i].Units
		}
	}
	return g.s.AmountUnits(r.ItemAmount{Item: item, Quantity: n * p.batch}).Quantity
}

func (g *riverGame) kitchenLock(c r.CookingCandidate) string {
	u := g.s.KitchenUnlocks()
	if u.Allows(c.Unlock) {
		return ""
	}
	if !u.MetChef {
		return "Gặp chị Hoa gần vườn ươm."
	}
	switch c.Unlock {
	case r.CookingFirstFish:
		return "Câu và nhận cá đầu tiên vào túi."
	case r.CookingRestaurantMilestone:
		return fmt.Sprintf("Giao 2 đơn của chị Hoa (%d/2).", g.s.KitchenChefOrderCount())
	case r.CookingLearnFlour:
		return "Học công thức làm bột mì."
	default:
		return "Chưa mở công thức."
	}
}

func (g *riverGame) openKitchen() bool {
	if !g.s.AtKitchen() {
		return false
	}
	g.fishingDisarm(true)
	g.fishing.selected = false
	g.kitchenPanel = riverKitchenPanel{owner: g.s, batch: 1, focus: kitchenClose}
	g.kitchenSelect(0)
	return true
}
func (g *riverGame) interruptKitchenInput() {
	p := &g.kitchenPanel
	p.pressed = 0
	p.pointer = kitchenPress{}
	if p.picker > 0 {
		p.focus = kitchenChoice + p.picker - 1
		p.picker = 0
	}
	if p.ticket != nil {
		p.ticket.Cancel()
		p.ticket = nil
		p.focus = kitchenClose
		p.message = "Đã hủy xác nhận; chưa thay đổi hàng."
	}
	p.flash = 0
}
func (g *riverGame) closeKitchen() { g.interruptKitchenInput(); g.kitchenPanel = riverKitchenPanel{} }
func (g *riverGame) kitchenCandidate() (r.CookingCandidate, bool) {
	c := r.KitchenRecipes()
	i := g.kitchenPanel.recipe
	if i < 0 || i >= len(c) {
		return r.CookingCandidate{}, false
	}
	return c[i], true
}
func (g *riverGame) kitchenButtons() []farmButton {
	scene := g.renderState()
	p := &g.kitchenPanel
	if p.owner == nil {
		return nil
	}
	add := func(id, x, y, w, h int, label string, enabled bool) farmButton {
		return farmButton{id, box{x, y, w, h}, label, enabled}
	}
	if p.ticket != nil {
		return []farmButton{add(kitchenCancel, 320, 510, 270, 51, "Hủy / trở lại", true), add(kitchenConfirm, 690, 510, 270, 51, "Xác nhận", true)}
	}
	if p.picker > 0 {
		c, ok := g.kitchenCandidate()
		i := p.picker - 1
		if !ok || i >= len(c.Ingredients) || i >= len(p.choices) {
			return nil
		}
		out := []farmButton{}
		for j, id := range c.Ingredients[i].Allowed {
			label := fmt.Sprintf("%s · cần %d / có %d", id.Name(), g.kitchenNeed(c, i, id), scene.BagQty(id))
			if id == p.choices[i] {
				label = "Đã chọn: " + label
			}
			out = append(out, add(kitchenOption+j, 180+(j%2)*466, 220+(j/2)*53, 454, 45, label, true))
		}
		return append(out, add(kitchenCancel, 480, 506, 320, 43, "Hủy / giữ nguyên liệu cũ", true))
	}
	out := []farmButton{add(kitchenClose, 1030, 88, 105, 42, "Đóng", true)}
	for i, c := range r.KitchenRecipes() {
		label := c.Name
		if lock := g.kitchenLock(c); lock != "" {
			label += " · Khóa"
		}
		out = append(out, add(kitchenRecipe+i, 144, 163+i*43, 438, 39, label, true))
	}
	c, ok := g.kitchenCandidate()
	if ok {
		for i, slot := range c.Ingredients {
			if i >= len(p.choices) {
				break
			}
			item := p.choices[i]
			name := item.Name()
			if slot.Label != name {
				name = slot.Label + ": " + name
			}
			need := g.kitchenNeed(c, i, item)
			quantity := fmt.Sprintf(" ×%d", need)
			if need > slot.Units*p.batch {
				quantity = fmt.Sprintf(" · tổng cần %d", need)
			}
			out = append(out, add(kitchenChoice+i, 656, 174+i*47, 480, 42, fmt.Sprintf("%s%s · Có %d%s", name, quantity, scene.BagQty(item), func() string {
				if len(slot.Allowed) > 1 {
					return " ›"
				}
				return ""
			}()), len(slot.Allowed) > 1))
		}
		for i, b := range []int{1, 5, 10} {
			out = append(out, add(kitchenBatch1+i, 656+i*162, 330, 154, 40, fmt.Sprintf("×%d", b), b <= c.MaxBatch))
		}
		_, err := scene.PreviewKitchenStart(c.ID, p.choices, p.batch)
		out = append(out, add(kitchenStart, 656, 420, 480, 43, "Nạp mẻ", err == nil))
	}
	for i, j := range scene.KitchenJobs() {
		label := "Đang đợi"
		switch j.Phase(scene.Minutes) {
		case r.ProcessingWorking:
			label = "Đang nấu"
		case r.ProcessingReady:
			label = "Nhận món"
		}
		_, err := scene.PreviewKitchenCollect(j.ID)
		if errors.Is(err, r.ErrEconomyCapacity) {
			label = "Túi đầy"
		}
		out = append(out, add(kitchenCollect+i, 438, 429+i*62, 144, 40, label, err == nil))
	}
	out = append(out, add(kitchenOrders, 656, 492, 480, 43, "Bảng đơn cư dân / giao món", true))
	return out
}
func kitchenFeedback(err error) string {
	switch {
	case errors.Is(err, r.ErrCookingLocked):
		return "Gặp Chị Hoa gần vườn ươm để học món này."
	case errors.Is(err, r.ErrEconomyInput):
		return "Thiếu nguyên liệu trong túi."
	case errors.Is(err, r.ErrEconomyCapacity):
		return "Túi đầy · món vẫn giữ ở bếp."
	case errors.Is(err, r.ErrProcessingFull):
		return "Bếp đã có 2 mẻ · thu món trước."
	case errors.Is(err, r.ErrProcessingNotReady):
		return "Mẻ chưa xong."
	default:
		return "Phiếu đã thay đổi · đứng đúng quầy và chọn lại."
	}
}
func (g *riverGame) kitchenActivate(id int) {
	p := &g.kitchenPanel
	p.pressed = 0
	if p.owner != g.s || !g.s.AtKitchen() {
		g.closeKitchen()
		return
	}
	enabled := false
	for _, b := range g.kitchenButtons() {
		if b.id == id && b.enabled {
			enabled = true
			break
		}
	}
	if !enabled {
		return
	}
	p.message = ""
	p.focus = id
	if p.ticket != nil {
		if id == kitchenCancel {
			g.interruptKitchenInput()
			return
		}
		if id != kitchenConfirm {
			return
		}
		ticket := p.ticket
		job := ticket.Job()
		p.ticket = nil
		ev, err := g.s.CommitKitchen(ticket)
		ticket.Cancel()
		if err != nil {
			p.message = kitchenFeedback(err)
			p.focus = kitchenClose
			return
		}
		p.message = fmt.Sprintf("Đã nạp mẻ %s ×%d · hẹn %02d:%02d.", r.KitchenJobName(job), job.Batch, job.ReadyMinute%r.Day/60, job.ReadyMinute%60)
		if ticket.Collecting() {
			p.message = fmt.Sprintf("Đã nhận %s ×%d vào túi.", r.KitchenJobName(job), job.Batch)
		}
		if ev.Sequence > 0 && (g.ui == nil || !g.ui.reduced) {
			p.flash = 24
		}
		p.focus = kitchenClose
		return
	}
	if p.picker > 0 {
		i := p.picker - 1
		if id == kitchenCancel {
			g.interruptKitchenInput()
			return
		}
		c, _ := g.kitchenCandidate()
		choices := c.Ingredients[i].Allowed
		if j := id - kitchenOption; j >= 0 && j < len(choices) {
			p.choices[i] = choices[j]
		}
		p.picker, p.focus = 0, kitchenChoice+i
		return
	}
	switch {
	case id == kitchenClose:
		g.closeKitchen()
	case id == kitchenOrders:
		g.closeKitchen()
		g.openResidentOrders()
	case id >= kitchenRecipe && id < kitchenRecipe+len(r.KitchenRecipes()):
		g.kitchenSelect(id - kitchenRecipe)
	case id >= kitchenBatch1 && id <= kitchenBatch10:
		p.batch = []int{1, 5, 10}[id-kitchenBatch1]
	case id >= kitchenChoice && id < kitchenChoice+len(p.choices):
		c, _ := g.kitchenCandidate()
		i := id - kitchenChoice
		p.picker = i + 1
		p.focus = kitchenCancel
		if j := slices.Index(c.Ingredients[i].Allowed, p.choices[i]); j >= 0 {
			p.focus = kitchenOption + j
		}
	case id == kitchenStart:
		c, _ := g.kitchenCandidate()
		t, err := g.s.PreviewKitchenStart(c.ID, p.choices, p.batch)
		if err != nil {
			p.message = kitchenFeedback(err)
			return
		}
		p.ticket = t
		p.focus = kitchenCancel
	case id >= kitchenCollect && id < kitchenCollect+2:
		jobs := g.s.KitchenJobs()
		i := id - kitchenCollect
		if i >= len(jobs) {
			return
		}
		t, err := g.s.PreviewKitchenCollect(jobs[i].ID)
		if err != nil {
			p.message = kitchenFeedback(err)
			return
		}
		p.ticket = t
		p.focus = kitchenCancel
	}
}
func (g *riverGame) kitchenPointer(x, y int, press, release bool) {
	p := &g.kitchenPanel
	hit := 0
	for _, b := range g.kitchenButtons() {
		if b.enabled && b.b.contains(x, y) {
			hit = b.id
			break
		}
	}
	if press {
		p.pressed = hit
		p.pointer = g.kitchenTarget(hit)
	}
	if release {
		old, original := p.pressed, p.pointer
		p.pressed, p.pointer = 0, kitchenPress{}
		current := g.kitchenTarget(hit)
		if hit != 0 && hit == old &&
			original.recipe == current.recipe && original.batch == current.batch &&
			original.picker == current.picker && original.minute == current.minute && original.seq == current.seq &&
			original.jobID == current.jobID && original.ticket == current.ticket &&
			slices.Equal(original.choices, current.choices) {
			g.kitchenActivate(hit)
		}
	}
}
func (g *riverGame) kitchenTarget(id int) kitchenPress {
	p := &g.kitchenPanel
	t := kitchenPress{recipe: p.recipe, batch: p.batch, picker: p.picker, ticket: p.ticket, choices: slices.Clone(p.choices), minute: g.s.Minutes}
	if g.s.Economy != nil {
		t.seq = g.s.Economy.TransactionSeq
	}
	if id >= kitchenCollect && id < kitchenCollect+2 {
		jobs := g.s.KitchenJobs()
		if i := id - kitchenCollect; i < len(jobs) {
			t.jobID = uint64(jobs[i].ID)
		}
	}
	return t
}

func (g *riverGame) kitchenViewport(w, h int) {
	p := &g.kitchenPanel
	size := [2]int{w, h}
	if p.viewport != size {
		p.pressed, p.pointer = 0, kitchenPress{}
		p.viewport = size
	}
}

func (g *riverGame) kitchenNavigate(delta int) {
	p := &g.kitchenPanel
	p.pressed = 0
	var ids []int
	for _, b := range g.kitchenButtons() {
		if b.enabled {
			ids = append(ids, b.id)
		}
	}
	if len(ids) == 0 {
		return
	}
	j := 0
	for i, id := range ids {
		if id == p.focus {
			j = i
			break
		}
	}
	p.focus = ids[(j+delta+len(ids))%len(ids)]
}
func (g *riverGame) kitchenInput() {
	p := &g.kitchenPanel
	if p.owner != g.s || !g.s.AtKitchen() {
		g.closeKitchen()
		return
	}
	if !e.IsFocused() {
		g.interruptKitchenInput()
		return
	}
	if g.ui != nil && g.ui.reduced {
		p.flash = 0
	} else if p.flash > 0 {
		p.flash--
	}
	g.kitchenViewport(e.WindowSize())
	key := inpututil.IsKeyJustPressed
	if key(e.KeyEscape) || townPadTap(e.StandardGamepadButtonRightRight) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight) {
		if p.ticket != nil || p.picker > 0 {
			g.interruptKitchenInput()
		} else {
			g.closeKitchen()
		}
		return
	}
	if key(e.KeyTab) && (e.IsKeyPressed(e.KeyShiftLeft) || e.IsKeyPressed(e.KeyShiftRight)) || key(e.KeyUp) || key(e.KeyLeft) || townPadTap(e.StandardGamepadButtonLeftTop) || townPadTap(e.StandardGamepadButtonLeftLeft) {
		g.kitchenNavigate(-1)
		return
	}
	if key(e.KeyDown) || key(e.KeyRight) || key(e.KeyTab) || townPadTap(e.StandardGamepadButtonLeftBottom) || townPadTap(e.StandardGamepadButtonLeftRight) {
		g.kitchenNavigate(1)
		return
	}
	if key(e.KeyEnter) || key(e.KeySpace) || townPadTap(e.StandardGamepadButtonRightBottom) {
		g.kitchenActivate(p.focus)
		return
	}
	x, y := e.CursorPosition()
	g.kitchenPointer(x, y, inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft), inpututil.IsMouseButtonJustReleased(e.MouseButtonLeft))
}
func (g *riverGame) drawKitchen(dst *e.Image) {
	scene := g.renderState()
	p := &g.kitchenPanel
	if p.owner == nil {
		return
	}
	u := g.ui
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 175})
	bevel(dst, 116, 72, 1046, marketPanelBottom-72, farmCream)
	fill(dst, 126, 82, 1026, 61, farmGreen)
	tx := 148.
	if stove := g.art["kitchen-stove"]; stove != nil {
		op := e.DrawImageOptions{Filter: e.FilterNearest}
		op.GeoM.Scale(1.5, 1.5)
		op.GeoM.Translate(148, 88)
		dst.DrawImage(stove, &op)
		tx = 184
	}
	u.label(dst, tx, 94, "Bếp quán trọ Ba Mái", 27, farmCream)
	u.fitLabel(dst, 650, 98, 350, fmt.Sprintf("Ngày %d · %02d:%02d · %d xu", r.FairCalendarDay(scene.Minutes), scene.Minutes%r.Day/60, scene.Minutes%60, scene.Coins), 20, farmCream)
	if p.picker > 0 {
		c, _ := g.kitchenCandidate()
		u.center(dst, 640, 158, "Chọn "+c.Ingredients[p.picker-1].Label, 26, bark)
		u.center(dst, 640, 191, "Cần / có tính cho cả mẻ, kể cả khi dùng cùng nguyên liệu hai lần.", 17, farmMuted)
	} else if t := p.ticket; t != nil {
		j := t.Job()
		title := "Xem trước nạp mẻ"
		if t.Collecting() {
			title = "Xem trước nhận món"
		}
		u.center(dst, 640, 165, title+" · chưa thay đổi túi", 26, bark)
		y := 220.
		if !t.Collecting() {
			for _, a := range j.Inputs {
				g.farmIcon(dst, a.Item, 350, y+12)
				u.label(dst, 380, y, fmt.Sprintf("Túi −%d %s", a.Quantity, a.Item.Name()), 22, bark)
				y += 38
			}
		}
		for _, a := range j.Outputs {
			g.farmIcon(dst, a.Item, 350, y+12)
			u.label(dst, 380, y, fmt.Sprintf("%s ×%d · giá %d xu", a.Item.Name(), a.Quantity, scene.ItemPrice(a.Item)*a.Quantity), 22, farmGreen)
			y += 38
		}
		if !t.Collecting() {
			u.label(dst, 320, y+4, fmt.Sprintf("Nấu %d phút · Xong ngày %d, %02d:%02d", j.ReadyMinute-j.StartMinute, r.FairCalendarDay(j.ReadyMinute), j.ReadyMinute%r.Day/60, j.ReadyMinute%60), 22, bark)
		}
	} else {
		recipeX := 144.
		if g.drawOriginalUIIcon(dst, "kitchen_recipe", 144, 144, 1) {
			recipeX += 22
		}
		u.label(dst, recipeX, 143, "CÔNG THỨC", 15, farmMuted)
		if c, ok := g.kitchenCandidate(); ok {
			out, _ := r.KitchenProduct(c.ID)
			g.farmIcon(dst, out, 680, 155)
			u.fitLabel(dst, 704, 144, 430, fmt.Sprintf("%s · %d phút/món", c.Name, c.DurationMinutes), 21, bark)
			pview, err := r.PlanCookingCandidate(scene, c.ID, p.choices, p.batch, scene.KitchenUnlocks())
			if lock := g.kitchenLock(c); lock != "" {
				u.fitLabel(dst, 656, 385, 480, lock, 19, clay)
			} else if err != nil {
				u.fitLabel(dst, 656, 385, 480, kitchenFeedback(err), 19, clay)
			} else {
				u.fitLabel(dst, 656, 382, 480, fmt.Sprintf("%d món · %d phút · giá %d xu (nguyên liệu %d xu)", pview.OutputUnits, pview.DurationMinutes, pview.ProposedSaleValue, pview.RawValue), 19, farmGreen)
				if _, err := scene.PreviewKitchenStart(c.ID, p.choices, p.batch); err != nil {
					u.fitLabel(dst, 656, 402, 480, kitchenFeedback(err), 13, clay)
				}
			}
		}
		u.label(dst, 144, 395, "HÀNG ĐỢI · tối đa 2 mẻ", 19, bark)
		for i, j := range scene.KitchenJobs() {
			y := float64(429 + i*62)
			phase := "Chờ"
			switch j.Phase(scene.Minutes) {
			case r.ProcessingWorking:
				phase = "Nấu"
			case r.ProcessingReady:
				phase = "Xong"
			}
			u.fitLabel(dst, 144, y, 285, fmt.Sprintf("%s ×%d · %s", r.KitchenJobName(j), j.Batch, phase), 19, bark)
			u.fitLabel(dst, 144, y+23, 285, fmt.Sprintf("Xong ngày %d · %02d:%02d", r.FairCalendarDay(j.ReadyMinute), j.ReadyMinute%r.Day/60, j.ReadyMinute%60), 15, farmMuted)
			if j.Phase(scene.Minutes) == r.ProcessingWorking {
				fill(dst, 144, y+45, 260, 5, farmLine)
				progress := float64(scene.Minutes-j.StartMinute) / float64(j.ReadyMinute-j.StartMinute)
				fill(dst, 144, y+45, 260*progress, 5, farmGreen)
			}
		}
		if len(scene.KitchenJobs()) == 0 {
			u.label(dst, 144, 447, "Chưa có mẻ. Nạp rồi quay lại khi xong.", 18, farmMuted)
		}
		u.fitLabel(dst, 656, 544, 480, "Bếp dùng túi nông sản · không lấy hàng đã ký gửi.", 17, farmMuted)
	}
	for _, b := range g.kitchenButtons() {
		x, y, w, h := float64(b.b.x), float64(b.b.y), float64(b.b.w), float64(b.b.h)
		bg, fg := invLight, bark
		if p.ticket == nil && p.picker == 0 && (b.id == kitchenRecipe+p.recipe || b.id == kitchenBatch1 && p.batch == 1 || b.id == kitchenBatch5 && p.batch == 5 || b.id == kitchenBatch10 && p.batch == 10) {
			bg = rgb{224, 236, 198, 255}
		}
		if !b.enabled {
			bg, fg = invField, farmMuted
		} else if b.b.contains(g.mouseX, g.mouseY) {
			bg = rgb{231, 234, 198, 255}
		}
		if b.enabled && p.pressed == b.id {
			y += 2
		}
		fill(dst, x, y, w, h, bg)
		border(dst, x, y, w, h, 1, farmLine)
		if b.enabled && p.focus == b.id {
			border(dst, x+1, y+1, w-2, h-2, 3, farmGreen)
		}
		var icon r.FarmItem
		hasIcon := false
		if i := b.id - kitchenRecipe; i >= 0 {
			if recipes := r.KitchenRecipes(); i < len(recipes) {
				icon, hasIcon = r.KitchenProduct(recipes[i].ID)
			}
		}
		if c, ok := g.kitchenCandidate(); ok && p.picker > 0 {
			options := c.Ingredients[p.picker-1].Allowed
			if j := b.id - kitchenOption; j >= 0 && j < len(options) {
				icon, hasIcon = options[j], true
			}
		}
		textShift := 0.
		if hasIcon {
			g.farmIcon(dst, icon, x+24, y+h/2)
			textShift = 37
		}
		u.fitLabel(dst, x+8+textShift, y+(h-22)/2, w-16-textShift, b.label, 18, fg)
	}
	msg := p.message
	if msg == "" && p.ticket == nil && p.picker == 0 {
		msg = kitchenDefaultReceipt
	}
	if msg == "" && p.picker > 0 {
		msg = "Chọn để đổi nguyên liệu. Không trừ hàng trong túi."
	}
	if msg == "" && p.ticket != nil {
		msg = "Kiểm tra nguyên liệu và món trước khi xác nhận. Hủy không mất đồ."
	}
	fill(dst, 144, marketReceiptY, 992, marketReceiptH, invGreen)
	if p.flash > 0 && !u.reduced {
		border(dst, 144, marketReceiptY, 992, marketReceiptH, 2, farmAmber)
	}
	u.fitLabel(dst, 156, 594, 968, msg, 18, white)
	u.fitLabel(dst, 144, marketHelpY, 992, marketHelpText, marketHelpSize, farmMuted)
}
