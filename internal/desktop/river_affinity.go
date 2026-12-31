package desktop

import (
	"errors"
	"fmt"
	"strings"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"math"
)

const (
	affClose = 1 + iota
	affGift
	affBack
	affConfirm
	affPrev
	affNext
	affProfile = 20
	affStory   = 40
	affItem    = 60
)
const affinityGiftPageSize = 6

type riverAffinityPanel struct {
	owner                          *r.State
	selected, page, focus, pressed int
	mode                           int // 0 diary, 1 choose gift, 2 story, 3 confirm
	story                          int
	ticket                         *r.AffinityGiftTicket
	message, expression            string
	neutral, wasRunnable           bool
	viewport                       [2]int
	flash                          int
	idleTick                       int
	idleFocused                    bool
}

func (g *riverGame) affinityModal() bool { return g.affinityPanel.owner != nil }
func (g *riverGame) affinityID() string {
	p := r.AffinityProfiles()
	i := g.affinityPanel.selected
	if i < 0 || i >= len(p) {
		return ""
	}
	return p[i].ID
}
func (g *riverGame) affinityTick() int { return g.frame % r.TownLifeTicksPerMinute }
func (g *riverGame) affinityConflict() bool {
	return g.s == nil || !g.s.InTown() || g.help || g.mapOpen || g.townUI.bag || g.townTrade.open || g.residentOrders.open || g.gardenModal() || g.collectionModal() || g.marketPanel.mode != 0 || g.kitchenPanel.owner != nil || g.forge.owner != nil || g.fishingModal() || g.saveExit.open
}
func (g *riverGame) openTownAffinity() bool {
	if g.s == nil || !g.s.InTown() || !g.townUI.bag {
		return false
	}
	g.townUI.bag = false
	g.townUI.pressed = 0
	if g.affinityConflict() {
		g.townUI.bag = true
		return false
	}
	id := g.s.NearbyAffinityResidentAt(g.townPoseTime())
	i := 0
	for j, p := range r.AffinityProfiles() {
		if p.ID == id {
			i = j
			break
		}
	}
	previous := e.IsRunnableOnUnfocused()
	e.SetRunnableOnUnfocused(true)
	g.affinityPanel = riverAffinityPanel{owner: g.s, selected: i, focus: affProfile + i, wasRunnable: previous, expression: "neutral"}
	g.fishingDisarm(true)
	g.fishing.selected = false
	g.velocity = world.Vec{}
	g.held = 0
	g.mouseWorld = false
	g.pointer = false
	return true
}
func (g *riverGame) interruptAffinityInput() {
	p := &g.affinityPanel
	if p.owner == nil {
		return
	}
	p.pressed = 0
	p.neutral = false
	p.flash = 0
	p.idleTick, p.idleFocused = 0, false
	if p.ticket != nil {
		p.ticket.Cancel()
		p.ticket = nil
		p.mode = 1
		p.focus = affBack
		p.message = "Đã hủy xem trước; túi không đổi."
	}
}
func (g *riverGame) closeAffinity(returnBag bool) {
	if !g.affinityModal() {
		return
	}
	was := g.affinityPanel.wasRunnable
	g.interruptAffinityInput()
	g.affinityPanel = riverAffinityPanel{}
	e.SetRunnableOnUnfocused(was)
	if returnBag && g.s != nil && g.s.InTown() {
		g.townUI.bag = true
		g.townUI.pressed = 0
		g.townUI.fishingFocus = 4
	}
}
func (g *riverGame) affinityGiftItems() []r.FarmItem {
	if g.s == nil {
		return nil
	}
	id := g.affinityID()
	var out []r.FarmItem
	for item := r.FarmItem(0); item < r.FarmItemCount; item++ {
		if g.s.BagQty(item) > 0 && r.AffinityGiftValue(id, item) > 0 {
			out = append(out, item)
		}
	}
	return out
}
func (g *riverGame) affinityButtons() []farmButton {
	scene := g.renderState()
	p := &g.affinityPanel
	if p.owner == nil || p.owner != scene {
		return nil
	}
	add := func(id, x, y, w, h int, label string, on bool) farmButton {
		return farmButton{id, box{x, y, w, h}, label, on}
	}
	if p.mode == 3 && p.ticket != nil {
		return []farmButton{add(affBack, 350, 515, 260, 48, "Hủy xem trước", true), add(affConfirm, 670, 515, 260, 48, "Tặng 1 món", true)}
	}
	if p.mode == 2 {
		return []farmButton{add(affBack, 490, 515, 300, 48, "Về nhật ký", true)}
	}
	if p.mode == 1 {
		items := g.affinityGiftItems()
		page := p.page
		out := []farmButton{add(affBack, 144, 88, 125, 43, "Trở về", true)}
		for i := 0; i < affinityGiftPageSize && page*affinityGiftPageSize+i < len(items); i++ {
			item := items[page*affinityGiftPageSize+i]
			out = append(out, add(affItem+i, 300+(i%2)*350, 220+(i/2)*78, 330, 62, fmt.Sprintf("%s ×%d · +%d", item.Name(), scene.BagQty(item), min(100-scene.ResidentAffinityScore(g.affinityID()), r.AffinityGiftValue(g.affinityID(), item))), true))
		}
		out = append(out, add(affPrev, 300, 485, 160, 40, "‹ Trước", page > 0), add(affNext, 820, 485, 160, 40, "Tiếp ›", (page+1)*affinityGiftPageSize < len(items)))
		return out
	}
	out := []farmButton{add(affClose, 1026, 88, 110, 42, "Đóng", true)}
	for i, profile := range r.AffinityProfiles() {
		name := r.ResidentOrderName(profile.ID)
		label := name + " · chưa gặp"
		if scene.ResidentMet(profile.ID) {
			label = fmt.Sprintf("%s · %d/100", name, scene.ResidentAffinityScore(profile.ID))
		}
		out = append(out, add(affProfile+i, 144, 160+i*48, 306, 42, label, true))
	}
	v := scene.ResidentAffinityAt(g.affinityID(), g.townPoseTime())
	for i, s := range v.Stories {
		label := fmt.Sprintf("%d · Chưa mở", s.Threshold)
		if s.Unlocked {
			label = fmt.Sprintf("%d · Mẩu chuyện", s.Threshold)
			if !s.Seen {
				label += " mới"
			}
		}
		out = append(out, add(affStory+i, 490+(i%2)*323, 437+(i/2)*50, 312, 44, label, s.Unlocked))
	}
	return append(out, add(affGift, 490, 369, 633, 46, "Tặng quà · chọn 1 món", v.Met && v.Nearby && !v.GiftToday && v.Score < 100 && len(g.affinityGiftItems()) > 0))
}
func affinityError(err error) string {
	switch {
	case errors.Is(err, r.ErrAffinityUnmet):
		return "Hãy gặp cư dân trước."
	case errors.Is(err, r.ErrAffinityReach):
		return "Đứng gần đúng cư dân hoặc quầy của họ."
	case errors.Is(err, r.ErrAffinityDaily):
		return "Hôm nay đã tặng quà."
	case errors.Is(err, r.ErrAffinityMax):
		return "Thiện cảm đã đạt tối đa."
	case errors.Is(err, r.ErrEconomyInput):
		return "Túi không còn món này."
	default:
		return "Xem trước đã hết hiệu lực. Túi không đổi."
	}
}
func (g *riverGame) affinityBack() {
	p := &g.affinityPanel
	switch p.mode {
	case 3:
		g.interruptAffinityInput()
	case 1, 2:
		p.mode = 0
		p.focus = affProfile + p.selected
		p.pressed = 0
		p.neutral = false
	default:
		g.closeAffinity(true)
	}
}
func (g *riverGame) affinityActivate(id int) {
	p := &g.affinityPanel
	if p.owner != g.s || g.affinityConflict() {
		g.closeAffinity(false)
		return
	}
	if id == affBack {
		g.affinityBack()
		return
	}
	if id == affClose {
		g.closeAffinity(true)
		return
	}
	on := false
	for _, b := range g.affinityButtons() {
		if b.id == id && b.enabled {
			on = true
			break
		}
	}
	if !on {
		return
	}
	switch {
	case p.mode == 3 && id == affConfirm:
		t := p.ticket
		p.ticket = nil
		rec, err := g.s.CommitAffinityGiftAt(t, g.townPoseTime())
		p.mode = 0
		p.pressed = 0
		p.neutral = false
		p.focus = affProfile + p.selected
		if err != nil {
			p.message = affinityError(err)
			return
		}
		p.message = fmt.Sprintf("Đã tặng quà · +%d thiện cảm (%d/100).", rec.After-rec.Before, rec.After)
		if rec.NewStories != 0 {
			p.message += " Mở mẩu chuyện mới!"
		}
		p.expression = "smile"
		p.flash = 40
	case p.mode == 1 && id >= affItem && id < affItem+affinityGiftPageSize:
		i := p.page*affinityGiftPageSize + id - affItem
		items := g.affinityGiftItems()
		if i >= len(items) {
			return
		}
		t, err := g.s.PreviewAffinityGiftAt(g.affinityID(), items[i], g.townPoseTime())
		if err != nil {
			p.message = affinityError(err)
			return
		}
		p.ticket = t
		p.mode = 3
		p.focus = affBack
		p.pressed = 0
		p.neutral = false
		p.message = ""
	case p.mode == 1 && id == affPrev:
		p.page = max(0, p.page-1)
		p.pressed = 0
	case p.mode == 1 && id == affNext:
		p.page++
		p.pressed = 0
	case p.mode == 0 && id >= affProfile && id < affProfile+len(r.AffinityProfiles()):
		p.selected = id - affProfile
		p.focus = id
		p.message = ""
		p.expression = "neutral"
		p.flash = 0
		p.idleTick, p.idleFocused = 0, false
	case p.mode == 0 && id >= affStory && id < affStory+4:
		i := id - affStory
		if !g.s.ReadAffinityStory(g.affinityID(), i) {
			return
		}
		p.story = i
		p.mode = 2
		p.focus = affBack
		p.pressed = 0
		p.neutral = false
		p.expression = "thoughtful"
		p.message = ""
	case p.mode == 0 && id == affGift:
		p.mode = 1
		p.page = 0
		p.focus = affBack
		p.pressed = 0
		p.neutral = false
		p.message = ""
	}
}

