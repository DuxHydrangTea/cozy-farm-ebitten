package desktop

import (
	"errors"
	"fmt"
	"os"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/save"
	"github.com/hajimehoshi/ebiten/v2"
)

type profileAnimal struct {
	housed, hungry, fed, ready, open, capacity, unlock int
}

type profileSummary struct {
	day, season, seasonDay, level, planted, ripe, free, capacity, locked int
	housed, hungry, animalCapacity, animalOpen, distinct, full           int
	species                                                              [farm.Bee + 1]profileAnimal
}

// summarizeProfile mirrors the read-only R25 farm_profile_summary. The nominal
// pen capacities and the real shared cap are intentionally different numbers.
func summarizeProfile(s farm.State) (p profileSummary) {
	p.day, p.season, p.seasonDay, p.level = s.Day, farm.Season(s.Day), (max(1, s.Day)-1)%7+1, s.Level
	p.capacity = farm.PlotCapacity(s.Level)
	p.locked = len(s.Plots) - p.capacity
	for _, plot := range s.Plots[:p.capacity] {
		if plot.Crop == farm.CropNone {
			continue
		}
		p.planted++
		if plot.Growth >= 1 {
			p.ripe++
		}
	}
	p.free = p.capacity - p.planted
	for n := farm.Chicken; n <= farm.Bee; n++ {
		pen := &p.species[n]
		pen.unlock = n - farm.Chicken
		if s.Level >= pen.unlock {
			pen.capacity = farm.BeastCapacity(s.Level)
			p.animalCapacity += pen.capacity
		}
	}
	for _, a := range s.Animals {
		if a.Kind < farm.Chicken || a.Kind > farm.Bee {
			continue
		}
		pen := &p.species[a.Kind]
		pen.housed++
		p.housed++
		switch {
		case a.Progress >= 1:
			pen.ready++
		case a.Feed > 0 || a.Progress > .999:
			pen.fed++
		default:
			pen.hungry++
			p.hungry++
		}
	}
	p.animalCapacity = min(p.animalCapacity, len(s.Animals))
	p.animalOpen = max(0, p.animalCapacity-p.housed)
	for n := farm.Chicken; n <= farm.Bee; n++ {
		pen := &p.species[n]
		pen.open = min(p.animalOpen, max(0, pen.capacity-pen.housed))
	}
	for _, quantity := range s.Inv[1:] {
		if quantity > 0 {
			p.distinct++
		}
		if quantity >= farm.InventoryLimit {
			p.full++
		}
	}
	return
}

type profileAction int

const (
	profileNoAction profileAction = iota
	profileClose
	profileHealth
	profileBrowse
	profileReturn
	profileOpen
	profileCreate
	profileCancel
	profileCommit
	profileEdit
	profileRowBase     = 20
	profileHitBase     = 300
	profileRowsVisible = 6
)

type profileView struct {
	origin                                                      panel
	focus                                                       profileAction
	id, typed, pending, message                                 string
	rows                                                        []save.FarmProfile
	row, top                                                    int
	picker, review, create, released, painted, typing, badEntry bool
}

func (g *Game) profileOpen() {
	if g.opt.StartHealth || g.menu == profilePanel {
		return
	}
	id := g.opt.ProfileID
	if !save.ValidFarmID(id) {
		id = save.DefaultFarmID
	}
	g.profile = profileView{origin: g.menu, id: id, focus: profileClose}
	g.enter(profilePanel)
}

func (g *Game) profileClear() {
	v := &g.profile
	v.painted, v.review, v.create, v.released = false, false, false, false
	v.pending = ""
	if v.focus == profileCancel || v.focus == profileCommit {
		v.focus = profileReturn
	}
	if g.pressedButton > profileHitBase && g.pressedButton < profileHitBase+profileRowBase+profileRowsVisible {
		g.pressedButton = 0
	}
}

func (g *Game) profileManage() bool {
	return !g.opt.Demo && !g.opt.Smoke && !g.opt.StartHealth && g.opt.ListFarms != nil && g.opt.SelectFarm != nil
}

