package desktop

import (
	"errors"
	"fmt"

	"cozyfarm.local/golang/internal/save"
	"github.com/hajimehoshi/ebiten/v2"
)

type healthCmd uint8

const (
	healthRefresh healthCmd = iota + 1
	healthReview
	healthConfirm
	healthCancel
	healthLeave
)

const healthHitBase = 150

type healthView struct {
	origin                                        panel
	focus                                         healthCmd
	pair                                          save.BackupReview
	readOK, painted, armed, released, smokeReview bool
	info, archived                                string
}

func (g *Game) healthClear() {
	v := &g.health
	v.painted, v.armed, v.released = false, false, false
	if v.focus == healthConfirm || v.focus == healthCancel {
		v.focus = healthLeave
	}
	if g.pressedButton > healthHitBase && g.pressedButton <= healthHitBase+int(healthLeave) {
		g.pressedButton = 0
	}
}

func (g *Game) healthCanAccess() bool {
	return !g.opt.Smoke && !g.opt.Demo && g.opt.InspectHealth != nil
}
func (g *Game) healthRead() {
	v := &g.health
	v.readOK = false
	v.pair = save.BackupReview{}
	if !g.healthCanAccess() {
		v.info = g.tr("Demo does not read or restore your real progress.", "Demo không đọc hay phục hồi tiến trình thật.")
		return
	}
	pair, err := g.opt.InspectHealth()
	if err != nil {
		v.info = g.healthError(err)
		return
	}
	v.pair, v.readOK = pair, true
}
func (g *Game) healthError(err error) string {
	switch {
	case errors.Is(err, save.ErrReviewStale):
		return g.tr("The save or backup changed. Review again.", "Bản lưu hoặc bản sao đã đổi. Hãy xem lại.")
	case errors.Is(err, save.ErrBusy):
		return g.tr("Another Go session is writing. Try again later.", "Một phiên Go đang ghi. Hãy thử lại sau.")
	case errors.Is(err, save.ErrProtected):
		return g.tr("The Go profile could not be opened safely.", "Không thể mở hồ sơ Go một cách an toàn.")
	default:
		return g.tr("The Go save operation failed.", "Thao tác với bản lưu Go thất bại.")
	}
}

func (g *Game) healthOpen() {
	if g.menu == healthPanel {
		return
	}
	g.health = healthView{origin: g.menu, focus: healthLeave}
	g.enter(healthPanel)
	g.healthRead()
}

func (g *Game) healthBack() error {
	v := &g.health
	if v.armed {
		g.healthClear()
		return nil
	}
	g.healthClear()
	if g.opt.StartHealth {
		return ebiten.Termination
	}
	origin := v.origin
	if origin != paused && origin != profilePanel {
		origin = playing
	}
	g.enter(origin)
	return nil
}

func (g *Game) healthCommands() []healthCmd {
	if g.health.armed {
		return []healthCmd{healthConfirm, healthCancel}
	}
	return []healthCmd{healthRefresh, healthReview, healthLeave}
}

func (g *Game) healthEnabled(cmd healthCmd) bool {
	v := &g.health
	switch cmd {
	case healthRefresh:
		return g.healthCanAccess()
	case healthReview:
		return v.readOK && v.pair.CanRestore() && (g.opt.RestoreBackup != nil || g.opt.Smoke)
	case healthConfirm:
		return v.armed && v.readOK && v.pair.CanRestore()
	case healthCancel, healthLeave:
		return true
	}
	return false
}

func (g *Game) healthApply(cmd healthCmd) error {
	v := &g.health
	if !v.painted || !g.healthEnabled(cmd) {
		return nil
	}
	switch cmd {
	case healthLeave:
		return g.healthBack()
	case healthCancel:
		g.healthClear()
		return nil
	case healthRefresh:
		g.healthClear()
		v.info = ""
		g.healthRead()
		return nil
	case healthReview:
		v.armed, v.released, v.painted = true, false, false
		v.focus = healthCancel
		v.info = ""
		return nil
	case healthConfirm:
		if !v.released || !g.healthCanAccess() || g.opt.RestoreBackup == nil {
			return nil
		}
		pair := v.pair
		g.healthClear() // consume review before invoking the only writing callback
		s, archived, err := g.opt.RestoreBackup(pair)
		if err != nil {
			if errors.Is(err, save.ErrReviewStale) {
				g.healthRead()
			}
			v.info = g.healthError(err)
			return nil
		}
		g.replaceProgress(s)
		g.healthRead()
		v.archived = archived
		if g.opt.StartHealth {
			v.info = g.tr("Backup restored. Quit and reopen with --play.", "Đã phục hồi. Thoát rồi mở lại bằng --play.")
		} else {
			v.info = g.tr("Backup restored to your Go farm.", "Đã phục hồi bản sao vào nông trại Go.")
		}
	}
	return nil
}

