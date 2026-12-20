package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/practice"
	"cozyfarm.local/golang/internal/save"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/trade"
	"github.com/hajimehoshi/ebiten/v2"
)

type practiceBookmark struct {
	farm    farm.State
	opt     Options
	prefs   save.Preferences
	prefsUI prefsView
	plan    plannerView
	bag     bagView
	nav     navView
	journal journalView
	notice  string
	ttl     int
}

type practiceView struct {
	active, preview, painted, settings, freePlayed bool
	selected                                       practice.Lesson
	progress                                       practice.Progress
	bookmark                                       *practiceBookmark
}

const (
	academyOffer = 200 + iota
	academyBack
	academyResume
	academySettings
	academyStart
	academyFreePlay
	academyRow
)

func (g *Game) practiceAllowed() bool {
	return g.opt.Demo && !g.opt.StartHealth
}

func (g *Game) practiceRunning() bool { return g.practice.active && g.practiceAllowed() }

func (g *Game) practiceClear() {
	g.practice.painted = false
	if g.pressedButton >= academyOffer && g.pressedButton < academyRow+int(practice.LessonCount) {
		g.pressedButton = 0
	}
}

func (g *Game) practiceOpen() {
	if !g.practiceAllowed() || g.menu != playing {
		return
	}
	v := &g.practice
	g.practiceClear()
	if v.active {
		v.selected = v.progress.Lesson
	}
	v.preview = false
	g.enter(practicePanel)
}

func (g *Game) practiceClose() {
	v := &g.practice
	g.practiceClear()
	v.preview = false
	if !v.active {
		v.freePlayed = true
	}
	g.enter(playing)
}

func (g *Game) practiceStart(l practice.Lesson) {
	if !g.practiceAllowed() || g.menu != practicePanel {
		return
	}
	s, ok := practice.Fresh(l)
	if !ok {
		return
	}
	v := &g.practice
	if v.bookmark == nil {
		v.bookmark = &practiceBookmark{farm: g.state, opt: g.opt, prefs: g.prefsNow(), prefsUI: g.prefsUI,
			plan: g.planning, bag: g.bag, nav: g.navView, journal: g.journal, notice: g.notice, ttl: g.ttl}
	}
	// Disable ambient authority at the session boundary in addition to
	// Demo guards in the normal save, settings, recover and Studio surfaces.
	g.opt.Save, g.opt.Load, g.opt.SavePrefs, g.opt.SavePhoto = nil, nil, nil, nil
	g.opt.InspectHealth, g.opt.RestoreBackup, g.opt.Initial, g.opt.InitialPrefs = nil, nil, nil, nil
	g.opt.StartPractice = false
	g.opt.PrefsProtected = true
	g.prefsUI = prefsView{}
	g.replaceProgress(s)
	g.state.BarCustom, g.state.BarLayout, g.state.ToolPin = false, [9]int{}, 0
	g.enter(playing)
	g.requireNeutral = true
	v.active, v.preview, v.painted = true, false, false
	v.selected = l
	v.progress = practice.Progress{Lesson: l}
	g.notice, g.ttl = "", 0
}

func (g *Game) practiceReturn() {
	v := &g.practice
	if !v.active || v.bookmark == nil {
		g.practiceClose()
		return
	}
	b := v.bookmark
	g.opt = b.opt
	g.replaceProgress(b.farm)
	g.state = b.farm
	g.setPrefs(b.prefs, true)
	g.prefsUI, g.planning, g.bag, g.navView = b.prefsUI, b.plan, b.bag, b.nav
	g.journalRestore(b.journal)
	g.planClear()
	g.bagClear()
	g.navCancelPointer()
	g.notice, g.ttl = b.notice, b.ttl
	*v = practiceView{freePlayed: true, selected: v.selected}
	g.enter(playing)
	g.requireNeutral = true
}

func (g *Game) practiceObserve(before farm.State, previous panel) {
	if !g.practiceRunning() {
		return
	}
	old := g.practice.progress
	e := practice.Event{
		OpenedMarket: previous != merchant && g.menu == merchant && g.market.counter == trade.Market,
		OpenedBed:    previous != sleep && g.menu == sleep,
		OpenedMira:   previous != neighbor && g.menu == neighbor && g.neighborIndex == town.Mira,
		ClosedMira:   previous == neighbor && g.menu != neighbor && g.neighborIndex == town.Mira,
	}
	g.practice.progress.Observe(before, g.state, e)
	next := g.practice.progress
	if !old.Done() && next.Done() {
		g.note(g.tr("Lesson complete. This Demo is never saved.", "Đã xong bài. Demo này không bao giờ được lưu."))
	}
	if !old.Delivered && next.Delivered {
		g.note(g.tr("Sample delivered. Demo coins only.", "Đã giao đơn mẫu. Chỉ nhận xu Demo."))
	}
}