func (g *Game) profileError(e error, create bool) string {
	switch {
	case errors.Is(e, save.ErrFarmDirty):
		return g.tr("Unsaved changes. Save this farm before switching.", "Có thay đổi chưa lưu. Hãy lưu nông trại này trước khi đổi.")
	case errors.Is(e, save.ErrFarmStale), errors.Is(e, save.ErrReviewStale):
		return g.tr("This farm changed on disk. Reload before switching.", "Bản lưu đã đổi trên đĩa. Hãy nạp lại trước khi đổi.")
	case errors.Is(e, save.ErrBusy):
		return g.tr("Another session is writing. Try again later.", "Phiên khác đang ghi. Hãy thử lại sau.")
	case errors.Is(e, os.ErrNotExist):
		return g.tr("That farm does not exist. Use Create for a new name.", "Chưa có nông trại này. Dùng nút Tạo để đặt tên mới.")
	case create && errors.Is(e, os.ErrExist):
		return g.tr("That name is already in use. Nothing was replaced.", "Tên đã được dùng. Không tệp nào bị ghi đè.")
	default:
		return g.tr("The farm could not be opened safely. Your current farm is unchanged.", "Không thể mở an toàn. Nông trại hiện tại không thay đổi.")
	}
}

func (g *Game) profileBack() {
	v := &g.profile
	if v.review {
		g.profileClear()
		return
	}
	if v.picker {
		g.profileClear()
		v.picker, v.typing = false, false
		v.focus = profileBrowse
		v.message = ""
		return
	}
	g.profileClear()
	back := v.origin
	if back != paused {
		back = playing
	}
	g.enter(back)
	g.requireNeutral = true
}

func (g *Game) profileShows() []profileAction {
	switch {
	case g.profile.review:
		return []profileAction{profileCancel, profileCommit}
	case g.profile.picker:
		return []profileAction{profileReturn, profileOpen, profileCreate}
	default:
		return []profileAction{profileClose, profileHealth, profileBrowse}
	}
}

func (g *Game) profileSetRow(row int) {
	v := &g.profile
	if len(v.rows) == 0 {
		return
	}
	v.row = (row + len(v.rows)) % len(v.rows)
	v.top = min(v.row, max(v.top, v.row-profileRowsVisible+1))
	v.typing, v.badEntry = false, false
	v.typed = ""
	v.focus = profileOpen
	v.message = ""
}

func (g *Game) profileSubmit(a profileAction) {
	v := &g.profile
	if !v.painted {
		return
	}
	switch a {
	case profileClose, profileReturn, profileCancel:
		g.profileBack()
	case profileHealth:
		g.profileClear()
		g.healthOpen()
	case profileBrowse:
		if !g.profileManage() {
			return
		}
		rows, e := g.opt.ListFarms()
		if e != nil {
			v.message = g.profileError(e, false)
			return
		}
		v.rows = rows
		v.picker, v.painted, v.typing, v.badEntry = true, false, false, false
		v.focus = profileReturn
		v.message, v.typed = "", ""
		v.row, v.top = 0, 0
		for n, row := range rows {
			if row.ID == v.id {
				g.profileSetRow(n)
				v.focus = profileReturn
				break
			}
		}
	case profileOpen, profileCreate:
		if !g.profileManage() {
			return
		}
		var id string
		if v.typing {
			id = v.typed
		} else if a == profileOpen && v.row >= 0 && v.row < len(v.rows) {
			id = v.rows[v.row].ID
		}
		if !save.ValidFarmID(id) || v.typing && v.badEntry || a == profileCreate && (id == save.DefaultFarmID || !v.typing) {
			v.message = g.tr("Enter 1–24 lowercase letters, numbers or hyphens. No spaces.", "Nhập 1–24 chữ thường, số hoặc dấu gạch nối. Không dùng khoảng trắng.")
			return
		}
		if id == v.id {
			v.message = g.tr("This farm is already active.", "Đây là nông trại đang chơi.")
			return
		}
		v.pending = id
		v.create = a == profileCreate
		v.review, v.released, v.painted = true, false, false
		v.focus = profileCancel
		v.message = ""
	case profileCommit:
		if !v.review || !v.released || !g.profileManage() {
			return
		}
		id, create := v.pending, v.create
		g.profileClear()
		st, e := g.opt.SelectFarm(id, create, g.state)
		if e != nil {
			v.message = g.profileError(e, create)
			return
		}
		g.opt.ProfileID = id
		g.replaceProgress(st)
		// Any previous farm-local save review must not survive a profile change.
		g.health = healthView{}
		v.id = id
		v.picker, v.typing, v.badEntry = false, false, false
		v.rows, v.typed = nil, ""
		v.focus = profileClose
		v.message = g.tr("Farm opened. No progress was saved during the switch.", "Đã mở nông trại. Không lưu tiến trình trong lúc đổi.")
		g.requireNeutral = true
	}
}