func healthBounds(w int) box { return box{(w - 718) / 2, 91, 718, 414} }
func healthActionBox(w, n, count int) box {
	b := healthBounds(w)
	cell := 666 / count
	return box{b.x + 27 + n*cell, b.y + 346, cell - 11, 37}
}
func (g *Game) healthHit(x, y int) int {
	cmds := g.healthCommands()
	for n, c := range cmds {
		if healthActionBox(g.w, n, len(cmds)).contains(x, y) {
			return healthHitBase + int(c)
		}
	}
	return 0
}

func (g *Game) healthInput(i input) error {
	v := &g.health
	if i.back || i.pause {
		return g.healthBack()
	}
	confirm := i.ok || i.interact
	move := i.nav || i.up || i.down || i.roll != 0 || i.planPrev || i.planNext
	held := confirm || i.confirm || i.padHeld || i.click || i.release || i.mouseHold
	if v.armed && !held {
		v.released = true
	}
	if (i.click && i.release) || ((i.click || i.release || i.mouseHold) && (confirm || move)) {
		g.healthClear()
		return nil
	}
	if i.click || i.release {
		h := g.healthHit(i.mx, i.my)
		if g.clickButton(i, h) && h > healthHitBase {
			v.focus = healthCmd(h - healthHitBase)
			return g.healthApply(v.focus)
		}
		return nil
	}
	if i.mouseHold {
		return nil
	}
	if move {
		cmds := g.healthCommands()
		n := 0
		for j, c := range cmds {
			if c == v.focus {
				n = j
				break
			}
		}
		dir := 1
		if i.up || i.planPrev || i.roll < 0 {
			dir = -1
		}
		v.focus = cmds[(n+dir+len(cmds))%len(cmds)]
		v.painted = false
		return nil
	}
	if confirm {
		return g.healthApply(v.focus)
	}
	return nil
}

func (g *Game) healthLabel(c healthCmd) string {
	switch c {
	case healthRefresh:
		return g.tr("Refresh", "Kiểm tra lại")
	case healthReview:
		return g.tr("Review restore", "Xem trước phục hồi")
	case healthConfirm:
		return g.tr("Restore this backup", "Phục hồi bản sao này")
	case healthCancel:
		return g.tr("Cancel", "Hủy")
	case healthLeave:
		if g.opt.StartHealth {
			return g.tr("Quit recovery", "Thoát phục hồi")
		}
		return g.tr("Back", "Quay lại")
	}
	return ""
}

func (g *Game) healthStatus(status save.HealthStatus) string {
	switch status {
	case save.HealthOK:
		return g.tr("Verified Go profile", "Bản lưu Go hợp lệ")
	case save.HealthMissing:
		return g.tr("Not found", "Không có tệp")
	case save.HealthInvalid:
		return g.tr("Damaged Go data", "Dữ liệu Go bị lỗi")
	case save.HealthUnsupported:
		return g.tr("Unsupported format", "Định dạng không hỗ trợ")
	case save.HealthProtected:
		return g.tr("Protected or inaccessible", "Được bảo vệ hoặc không thể mở")
	}
	return g.tr("Unavailable", "Không có thông tin")
}

func (g *Game) healthPaint() {
	v := &g.health
	if g.opt.Smoke && v.smokeReview {
		// Synthetic capture is prepared after initial Layout only; it never
		// asks storage for a review and never has a write callback.
		v.smokeReview = false
		v.armed, v.focus = true, healthCancel
	}
	v.painted = true
}