func academyBounds(w int) box  { return box{(w - 752) / 2, 68, 752, 469} }
func academyBackBox(w int) box { p := academyBounds(w); return box{p.x + 643, p.y + 20, 84, 31} }
func academyChip(w int) box    { return box{w/2 - 88, 55, 176, 30} }
func academyPrompt(w int) box  { return box{w/2 - 276, 92, 552, 63} }
func academyRows(w int, l practice.Lesson) box {
	p := academyBounds(w)
	return box{p.x + 23, p.y + 98 + int(l)*49, 706, 42}
}
func academyButton(w, n, all int) box {
	p := academyBounds(w)
	unit := 706 / all
	return box{p.x + 23 + n*unit, p.y + 396, unit - 8, 37}
}
func (g *Game) academyCommands() []int {
	v := &g.practice
	cmd := []int{academyResume, academySettings}
	if v.preview {
		cmd = append(cmd, academyStart)
	}
	if v.active {
		cmd = append(cmd, academyFreePlay)
	}
	return cmd
}
func (g *Game) academyHit(x, y int) int {
	if academyBackBox(g.w).contains(x, y) {
		return academyBack
	}
	for l := practice.Lesson(0); l < practice.LessonCount; l++ {
		if academyRows(g.w, l).contains(x, y) {
			return academyRow + int(l)
		}
	}
	list := g.academyCommands()
	for n, c := range list {
		if academyButton(g.w, n, len(list)).contains(x, y) {
			return c
		}
	}
	return 0
}

func (g *Game) practiceBack() {
	if g.practice.preview {
		g.practice.preview = false
		g.practiceClear()
	} else {
		g.practiceClose()
	}
}
func (g *Game) practiceSettings() {
	g.practiceClear()
	g.practice.settings = true
	g.menu = playing // normal preferences opens, the Academy owns its return
	g.openPrefs()
}
func (g *Game) practiceInput(i input) error {
	v := &g.practice
	if i.back || i.pause || i.openPractice {
		g.practiceBack()
		return nil
	}
	if i.openPrefs {
		g.practiceSettings()
		return nil
	}
	browse := i.up || i.down || i.roll != 0
	if (i.click && i.release) || ((i.click || i.release || i.mouseHold) && (i.ok || browse)) {
		g.practiceClear()
		return nil
	}
	if i.click || i.release {
		h := g.academyHit(i.mx, i.my)
		if !g.clickButton(i, h) {
			return nil
		}
		switch {
		case h >= academyRow:
			v.selected = practice.Lesson(h - academyRow)
			v.preview = true
			g.practiceClear()
		case h == academyBack:
			g.practiceBack()
		case h == academyResume:
			g.practiceClose()
		case h == academySettings:
			g.practiceSettings()
		case h == academyFreePlay:
			if v.painted {
				g.practiceReturn()
			}
		case h == academyStart:
			if v.preview && v.painted {
				g.practiceStart(v.selected)
			}
		}
		return nil
	}
	if i.mouseHold {
		return nil
	}
	if browse {
		if i.up != i.down || i.roll != 0 {
			step := 1
			if i.up && !i.down || i.roll < 0 {
				step = -1
			}
			n := int(practice.LessonCount)
			v.selected = practice.Lesson((int(v.selected) + step + n) % n)
			v.preview = false
		}
		g.practiceClear()
		return nil
	}
	if i.ok {
		if v.preview && v.painted {
			g.practiceStart(v.selected)
		} else if !v.preview {
			v.preview = true
			g.practiceClear()
		}
	}
	return nil
}