func profileFrame(w int) box { return box{(w - 752) / 2, 65, 752, 470} }
func profileButtonAt(p box, n, count int) box {
	span := (p.w - 50) / count
	return box{p.x + 25 + n*span, p.y + 391, span - 8, 35}
}
func profileRowAt(p box, n int) box { return box{p.x + 25, p.y + 105 + 35*n, 316, 31} }
func profileFieldAt(p box) box      { return box{p.x + 365, p.y + 132, 360, 37} }

func (g *Game) profileHit(x, y int) profileAction {
	v := &g.profile
	p := profileFrame(g.w)
	for n, a := range g.profileShows() {
		if profileButtonAt(p, n, len(g.profileShows())).contains(x, y) {
			return a
		}
	}
	if v.picker && !v.review {
		if profileFieldAt(p).contains(x, y) {
			return profileEdit
		}
		for n := 0; n < profileRowsVisible && v.top+n < len(v.rows); n++ {
			if profileRowAt(p, n).contains(x, y) {
				return profileRowBase + profileAction(n)
			}
		}
	}
	return profileNoAction
}

func (g *Game) profileInput(i input) error {
	v := &g.profile
	if i.back || i.pause || i.openProfile {
		g.profileBack()
		return nil
	}
	if i.openHealth && !v.picker && v.painted && !i.click && !i.release && !i.mouseHold {
		g.profileSubmit(profileHealth)
		return nil
	}
	confirm := i.ok || i.interact
	move := i.nav || i.up || i.down || i.roll != 0 || i.planPrev || i.planNext
	held := confirm || i.confirm || i.padHeld || i.click || i.release || i.mouseHold
	if v.review && !held && !move && i.profileText == "" && !i.erase {
		v.released = true
	}
	if (i.click && i.release) || ((i.click || i.release || i.mouseHold) && (confirm || move || i.profileText != "" || i.erase)) {
		g.profileClear()
		return nil
	}
	if i.click || i.release {
		if !v.painted {
			g.pressedButton = 0
			return nil
		}
		a := g.profileHit(i.mx, i.my)
		h := 0
		if a != 0 {
			h = profileHitBase + int(a)
		}
		if g.clickButton(i, h) {
			switch {
			case a >= profileRowBase:
				g.profileSetRow(v.top + int(a-profileRowBase))
			case a == profileEdit:
				v.typing = true
				v.focus = profileOpen
			default:
				v.focus = a
				g.profileSubmit(a)
			}
		}
		return nil
	}
	if i.mouseHold {
		return nil
	}
	if v.picker && !v.review && (i.profileText != "" || i.erase) {
		v.typing = true
		v.focus = profileOpen
		v.message = ""
		if i.erase {
			if v.badEntry {
				v.badEntry = false
			} else if v.typed != "" {
				v.typed = v.typed[:len(v.typed)-1]
			}
		}
		if i.profileText != "" {
			next := v.typed + i.profileText
			if !validProfileEntry(next) {
				v.badEntry = true
				v.message = g.tr("Use lowercase a–z, 0–9 or hyphens only (24 characters).", "Chỉ dùng a–z viết thường, 0–9 hoặc dấu gạch nối (24 ký tự).")
			} else if !v.badEntry {
				v.typed = next
			}
		}
		return nil
	}
	if move {
		if i.up && i.down || i.planPrev && i.planNext {
			return nil
		}
		dir := 1
		if i.up || i.roll > 0 || i.planPrev {
			dir = -1
		}
		if v.picker && !v.review && (i.up || i.down || i.roll != 0) {
			g.profileSetRow(v.row + dir)
		} else {
			choices := g.profileShows()
			at := 0
			for n, a := range choices {
				if a == v.focus {
					at = n
					break
				}
			}
			v.focus = choices[(at+dir+len(choices))%len(choices)]
			// Pointer press cannot transfer into a changed row/menu.
			g.pressedButton = 0
		}
		return nil
	}
	if confirm {
		g.profileSubmit(v.focus)
	}
	return nil
}

