package desktop

import (
	"cozyfarm.local/golang/internal/save"
	"errors"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2"
)

type prefsView struct {
	row                int
	from               panel
	snapshot, baseline save.Preferences
	baselineOnDisk     bool
	status             string
}

func (g *Game) prefsNow() save.Preferences {
	return save.Preferences{ReducedMotion: g.reduced, Overview: g.overview, HighContrast: g.highContrast, Diagnostics: g.diagnostics, Vietnamese: g.vi, BarCustom: g.state.BarCustom, BarLayout: g.state.BarLayout}
}
func (g *Game) setPrefs(p save.Preferences, bar bool) {
	g.reduced = p.ReducedMotion
	g.overview = p.Overview
	g.highContrast = p.HighContrast
	g.diagnostics = p.Diagnostics
	g.vi = p.Vietnamese
	if bar {
		g.state.BarCustom = p.BarCustom
		g.state.BarLayout = p.BarLayout
	}
	g.camera = g.fit(true, g.state.Player.X, g.state.Player.Y)
}
func (g *Game) openPrefs() {
	from := g.menu
	if from != playing && from != paused {
		return
	}
	g.prefsUI.row = 0
	g.prefsUI.from = from
	g.prefsUI.snapshot = g.prefsNow()
	g.prefsUI.status = ""
	g.enter(preferences)
}
func (g *Game) closePrefs() {
	p := g.prefsUI.from
	if p != paused {
		p = playing
	}
	g.enter(p)
}
func (g *Game) prefsSaved() bool {
	return g.prefsUI.baselineOnDisk && g.prefsUI.baseline == g.prefsNow()
}
func (g *Game) prefsStatus() string {
	if g.prefsUI.status != "" {
		return g.prefsUI.status
	}
	if g.opt.Demo {
		return g.tr("Demo: changes last for this session only.", "Demo: thay đổi chỉ có hiệu lực trong phiên này.")
	}
	if g.opt.PrefsProtected {
		return g.tr("Settings file protected. Session changes are still available.", "Tệp cài đặt được bảo vệ. Vẫn có thể chỉnh trong phiên.")
	}
	if g.prefsSaved() {
		return g.tr("Settings saved.", "Đã lưu cài đặt.")
	}
	if g.prefsUI.baseline != g.prefsNow() {
		return g.tr("Unsaved session changes. Use Save settings to keep them.", "Có thay đổi chưa lưu. Chọn Lưu cài đặt để giữ lại.")
	}
	return g.tr("Using current session settings.", "Đang dùng cài đặt của phiên hiện tại.")
}
func (g *Game) prefsApply(row int) {
	v := &g.prefsUI
	v.status = ""
	switch row {
	case 0:
		g.reduced = !g.reduced
	case 1:
		g.overview = !g.overview
		g.camera = g.fit(true, g.state.Player.X, g.state.Player.Y)
	case 2:
		g.highContrast = !g.highContrast
	case 3:
		g.diagnostics = !g.diagnostics
	case 4:
		g.vi = !g.vi
	case 5:
		if g.opt.Demo || g.opt.PrefsProtected || g.opt.SavePrefs == nil {
			return
		}
		p := g.prefsNow()
		if e := g.opt.SavePrefs(p); e != nil {
			if errors.Is(e, save.ErrProtected) {
				g.opt.PrefsProtected = true
			}
			v.status = g.tr("Settings not saved. Your session changes remain.", "Không lưu được cài đặt. Thay đổi vẫn còn trong phiên.")
			return
		}
		v.baseline = p
		v.baselineOnDisk = true
		v.snapshot = p
	case 6:
		if g.prefsNow() != v.snapshot {
			g.setPrefs(v.snapshot, false)
		}
	}
}
func (g *Game) prefsBox(hit int) box {
	x := g.w/2 - 358
	if hit == 8 {
		return box{x + 594, 68, 97, 32}
	}
	if hit >= 1 && hit <= 7 {
		return box{x + 24, 135 + (hit-1)*42, 668, 37}
	}
	return box{}
}
func (g *Game) prefsInput(i input) error {
	if i.back || i.pause || i.openPrefs {
		g.closePrefs()
		return nil
	}
	if i.bagHome {
		g.prefsUI.row = 0
		return nil
	}
	if i.bagEnd {
		g.prefsUI.row = 6
		return nil
	}
	if (i.click || i.release || i.mouseHold) && (i.ok || i.interact || i.up || i.down || i.roll != 0) {
		g.pressedButton = 0
		return nil
	}
	if i.click || i.release {
		h := 0
		for n := 1; n <= 8; n++ {
			if g.prefsBox(n).contains(i.mx, i.my) {
				h = n
				break
			}
		}
		if !g.clickButton(i, h) {
			return nil
		}
		if h == 8 {
			g.closePrefs()
			return nil
		}
		if h > 0 {
			g.prefsUI.row = h - 1
			g.prefsApply(h - 1)
		}
		return nil
	}
	if i.mouseHold {
		return nil
	}
	d := 0
	if i.up != i.down {
		if i.up {
			d = -1
		} else {
			d = 1
		}
	}
	if i.roll != 0 {
		d = i.roll
	}
	if d != 0 || i.up && i.down {
		g.prefsUI.row = (g.prefsUI.row + d + 7) % 7
		return nil
	}
	if i.ok || i.interact {
		g.prefsApply(g.prefsUI.row)
	}
	return nil
}
func (g *Game) prefsDraw(s *ebiten.Image) {
	x, y := float64(g.w)/2-358., 46.
	inkc, paper, focusInk := deep, cream, cream
	if g.highContrast {
		inkc, paper, focusInk = ink, white, white
	}
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{25, 30, 25, 184})
	fill(s, x, y, 716, 510, paper)
	border(s, x, y, 716, 510, 3, inkc)
	g.label(s, x+26, y+13, g.tr("COZY HOLLOW   /   OPTIONS", "COZY HOLLOW   /   TÙY CHỌN"), 12, wood)
	g.label(s, x+26, y+31, g.tr("Preferences", "Tùy chỉnh"), 27, inkc)
	b := g.prefsBox(8)
	fill(s, float64(b.x), float64(b.y), float64(b.w), float64(b.h), inkc)
	g.center(s, float64(b.x+b.w/2), float64(b.y+5), g.tr("Back", "Quay lại"), 15, focusInk)
	p := g.prefsNow()
	titles := []string{g.tr("Reduced motion", "Giảm chuyển động"), g.tr("Overview camera", "Góc nhìn toàn cảnh"), g.tr("High contrast", "Tương phản cao"), g.tr("Diagnostics", "Chẩn đoán hiệu năng"), g.tr("Vietnamese interface", "Giao diện tiếng Việt"), g.tr("Save settings", "Lưu cài đặt"), g.tr("Undo panel edits", "Hoàn tác chỉnh sửa")}
	flags := []bool{p.ReducedMotion, p.Overview, p.HighContrast, p.Diagnostics, p.Vietnamese}
	for n, title := range titles {
		b := g.prefsBox(n + 1)
		bg, fg := trackDark, inkc
		if n == g.prefsUI.row {
			bg, fg = inkc, focusInk
		}
		fill(s, float64(b.x), float64(b.y), float64(b.w), float64(b.h), bg)
		if n == g.prefsUI.row {
			fill(s, float64(b.x+4), float64(b.y+6), 4, float64(b.h-12), gold)
		}
		g.label(s, float64(b.x+17), float64(b.y+7), title, 17, fg)
		val := ""
		if n < 5 {
			val = g.tr("Off", "Tắt")
			if flags[n] {
				val = g.tr("On", "Bật")
			}
		} else if n == 5 {
			switch {
			case g.opt.Demo:
				val = "Demo"
			case g.opt.PrefsProtected:
				val = g.tr("Protected", "Bảo vệ")
			case g.prefsSaved():
				val = g.tr("Saved", "Đã lưu")
			default:
				val = g.tr("Save", "Lưu")
			}
		} else if p != g.prefsUI.snapshot {
			val = g.tr("Available", "Có thể hoàn tác")
		} else {
			val = g.tr("No edits", "Chưa đổi")
		}
		g.fitLabel(s, float64(b.x+489), float64(b.y+9), 165, val, 14, fg)
	}
	g.fitLabel(s, x+25, y+398, 663, g.prefsStatus(), 16, inkc)
	hint := g.tr("↑↓ Select   Enter Apply   Home / End Jump   F4 / Esc Back", "↑↓ Chọn   Enter Áp dụng   Home / End Đầu cuối   F4 / Esc Quay lại")
	if g.activePad {
		hint = g.tr("D-pad: select   A: apply   B: back", "D-pad: chọn   A: áp dụng   B: quay lại")
	}
	g.fitLabel(s, x+25, y+451, 663, hint, 15, inkc)
}
func (g *Game) diagnosticsDraw(s *ebiten.Image) {
	if !g.diagnostics {
		return
	}
	bg := deep
	fg := cream
	if g.highContrast {
		bg, fg = ink, white
	}
	fill(s, 12, 68, 147, 26, bg)
	g.label(s, 19, 72, fmt.Sprintf("%.0f FPS · %.0f TPS", ebiten.ActualFPS(), ebiten.ActualTPS()), 13, fg)
}