// Called before common gameplay, Studio, and persistence shortcuts. Returning
// handled consumes the frame, including any simultaneous world interaction.
func (g *Game) practicePreStep(i input) (bool, error) {
	if !g.practiceAllowed() {
		return false, nil
	}
	if g.menu == practicePanel || g.practice.settings || g.practice.active {
		if i.save || i.load || i.openHealth || i.studio.open {
			g.practiceClear()
			g.note(g.tr("Practice does not access progress or photo files.", "Bài tập không mở tệp tiến trình hay ảnh."))
			return true, nil
		}
	}
	if g.practice.settings {
		if g.menu == preferences {
			if i.lang {
				g.vi = !g.vi
				g.practiceClear()
				return true, nil
			}
			e := g.prefsInput(i)
			if g.menu != preferences {
				g.practice.settings = false
				g.practiceClear()
				g.enter(practicePanel)
			}
			return true, e
		}
		g.practice.settings = false
		g.enter(practicePanel)
		return true, nil
	}
	if g.menu == practicePanel {
		if i.lang {
			g.vi = !g.vi
			g.practiceClear()
			return true, nil
		}
		return true, g.practiceInput(i)
	}
	if g.menu == playing {
		if i.openPractice {
			g.practiceOpen()
			return true, nil
		}
		inside := academyChip(g.w).contains(i.mx, i.my)
		if i.click && inside || i.release && g.pressedButton == academyOffer {
			h := 0
			if inside {
				h = academyOffer
			}
			if g.clickButton(i, h) {
				g.practiceOpen()
			}
			return true, nil
		}
		if g.practice.active && i.click && academyPrompt(g.w).contains(i.mx, i.my) {
			// A click on an instruction cannot harvest behind the overlay.
			return true, nil
		}
	}
	return false, nil
}

func (g *Game) practiceTitle(l practice.Lesson) string {
	switch l {
	case practice.Field:
		return g.tr("Plant and harvest", "Gieo và thu hoạch")
	case practice.Market:
		return g.tr("Sell at the Market", "Bán nông sản ở chợ")
	case practice.Rest:
		return g.tr("Come home after dusk", "Về nhà lúc trời tối")
	case practice.Care:
		return g.tr("Feed and collect", "Cho ăn và thu sản phẩm")
	case practice.Neighbors:
		return g.tr("Meet a neighbor", "Làm quen hàng xóm")
	}
	return ""
}
func (g *Game) practiceDescription(l practice.Lesson) string {
	switch l {
	case practice.Field:
		return g.tr("Use real tools on an empty plot and a nearly ripe wheat crop.", "Dùng dụng cụ thật trên ô trống và ô lúa sắp chín.")
	case practice.Market:
		return g.tr("Sell sample wheat from your bag at the real Market counter.", "Bán lúa mì mẫu trong túi ở quầy thu mua.")
	case practice.Rest:
		return g.tr("Review bedtime and wake up without saving.", "Xem lại trước khi ngủ và thức dậy mà không lưu.")
	case practice.Care:
		return g.tr("Collect a ready egg, then feed a hungry hen with wheat.", "Thu một trứng, rồi cho gà đói ăn lúa mì.")
	case practice.Neighbors:
		return g.tr("Accept Mira's sample order and optionally return to deliver it.", "Nhận đơn mẫu của Mira rồi có thể quay lại giao.")
	}
	return ""
}
func (g *Game) practiceInstruction() (string, string) {
	p := g.practice.progress
	interact := "E"
	if g.activePad {
		interact = "A"
	}
	if p.Done() && p.Lesson != practice.Neighbors {
		return g.tr("Lesson complete", "Đã hoàn thành bài"), g.tr("Press P or open Practice for another lesson or Free Play.", "Nhấn P hoặc mở Bài tập để chọn bài khác hay chơi tự do.")
	}
	switch p.Lesson {
	case practice.Field:
		if !p.Planted {
			return g.tr("Step 1: Plant wheat", "Bước 1: Gieo lúa mì"),
				fmt.Sprintf(g.tr("Press %s at the empty plot, or click it.", "Nhấn %s tại ô đất trống hoặc nhấp ô đó."), interact)
		}
		if g.state.Plots[practice.RipePlot].Growth < 1 {
			return g.tr("Step 2: Wait for the right plot", "Bước 2: Chờ ô bên phải"),
				g.tr("Let the nearly ripe wheat mature, then harvest it.", "Chờ lúa mì chín, rồi thu hoạch.")
		}
		return g.tr("Step 2: Harvest the right plot", "Bước 2: Thu hoạch ô bên phải"),
			fmt.Sprintf(g.tr("Move slightly right and press %s, or click the ripe wheat.", "Đi nhẹ sang phải rồi nhấn %s, hoặc nhấp ô lúa đã chín."), interact)
	case practice.Market:
		if !p.OpenedMarket {
			return g.tr("Step 1: Open the Market", "Bước 1: Mở quầy chợ"),
				fmt.Sprintf(g.tr("Press %s at the Market counter to see your wheat offer.", "Nhấn %s tại quầy chợ để xem giá bán lúa mì."), interact)
		}
		return g.tr("Step 2: Sell sample wheat", "Bước 2: Bán lúa mì mẫu"), g.tr("Review the Wheat sale and use the counter's confirm action.", "Xem giao dịch lúa mì rồi xác nhận ở quầy.")
	case practice.Rest:
		if !p.OpenedBed {
			return g.tr("Step 1: Review bedtime", "Bước 1: Xem lại trước khi ngủ"),
				fmt.Sprintf(g.tr("Press %s at the farmhouse. One wheat plot is still ripe.", "Nhấn %s tại nhà nông. Vẫn còn một ô lúa chín."), interact)
		}
		return g.tr("Step 2: Wake up tomorrow", "Bước 2: Sang ngày mới"),
			g.tr("Confirm Sleep at the farmhouse. Nothing is saved.", "Xác nhận ngủ tại nhà nông. Tiến trình không được lưu.")
	case practice.Care:
		if !p.Collected {
			return g.tr("Step 1: Collect a ready egg", "Bước 1: Thu một trứng"),
				fmt.Sprintf(g.tr("Press %s at the chicken pen.", "Nhấn %s tại chuồng gà."), interact)
		}
		return g.tr("Step 2: Feed a hungry hen", "Bước 2: Cho gà đói ăn"),
			fmt.Sprintf(g.tr("Press %s again. The ration comes from your Demo bag.", "Nhấn %s lần nữa. Lúa mì lấy từ túi Demo."), interact)
	case practice.Neighbors:
		switch {
		case p.Delivered:
			return g.tr("Sample delivered", "Đã giao đơn mẫu"),
				g.tr("Only Demo coins changed. Nothing was saved.", "Chỉ xu Demo thay đổi. Không có gì được lưu.")
		case p.Returned && p.Accepted:
			return g.tr("Lesson complete. Delivery is optional.", "Đã xong bài. Có thể thử giao đơn."),
				g.tr("Talk to Mira again and deliver the wheat already in your bag.", "Gặp lại Mira để giao lúa mì đã có trong túi.")
		case p.Accepted:
			return g.tr("Step 3: Close Mira's board", "Bước 3: Đóng bảng đơn của Mira"),
				g.tr("Accepting doesn't pay. You can return to deliver later.", "Nhận đơn không được trả xu. Bạn có thể quay lại giao sau.")
		case p.Met:
			return g.tr("Step 2: Accept the sample order", "Bước 2: Nhận đơn mẫu"),
				g.tr("Use Accept on the wheat order. No items change yet.", "Chọn Nhận đơn lúa mì. Chưa có vật phẩm nào thay đổi.")
		default:
			return g.tr("Step 1: Meet Mira", "Bước 1: Gặp Mira"),
				fmt.Sprintf(g.tr("Press %s near Mira, or click her to see the real order.", "Nhấn %s gần Mira hoặc nhấp để xem đơn thật."), interact)
		}
	}
	return "", ""
}