// At most 24 ASCII bytes; don't silently rewrite invalid pasted input.
func validProfileEntry(s string) bool {
	if len(s) > save.MaxFarmID {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

func (g *Game) profileName(id string) string {
	if id == save.DefaultFarmID {
		return g.tr("Main farm", "Nông trại chính")
	}
	return id
}

func (g *Game) profileButtonTitle(a profileAction) string {
	switch a {
	case profileClose:
		return g.tr("Close", "Đóng")
	case profileHealth:
		return g.tr("Save health", "Tình trạng bản lưu")
	case profileBrowse:
		return g.tr("Choose a farm", "Chọn nông trại")
	case profileReturn:
		return g.tr("Back to profile", "Về hồ sơ")
	case profileOpen:
		return g.tr("Review switch", "Xem trước khi đổi")
	case profileCreate:
		return g.tr("Review create", "Xem trước khi tạo")
	case profileCancel:
		return g.tr("Cancel", "Hủy")
	case profileCommit:
		if g.profile.create {
			return g.tr("Create and open", "Tạo và mở")
		}
		return g.tr("Switch farm", "Đổi nông trại")
	}
	return ""
}

type profilePaint struct{ paper, tile, text, accent, disabled rgb }

func profilePalette(high bool) profilePaint {
	p := profilePaint{paper: dark, tile: deep, text: cream, accent: gold, disabled: rgb{161, 171, 157, 255}}
	if high {
		p.paper, p.tile, p.text, p.accent = rgb{17, 25, 23, 255}, rgb{26, 41, 32, 255}, white, maize
	}
	return p
}
func (g *Game) profileOverview(s *ebiten.Image, p box) {
	c := profilePalette(g.highContrast)
	q := summarizeProfile(g.state)
	x, y := float64(p.x+25), float64(p.y+91)
	lines := []string{
		fmt.Sprintf(g.tr("Day %d · %s %d/7 · Farm level %d", "Ngày %d · %s %d/7 · Cấp nông trại %d"), q.day, g.planSeason(q.season), q.seasonDay, q.level),
		fmt.Sprintf(g.tr("Plots: %d planted, %d ripe, %d open of %d · %d locked", "Ruộng: %d đã gieo, %d chín, %d trống trong %d · %d chưa mở"), q.planted, q.ripe, q.free, q.capacity, q.locked),
		fmt.Sprintf(g.tr("Pens: %d/%d animals, %d hungry · %d spaces", "Chuồng: %d/%d con, %d đói · Còn %d chỗ"), q.housed, q.animalCapacity, q.hungry, q.animalOpen),
		fmt.Sprintf(g.tr("Bag: %d item types · %d full stacks", "Túi: %d loại · %d loại đã đầy"), q.distinct, q.full),
	}
	for n, line := range lines {
		g.fitLabel(s, x, y+float64(n*26), 700, line, 17, c.text)
	}
	ens := [6]string{"", "Chicken", "Duck", "Cow", "Sheep", "Bee"}
	vis := [6]string{"", "Gà", "Vịt", "Bò", "Cừu", "Ong"}
	for n := farm.Chicken; n <= farm.Bee; n++ {
		pen := q.species[n]
		xx, yy := x+float64((n-1)%2*358), y+113+float64((n-1)/2*47)
		fill(s, xx, yy, 344, 41, c.tile)
		name := g.tr(ens[n], vis[n])
		detail := fmt.Sprintf(g.tr("Locked · Level %d", "Chưa mở · Cấp %d"), pen.unlock)
		if pen.capacity > 0 {
			name = fmt.Sprintf("%s · %d/%d", name, pen.housed, pen.capacity)
			detail = fmt.Sprintf(g.tr("Hungry %d · Fed %d · Ready %d · Open %d", "Đói %d · Đã ăn %d · Sẵn %d · Trống %d"), pen.hungry, pen.fed, pen.ready, pen.open)
		}
		g.fitLabel(s, xx+8, yy+2, 325, name, 15, c.text)
		g.fitLabel(s, xx+8, yy+22, 325, detail, 13, c.text)
	}
	copy := g.tr("Each Go farm has separate progress and backups.", "Mỗi nông trại Go có bản lưu và bản dự phòng riêng.")
	if g.opt.Demo || g.opt.Smoke {
		copy = g.tr("Demo never opens or creates any saves.", "Chơi thử không mở hay tạo bản lưu.")
	}
	g.fitLabel(s, x, y+263, 700, copy, 15, c.accent)
}

func (g *Game) profilePickerDraw(s *ebiten.Image, p box) {
	v := &g.profile
	c := profilePalette(g.highContrast)
	if v.review {
		title := g.tr("Switch to this Go farm?", "Đổi sang nông trại Go này?")
		explain := g.tr("The selected progress is loaded only after confirmation.", "Chỉ nạp tiến trình đã chọn sau khi xác nhận.")
		if v.create {
			title = g.tr("Create a new Go farm?", "Tạo nông trại Go mới?")
			explain = g.tr("A fresh farm starts separately. No existing farm is overwritten.", "Nông trại mới bắt đầu riêng. Không ghi đè hồ sơ đã có.")
		}
		g.fitLabel(s, float64(p.x+25), float64(p.y+114), 700, title, 23, c.text)
		g.fitLabel(s, float64(p.x+25), float64(p.y+159), 700, g.profileName(v.pending), 23, c.accent)
		g.fitLabel(s, float64(p.x+25), float64(p.y+211), 700, explain, 16, c.text)
		g.fitLabel(s, float64(p.x+25), float64(p.y+243), 700, g.tr("Switching never saves your current farm automatically.", "Đổi nông trại không tự lưu tiến trình hiện tại."), 16, c.text)
		g.fitLabel(s, float64(p.x+25), float64(p.y+275), 700, g.tr("Session notes and kept field plans reset when you switch.", "Nhật ký phiên chơi và kế hoạch ruộng sẽ đặt lại khi đổi."), 15, c.text)
		return
	}
	g.fitLabel(s, float64(p.x+25), float64(p.y+78), 315, g.tr("Saved profiles", "Hồ sơ hiện có"), 17, c.accent)
	for n := 0; n < profileRowsVisible && v.top+n < len(v.rows); n++ {
		b := profileRowAt(p, n)
		id := v.rows[v.top+n].ID
		ink := c.text
		if !v.typing && v.row == v.top+n {
			ink = c.accent
		}
		fill(s, float64(b.x), float64(b.y), float64(b.w), float64(b.h), c.tile)
		if !v.typing && v.row == v.top+n {
			fill(s, float64(b.x), float64(b.y), 3, float64(b.h), c.accent)
		}
		profileBorder(s, b, ink)
		title := g.profileName(id)
		if id == v.id {
			title += g.tr(" · Active", " · Đang chơi")
		}
		g.fitLabel(s, float64(b.x+8), float64(b.y+6), float64(b.w-16), title, 15, ink)
	}
	if len(v.rows) > profileRowsVisible {
		g.fitLabel(s, float64(p.x+25), float64(p.y+316), 315, fmt.Sprintf("%d / %d", v.row+1, len(v.rows)), 14, c.accent)
	}
	x := float64(p.x + 365)
	g.fitLabel(s, x, float64(p.y+105), 360, g.tr("Or type an exact name", "Hoặc nhập đúng tên"), 17, c.accent)
	b := profileFieldAt(p)
	profileBorder(s, b, c.accent)
	t := v.typed
	if t == "" {
		t = g.tr("e.g. orchard-2", "ví dụ: vuon-2")
	}
	g.fitLabel(s, x+9, float64(b.y+9), 342, t, 17, c.text)
	g.fitLabel(s, x, float64(p.y+184), 360, g.tr("1–24 lowercase letters, digits or hyphens.", "1–24 chữ thường, số hoặc dấu gạch nối."), 14, c.text)
	g.fitLabel(s, x, float64(p.y+215), 360, g.tr("Switch opens an existing farm.", "Đổi để mở một nông trại đã có."), 15, c.text)
	g.fitLabel(s, x, float64(p.y+244), 360, g.tr("Create reserves a new name; nothing is copied.", "Tạo tên mới; không sao chép dữ liệu."), 15, c.text)
	g.fitLabel(s, x, float64(p.y+277), 360, g.tr("Save current farm before switching.", "Hãy lưu nông trại hiện tại trước khi đổi."), 15, c.accent)
}

func profileBorder(s *ebiten.Image, b box, ink rgb) {
	border(s, float64(b.x), float64(b.y), float64(b.w), float64(b.h), 1, ink)
}

func (g *Game) profileDraw(s *ebiten.Image) {
	v := &g.profile
	c := profilePalette(g.highContrast)
	p := profileFrame(g.w)
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{22, 30, 23, 172})
	fill(s, float64(p.x), float64(p.y), float64(p.w), float64(p.h), c.paper)
	profileBorder(s, p, c.accent)
	title := g.tr("Farm profile", "Hồ sơ nông trại")
	if v.picker {
		title = g.tr("Choose a Go farm", "Chọn nông trại Go")
	}
	g.fitLabel(s, float64(p.x+25), float64(p.y+17), 700, title, 27, c.text)
	id := g.profileName(v.id)
	if g.opt.Demo || g.opt.Smoke {
		id = g.tr("Demo farm · no progress files", "Nông trại chơi thử · không có bản lưu")
	}
	g.fitLabel(s, float64(p.x+25), float64(p.y+54), 700, id, 17, c.accent)
	if v.picker {
		g.profilePickerDraw(s, p)
	} else {
		g.profileOverview(s, p)
	}
	if v.message != "" {
		g.fitLabel(s, float64(p.x+25), float64(p.y+366), 700, v.message, 15, c.accent)
	}
	buttons := g.profileShows()
	for n, a := range buttons {
		b := profileButtonAt(p, n, len(buttons))
		ink := c.text
		if a == v.focus {
			ink = c.accent
		}
		if a == profileBrowse && !g.profileManage() || a == profileCommit && !v.released {
			ink = c.disabled
		}
		profileBorder(s, b, ink)
		if a == v.focus {
			fill(s, float64(b.x), float64(b.y), 3, float64(b.h), ink)
		}
		g.fitLabel(s, float64(b.x+13), float64(b.y+7), float64(b.w-26), g.profileButtonTitle(a), 17, ink)
	}
	hint := g.tr("Tab: buttons · Enter: choose · Esc: back", "Tab: chọn nút · Enter: xác nhận · Esc: quay lại")
	if v.picker && !v.review {
		hint = g.tr("↑↓: rows · Tab: buttons · Enter: choose · Esc: back", "↑↓: chọn dòng · Tab: chọn nút · Enter: xác nhận · Esc: quay lại")
	}
	if g.activePad {
		hint = g.tr("D-pad: move · A: choose · B: back · RB: save health", "D-pad: di chuyển · A: xác nhận · B: quay lại · RB: kiểm tra bản lưu")
		if v.picker {
			hint = g.tr("D-pad: rows/buttons · A: choose · B: back", "D-pad: chọn dòng/nút · A: xác nhận · B: quay lại")
		}
	}
	g.fitLabel(s, float64(p.x+25), float64(p.y+440), 700, hint, 14, c.text)
	v.painted = true
}

func (g *Game) setupProfileSmoke(scene string) error {
	if scene != "profile" && scene != "profile-picker" {
		return fmt.Errorf("unknown profile scene")
	}
	g.state.Level, g.state.Day = 2, 17
	g.state.Inv[farm.Berry], g.state.Inv[farm.Melon] = 7, 5
	for n := range 7 {
		g.state.Plots[n] = farm.Plot{Crop: 1 + n%4, Growth: min(1, .22+.13*float64(n)), Fertilized: n%2 == 0}
	}
	g.state.AddAnimal(farm.Chicken)
	g.state.AddAnimal(farm.Duck)
	g.profileOpen()
	if scene == "profile-picker" {
		v := &g.profile
		v.picker = true
		v.rows = []save.FarmProfile{{ID: save.DefaultFarmID}, {ID: "orchard"}, {ID: "willow"}}
		g.profileSetRow(1)
	}
	return nil
}