// Spatial navigation stays inside the current overlay; profile rows
// update the read-only detail pane immediately without performing a greeting.
func (g *riverGame) affinitySetFocus(id int) {
	p := &g.affinityPanel
	p.focus = id
	if p.mode == 0 && id >= affProfile && id < affProfile+len(r.AffinityProfiles()) {
		selected := id - affProfile
		if p.selected != selected {
			p.selected = selected
			p.expression = "neutral"
			p.message = ""
			p.flash = 0
			p.idleTick, p.idleFocused = 0, false
		}
	}
}
func (g *riverGame) affinityNeighbour(buttons []farmButton, focus, dx, dy int) int {
	p := &g.affinityPanel
	if p.mode == 0 && dx > 0 && focus >= affProfile && focus < affProfile+len(r.AffinityProfiles()) {
		for _, id := range []int{affGift, affStory, affStory + 1, affStory + 2, affStory + 3, affClose} {
			for _, b := range buttons {
				if b.id == id && b.enabled {
					return id
				}
			}
		}
	}
	if p.mode == 0 && dx < 0 && (focus == affClose || focus == affGift || focus >= affStory && focus < affStory+4) {
		return affProfile + p.selected
	}
	var here box
	found := false
	for _, b := range buttons {
		if b.id == focus && b.enabled {
			here = b.b
			found = true
			break
		}
	}
	if !found {
		for _, b := range buttons {
			if b.enabled {
				return b.id
			}
		}
		return 0
	}
	best, score := focus, 1<<30
	x, y := here.x+here.w/2, here.y+here.h/2
	for _, b := range buttons {
		if !b.enabled || b.id == focus {
			continue
		}
		ax, ay := b.b.x+b.b.w/2-x, b.b.y+b.b.h/2-y
		forward, cross := ax*dx+ay*dy, ax*dy-ay*dx
		if forward <= 0 {
			continue
		}
		if cross < 0 {
			cross = -cross
		}
		if n := 32*forward + 70*cross; n < score {
			best, score = b.id, n
		}
	}
	return best
}
func (g *riverGame) stepAffinityInput(in riverCollectionInput) {
	p := &g.affinityPanel
	if p.owner == nil {
		return
	}
	if p.owner != g.s || g.affinityConflict() {
		g.closeAffinity(false)
		return
	}
	if in.viewport != ([2]int{}) {
		old := p.viewport
		p.viewport = in.viewport
		if old != ([2]int{}) && old != in.viewport {
			g.interruptAffinityInput()
			return
		}
	}
	g.velocity = world.Vec{}
	if !in.focused {
		g.interruptAffinityInput()
		return
	}
	p.idleFocused = true
	if g.ui != nil && g.ui.reduced {
		p.idleTick = 0
	} else {
		p.idleTick = (p.idleTick + 1) % 216
	}
	if p.flash > 0 {
		p.flash--
	}
	if in.back {
		g.affinityBack()
		return
	}
	if !p.neutral {
		if !in.confirmDown && !in.down && !in.press && !in.release && !in.confirmTap {
			p.neutral = true
		}
		return
	}
	buttons := g.affinityButtons()
	var ids []int
	hit := 0
	for _, b := range buttons {
		if b.enabled {
			ids = append(ids, b.id)
			if b.b.contains(in.x, in.y) {
				hit = b.id
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	at := 0
	for i, id := range ids {
		if id == p.focus {
			at = i
			break
		}
	}
	if in.dx != 0 || in.dy != 0 {
		g.affinitySetFocus(g.affinityNeighbour(buttons, ids[at], in.dx, in.dy))
		p.pressed = 0
		return
	}
	if in.confirmTap {
		if in.press || in.down || in.release || p.pressed != 0 {
			p.neutral = false
			p.pressed = 0
			return
		}
		g.affinityActivate(ids[at])
		return
	}
	if in.confirmDown {
		p.pressed = 0
		return
	}
	if in.press {
		p.pressed = hit
		if hit != 0 {
			g.affinitySetFocus(hit)
		}
	}
	if (in.down || in.release) && p.pressed != hit {
		p.pressed = 0
	}
	if in.release {
		old := p.pressed
		p.pressed = 0
		if old != 0 && old == hit {
			g.affinityActivate(hit)
		}
	} else if !in.down && !in.press {
		p.pressed = 0
	}
}
func (g *riverGame) affinityInput() {
	tap := inpututil.IsKeyJustPressed
	x, y := e.CursorPosition()
	left := e.MouseButtonLeft
	in := riverCollectionInput{focused: e.IsFocused(), back: tap(e.KeyEscape) || tap(e.KeyI) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight), confirmTap: tap(e.KeyEnter) || tap(e.KeySpace), confirmDown: e.IsKeyPressed(e.KeyEnter) || e.IsKeyPressed(e.KeySpace), press: inpututil.IsMouseButtonJustPressed(left), down: e.IsMouseButtonPressed(left), release: inpututil.IsMouseButtonJustReleased(left), x: x, y: y}
	for _, d := range []struct {
		k      e.Key
		b      e.StandardGamepadButton
		dx, dy int
	}{{e.KeyArrowLeft, e.StandardGamepadButtonLeftLeft, -1, 0}, {e.KeyArrowRight, e.StandardGamepadButtonLeftRight, 1, 0}, {e.KeyArrowUp, e.StandardGamepadButtonLeftTop, 0, -1}, {e.KeyArrowDown, e.StandardGamepadButtonLeftBottom, 0, 1}} {
		if tap(d.k) || townPadTap(d.b) {
			in.dx, in.dy = d.dx, d.dy
			break
		}
	}
	for _, id := range e.AppendGamepadIDs(nil) {
		if e.IsStandardGamepadLayoutAvailable(id) {
			in.confirmDown = in.confirmDown || e.IsStandardGamepadButtonPressed(id, e.StandardGamepadButtonRightBottom)
			in.confirmTap = in.confirmTap || inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonRightBottom)
			in.back = in.back || inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonRightRight) || inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonCenterRight)
			break
		}
	}
	w, h := e.WindowSize()
	in.viewport = [2]int{w, h}
	g.stepAffinityInput(in)
}