func (g *Game) practiceHUD(dst *ebiten.Image) {
	if !g.practiceAllowed() || g.menu != playing {
		return
	}
	b := academyChip(g.w)
	label := g.tr("P: Practice", "P: Bài tập")
	if g.activePad {
		label = g.tr("RB+A: Practice", "RB+A: Bài tập")
	}
	fill(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), deep)
	border(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), 1, gold)
	g.center(dst, float64(b.x+b.w/2), float64(b.y+6), label, 15, cream)
	if !g.practice.active {
		return
	}
	p := academyPrompt(g.w)
	x, y, w, h := float64(p.x), float64(p.y), float64(p.w), float64(p.h)
	fill(dst, x, y, w, h, cream)
	border(dst, x, y, w, h, 2, deep)
	head, body := g.practiceInstruction()
	g.fitLabel(dst, x+13, y+8, w-26, head, 16, deep)
	g.fitLabel(dst, x+13, y+33, w-26, body, 14, wood)
}

func (g *Game) practiceDraw(dst *ebiten.Image) {
	v := &g.practice
	v.painted = true
	b := academyBounds(g.w)
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	fill(dst, 0, 0, float64(g.w), float64(g.h), rgb{30, 39, 30, 155})
	fill(dst, x+5, y+6, w, h, rgb{30, 42, 31, 150})
	fill(dst, x, y, w, h, cream)
	border(dst, x, y, w, h, 3, deep)
	fill(dst, x+18, y+17, 5, 48, gold)
	g.label(dst, x+31, y+16, g.tr("FARM ACADEMY  /  DISPOSABLE DEMO", "HỌC NÔNG TRẠI  /  DEMO KHÔNG LƯU"), 11, wood)
	g.label(dst, x+31, y+34, g.tr("Practice Farm", "Bài tập nông trại"), 24, deep)
	line := g.tr("These lessons never read or write your farm saves.", "Các bài tập không đọc hay ghi bản lưu nông trại.")
	if v.preview {
		line = g.tr("Start opens a separate lesson. Free Play keeps your earlier Demo.", "Bắt đầu mở bài riêng. Chơi tự do giữ lại Demo trước đó.")
		if v.active {
			line = g.tr("Starting over replaces this lesson only, not Free Play.", "Bắt đầu lại chỉ đặt lại bài này, không đổi lượt chơi tự do.")
		}
	} else if v.active {
		line = g.tr("Continue your lesson or return to your earlier Demo farm.", "Tiếp tục bài đang tập hoặc về nông trại Demo lúc trước.")
	}
	g.fitLabel(dst, x+25, y+71, 698, line, 15, wood)
	back := academyBackBox(g.w)
	fill(dst, float64(back.x), float64(back.y), float64(back.w), float64(back.h), trackDark)
	g.center(dst, float64(back.x+back.w/2), float64(back.y+6), g.tr("Back", "Quay lại"), 14, deep)
	for l := practice.Lesson(0); l < practice.LessonCount; l++ {
		r := academyRows(g.w, l)
		rx, ry := float64(r.x), float64(r.y)
		surface, ink := track, deep
		if l == v.selected {
			surface, ink = deep, cream
		}
		fill(dst, rx, ry, float64(r.w), float64(r.h), surface)
		if l == v.selected {
			fill(dst, rx+2, ry+3, 3, float64(r.h-6), gold)
		}
		icon := map[practice.Lesson]int{practice.Field: farm.WheatSeed, practice.Market: farm.Wheat, practice.Care: farm.Egg}[l]
		title := g.practiceTitle(l)
		gap := g.itemImages.Caption(dst, icon, rx+12, ry+7, g.measure(title, 16), 571, g.highContrast)
		g.fitLabel(dst, rx+12+gap, ry+6, 650-gap, title, 16, ink)
		g.fitLabel(dst, rx+12+gap, ry+24, 650-gap, g.practiceDescription(l), 13, ink)
		if l == v.selected {
			g.label(dst, rx+float64(r.w-28), ry+12, "›", 20, ink)
		}
	}
	if v.preview {
		guide := g.tr("Selected lesson: ", "Bài đã chọn: ") + g.practiceTitle(v.selected)
		g.fitLabel(dst, x+24, y+355, 705, guide, 15, deep)
	}
	cmds := g.academyCommands()
	for n, c := range cmds {
		r := academyButton(g.w, n, len(cmds))
		label := g.tr("Free Play", "Chơi tự do")
		switch c {
		case academyResume:
			if v.active {
				label = g.tr("Continue lesson", "Tiếp tục bài")
			}
		case academySettings:
			label = g.tr("Preferences", "Tùy chọn")
		case academyStart:
			label = g.tr("Start lesson", "Bắt đầu")
			if v.active && v.selected == v.progress.Lesson {
				label = g.tr("Restart lesson", "Tập lại")
			}
		}
		surface, ink := trackDark, deep
		if c == academyStart {
			surface, ink = deep, cream
		}
		fill(dst, float64(r.x), float64(r.y), float64(r.w), float64(r.h), surface)
		g.center(dst, float64(r.x+r.w/2), float64(r.y+9), label, 15, ink)
	}
	hint := g.tr("↑ ↓: select · Enter: preview · F4: settings · Esc: back", "↑ ↓: chọn · Enter: xem bài · F4: tùy chọn · Esc: quay lại")
	if g.activePad {
		hint = g.tr("D-pad: select · A: preview · B: back", "D-pad: chọn · A: xem bài · B: quay lại")
	}
	if v.preview {
		hint = g.tr("Enter or click Start to start the selected lesson. Esc: back.", "Nhấn Enter hoặc bấm Bắt đầu để vào bài. Esc: quay lại.")
		if g.activePad {
			hint = g.tr("A: start the selected lesson · B: back", "A: bắt đầu bài đã chọn · B: quay lại")
		}
	}
	g.fitLabel(dst, x+24, y+445, 706, hint, 14, wood)
}

func (g *Game) setupPracticeSmoke(scene string) error {
	if !g.opt.Smoke || !g.practiceAllowed() {
		return fmt.Errorf("practice fixture requires Demo smoke")
	}
	g.practiceOpen()
	switch scene {
	case "practice":
		g.practice.selected = practice.Field
		g.practice.preview = true
	case "practice-field":
		g.practiceStart(practice.Field)
	case "practice-neighbor", "practice-neighbors":
		g.practiceStart(practice.Neighbors)
	default:
		return fmt.Errorf("unknown practice fixture %q", scene)
	}
	return nil
}