func (g *Game) healthDraw(s *ebiten.Image) {
	v := &g.health
	g.healthPaint()
	b := healthBounds(g.w)
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{30, 39, 30, 155})
	fill(s, x+5, y+6, w, h, rgb{30, 42, 31, 150})
	fill(s, x, y, w, h, cream)
	border(s, x, y, w, h, 3, deep)
	fill(s, x+19, y+18, 5, 43, gold)
	g.label(s, x+32, y+17, g.tr("GO PROFILE  /  PRIVATE PROGRESS", "HỒ SƠ GO  /  TIẾN TRÌNH RIÊNG"), 11, wood)
	title := g.tr("Save Health", "Tình trạng bản lưu")
	if v.armed {
		title = g.tr("Review backup restore", "Xem lại trước khi phục hồi")
	}
	g.fitLabel(s, x+32, y+36, 650, title, 23, deep)
	caption := g.tr("This reads only Cozy Farm Golang files.", "Chỉ đọc các tệp của Cozy Farm Golang.")
	if g.opt.StartHealth {
		caption = g.tr("This mode cannot start a farm or write normal saves.", "Chế độ này không mở nông trại hay ghi bản lưu thường.")
	}
	g.fitLabel(s, x+25, y+71, 662, caption, 15, wood)

	card := func(ix float64, title string, a save.SaveSummary) {
		cy := y + 106
		fill(s, x+ix, cy, 323, 126, track)
		g.fitLabel(s, x+ix+12, cy+10, 301, title, 15, deep)
		status := g.healthStatus(a.Status)
		if !v.readOK {
			status = g.tr("Not checked", "Chưa kiểm tra")
		}
		g.fitLabel(s, x+ix+12, cy+33, 301, status, 15, wood)
		if v.readOK && a.Status == save.HealthOK {
			j := g.tr("Farm", "Nông trại")
			if a.Area == 1 {
				j = g.tr("Town", "Phố chợ")
			}
			stats := fmt.Sprintf(g.tr("Day %d  ·  Level %d  ·  %d coins", "Ngày %d  ·  Cấp %d  ·  %d xu"), a.Day, a.Level, a.Coins)
			g.fitLabel(s, x+ix+12, cy+57, 301, stats, 15, deep)
			more := fmt.Sprintf(g.tr("%s  ·  %d planted  ·  %d animals", "%s  ·  %d ô đã gieo  ·  %d vật nuôi"), j, a.Plots, a.Animals)
			g.fitLabel(s, x+ix+12, cy+82, 301, more, 14, deep)
		}
	}
	card(26, g.tr("CURRENT GO SAVE", "BẢN LƯU GO HIỆN TẠI"), v.pair.Primary)
	card(368, g.tr("PREVIOUS GO BACKUP", "BẢN SAO GO TRƯỚC ĐÓ"), v.pair.Backup)
	if v.armed {
		g.fitLabel(s, x+26, y+247, 659, g.tr("Restoring replaces your current Go progress. Unsaved play is lost.", "Phục hồi sẽ thay tiến trình Go hiện tại. Phần chơi chưa lưu sẽ mất."), 15, deep)
		g.fitLabel(s, x+26, y+269, 659, g.tr("The backup stays untouched. Existing save bytes are archived.", "Giữ nguyên bản sao. Tệp lưu hiện tại sẽ được giữ riêng."), 15, wood)
	} else if v.readOK && v.pair.Same {
		g.fitLabel(s, x+26, y+247, 659, g.tr("Current and backup are identical; no restore is needed.", "Bản lưu và bản sao trùng nhau; không cần phục hồi."), 15, wood)
	} else if v.readOK && !v.pair.CanRestore() {
		g.fitLabel(s, x+26, y+247, 659, g.tr("No replacement is available from these files.", "Không thể phục hồi từ các tệp này."), 15, wood)
	} else if v.readOK {
		g.fitLabel(s, x+26, y+247, 659, g.tr("Review the backup before replacing the current Go save.", "Xem bản sao trước khi thay bản lưu Go hiện tại."), 15, wood)
	}
	g.fitLabel(s, x+26, y+292, 659, v.info, 14, deep)
	if v.archived != "" {
		line := g.tr("Previous save preserved: ", "Tệp trước đã được giữ: ") + v.archived
		g.fitLabel(s, x+26, y+315, 659, line, 13, wood)
	}
	cmds := g.healthCommands()
	for n, c := range cmds {
		r := healthActionBox(g.w, n, len(cmds))
		rx, ry := float64(r.x), float64(r.y)
		cl, tc := track, deep
		if g.healthEnabled(c) {
			cl = trackDark
		}
		if v.focus == c {
			if g.healthEnabled(c) {
				cl, tc = deep, cream
			}
			border(s, rx, ry, float64(r.w), float64(r.h), 2, gold)
		}
		fill(s, rx+2, ry+2, float64(r.w)-4, float64(r.h)-4, cl)
		g.center(s, rx+float64(r.w)/2, ry+10, g.healthLabel(c), 15, tc)
	}
	hint := g.tr("Arrows: select  ·  Enter: use  ·  Esc: back", "Mũi tên: chọn  ·  Enter: dùng  ·  Esc: quay lại")
	if g.activePad {
		hint = g.tr("D-pad: select  ·  A: use  ·  B: back", "D-pad: chọn  ·  A: dùng  ·  B: quay lại")
	}
	g.fitLabel(s, x+26, y+390, 659, hint, 13, wood)
}

func (g *Game) setupHealthSmoke(scene string) error {
	if !g.opt.Smoke || scene != "health" && scene != "health-review" {
		return fmt.Errorf("save health fixture requires a supported smoke scene")
	}
	a := save.SaveSummary{Status: save.HealthOK, Bytes: 3240, Day: 17, Level: 2, Coins: 844, Area: 1, Plots: 12, Animals: 4}
	b := save.SaveSummary{Status: save.HealthOK, Bytes: 3112, Day: 16, Level: 2, Coins: 713, Plots: 10, Animals: 4}
	g.health = healthView{origin: playing, focus: healthLeave, readOK: true, pair: save.BackupReview{Primary: a, Backup: b}, smokeReview: scene == "health-review"}
	g.enter(healthPanel)
	return nil
}