// residentIdleLook resolves the same daytime outfit used by the town renderer.
// No fabricated portrait or ambiguous skin fallback when the authored look is missing.
func residentIdleLook(id string) string {
	for _, routine := range rc.Active().TownLife.Routines {
		if routine.ResidentID == id {
			return routine.Look
		}
	}
	return ""
}
func (g *riverGame) residentIdleAvailable(id string) bool {
	return g.cast.IdleUIFrame(residentIdleLook(id), 0) != nil
}
func (g *riverGame) residentIdleSprite(dst *e.Image, id string, x, y, size float64, static bool) bool {
	if dst == nil || size <= 0 {
		return false
	}
	tick := g.frame
	if g.affinityModal() {
		tick = g.affinityPanel.idleTick
		if !g.affinityPanel.idleFocused {
			tick = 0
		}
	} else if !e.IsFocused() {
		tick = 0
	}
	if static || (g.ui != nil && g.ui.reduced) {
		tick = 0
	}
	im := g.cast.IdleUIFrame(residentIdleLook(id), tick)
	if im == nil {
		return false
	}
	w, h := float64(im.Bounds().Dx()), float64(im.Bounds().Dy())
	if w <= 0 || h <= 0 {
		return false
	}
	scale := math.Min(3, math.Min(size/w, size/h))
	if static {
		scale = math.Min(1, scale)
	}
	if scale >= 1 {
		scale = math.Floor(scale)
	}
	op := e.DrawImageOptions{Filter: e.FilterNearest}
	op.GeoM.Scale(scale, scale)
	op.GeoM.Translate(math.Floor(x+(size-w*scale)/2), math.Floor(y+(size-h*scale)/2))
	dst.DrawImage(im, &op)
	return true
}

// Wrap at stable layout width before rendering, so text never shrinks
// because the old half-width portrait consumed the reading card.
func (g *riverGame) affinityTextLines(txt string, w, size float64, maxLines int) []string {
	words := strings.Fields(txt)
	var lines []string
	line := ""
	for _, word := range words {
		candidate := strings.TrimSpace(line + " " + word)
		if line != "" && g.ui.measure(candidate, size) > w && len(lines) < maxLines-1 {
			lines = append(lines, line)
			line = word
		} else {
			line = candidate
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}
func (g *riverGame) affinityText(dst *e.Image, x, y, w, size float64, txt string, c rgb, maxLines int) {
	for i, line := range g.affinityTextLines(txt, w, size, maxLines) {
		g.ui.fitLabel(dst, x, y+float64(i)*(size+6), w, line, size, c)
	}
}
func (g *riverGame) drawAffinity(dst *e.Image) {
	scene := g.renderState()
	p := &g.affinityPanel
	if p.owner == nil || p.owner != scene {
		return
	}
	u := g.ui
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 175})
	bevel(dst, 116, 72, 1046, marketPanelBottom-72, farmCream)
	fill(dst, 126, 82, 1026, 61, farmGreen)
	u.center(dst, 640, 96, "Nhật ký cư dân", 27, farmCream)
	v := scene.ResidentAffinityAt(g.affinityID(), g.townPoseTime())
	if p.mode == 3 && p.ticket != nil {
		q := p.ticket.Quote()
		u.center(dst, 640, 165, "Xem trước tặng quà · chưa thay đổi túi", 26, bark)
		g.residentIdleSprite(dst, q.ResidentID, 394, 222, 96, false)
		u.label(dst, 510, 220, v.Name, 26, bark)
		g.farmIcon(dst, q.Item, 530, 275)
		u.label(dst, 555, 264, fmt.Sprintf("Túi bớt 1 %s · còn %d", q.Item.Name(), q.Owned-1), 21, bark)
		u.label(dst, 510, 305, fmt.Sprintf("+%d thiện cảm · %d thành %d/100", q.Gain, q.Before, q.After), 22, farmGreen)
		if q.Liked {
			u.label(dst, 510, 345, "Món yêu thích", 18, farmGreen)
		} else {
			u.label(dst, 510, 345, "Quà trung tính", 18, farmMuted)
		}
		u.center(dst, 640, 435, "Chỉ xác nhận mới tặng; tối đa một quà mỗi ngày.", 20, bark)
	} else if p.mode == 2 {
		story := v.Stories[p.story]
		title := fmt.Sprintf("Mẩu chuyện · %s · mốc %d", v.Name, story.Threshold)
		if g.residentIdleSprite(dst, v.ID, 400, 161, 50, false) {
			border(dst, 400, 161, 50, 52, 1, farmLine)
			u.fitLabel(dst, 463, 173, 465, title, 26, bark)
		} else {
			u.center(dst, 640, 167, title, 26, bark)
		}
		fill(dst, 350, 223, 581, 197, invLight)
		border(dst, 350, 223, 581, 197, 1, farmLine)
		g.affinityText(dst, 375, 243, 531, 23, story.Text, bark, 5)
		u.center(dst, 640, 430, "Đã đọc · không có thưởng xu hoặc vật phẩm.", 19, farmMuted)
	} else if p.mode == 1 {
		u.center(dst, 640, 166, "Chọn quà cho "+v.Name, 25, bark)
		items := g.affinityGiftItems()
		if len(items) == 0 {
			u.center(dst, 640, 335, "Không có món quà hợp lệ trong túi.", 22, bark)
		}
		u.center(dst, 640, 493, fmt.Sprintf("%d / %d", p.page+1, max(1, (len(items)+affinityGiftPageSize-1)/affinityGiftPageSize)), 20, bark)
		u.center(dst, 640, 549, "Chỉ lấy một món từ túi nông sản, không lấy hàng ký gửi.", 18, farmMuted)
	} else {
		u.label(dst, 144, 142, "CƯ DÂN", 14, farmMuted)
		textX, hintWidth, barY, scoreY := 490., 630., 278., 303.
		if v.Met && g.residentIdleSprite(dst, v.ID, 497, 181, 48, false) {
			border(dst, 496, 179, 50, 52, 1, farmLine)
			textX, hintWidth = 563, 557
		}
		u.label(dst, textX, 164, v.Name, 29, bark)
		u.label(dst, textX, 204, v.Role, 20, farmMuted)
		u.fitLabel(dst, textX, 235, hintWidth, v.Hint, 19, bark)
		fill(dst, 490, barY, 633, 18, invField)
		fill(dst, 490, barY, 633*float64(v.Score)/100, 18, farmGreen)
		u.label(dst, 490, scoreY, fmt.Sprintf("Thiện cảm %d/100", v.Score), 20, bark)
		if v.Met {
			likes := "Thích: " + v.Likes[0].Name() + ", " + v.Likes[1].Name()
			u.fitLabel(dst, 720, scoreY, 398, likes, 19, bark)
			talk, gift := "Chưa nói chuyện hôm nay", "Chưa tặng quà hôm nay"
			if v.TalkToday {
				talk = "Đã nói chuyện hôm nay"
			}
			if v.GiftToday {
				gift = "Đã tặng quà hôm nay"
			}
			u.fitLabel(dst, 490, 337, 630, talk+" · "+gift, 18, farmMuted)
		} else {
			u.label(dst, 490, 337, "Hãy làm quen để biết sở thích.", 19, farmMuted)
		}
		u.label(dst, 490, 419, "MẨU CHUYỆN", 14, farmMuted)
	}
	for _, b := range g.affinityButtons() {
		x, y, w, h := float64(b.b.x), float64(b.b.y), float64(b.b.w), float64(b.b.h)
		bg, fg := invLight, bark
		if p.mode == 0 && b.id == affProfile+p.selected {
			bg = rgb{224, 236, 198, 255}
		}
		if !b.enabled {
			bg, fg = invField, farmMuted
		}
		if b.enabled && p.pressed == b.id {
			y += 2
		}
		fill(dst, x, y, w, h, bg)
		border(dst, x, y, w, h, 1, farmLine)
		if b.enabled && p.focus == b.id {
			border(dst, x+1, y+1, w-2, h-2, 3, farmGreen)
		}
		labelX := x + 9
		// Only the two actual, enabled gift actions get the decorative cue.
		// Keep disabled labels, item art, cancel and all interaction unchanged.
		if b.enabled && ((p.mode == 0 && b.id == affGift) || (p.mode == 3 && b.id == affConfirm)) {
			if g.drawOriginalUIIcon(dst, "affinity_gift", x+9, y+(h-32)/2, 2) {
				labelX = x + 49
			}
		} else if p.mode == 0 && b.id >= affProfile && b.id < affProfile+len(r.AffinityProfiles()) {
			id := r.AffinityProfiles()[b.id-affProfile].ID
			if scene.ResidentMet(id) && g.residentIdleSprite(dst, id, x+5, y+5, 32, true) {
				labelX = x + 43
			}
		} else if p.mode == 1 && b.id >= affItem && b.id < affItem+affinityGiftPageSize {
			items := g.affinityGiftItems()
			i := p.page*affinityGiftPageSize + b.id - affItem
			if i < len(items) {
				g.farmIcon(dst, items[i], x+24, y+h/2)
				labelX = x + 49
			}
		}
		u.fitLabel(dst, labelX, y+(h-22)/2, x+w-labelX-9, b.label, 19, fg)
	}
	msg := p.message
	if msg == "" {
		switch p.mode {
		case 1:
			msg = "Chọn một món để xem trước; túi chưa thay đổi."
		case 2:
			msg = "Mẩu chuyện đã đọc, có thể mở lại bất cứ lúc nào."
		case 3:
			msg = "Xác nhận mới lấy 1 món; hủy xem trước không mất đồ."
		}
	}
	if msg == "" && p.mode == 0 {
		switch {
		case !v.Met:
			msg = "Làm quen với cư dân thật bằng E / X."
		case !v.Nearby:
			msg = "Đi đến gần đúng cư dân để tặng quà."
		case v.GiftToday:
			msg = "Hôm nay đã tặng; sau 06:00 có thể tặng tiếp."
		case v.Score >= 100:
			msg = "Thiện cảm tối đa. Không cần tặng thêm."
		case len(g.affinityGiftItems()) == 0:
			msg = "Túi chưa có món quà phù hợp."
		default:
			msg = "Trò chuyện mỗi ngày · quà chỉ mất khi xác nhận."
		}
	}
	fill(dst, 144, marketReceiptY, 992, marketReceiptH, invGreen)
	if p.flash > 0 && !u.reduced {
		border(dst, 144, marketReceiptY, 992, marketReceiptH, 2, maize)
	}
	u.fitLabel(dst, 156, 594, 968, msg, 18, white)
	u.fitLabel(dst, 144, marketHelpY, 992, marketHelpText, marketHelpSize, farmMuted)
}
