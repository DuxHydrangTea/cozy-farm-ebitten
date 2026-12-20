package desktop

import (
	"github.com/hajimehoshi/ebiten/v2"
)

type pauseView struct {
	row, choice           int
	quit, failed, discard bool
	receipt               string
}

func (g *Game) pauseClear() {
	g.pauseUI.quit = false
	g.pauseUI.failed = false
	g.pauseUI.discard = false
	g.pauseUI.choice = 0
	g.pressedButton = 0
}
func (g *Game) openPause() { g.pauseUI = pauseView{}; g.enter(paused) }
func (g *Game) pauseRowLabel(i int) string {
	switch i {
	case 0:
		return g.tr("Resume", "Tiếp tục")
	case 1:
		return g.tr("Field guide", "Hướng dẫn")
	case 2:
		if g.opt.Save == nil {
			return g.tr("Save unavailable", "Không thể lưu")
		}
		return g.tr("Save progress", "Lưu tiến trình")
	case 3:
		if g.reduced {
			return g.tr("Reduced motion: on", "Giảm chuyển động: bật")
		}
		return g.tr("Reduced motion: off", "Giảm chuyển động: tắt")
	case 4:
		return g.tr("Preferences", "Tùy chỉnh")
	case 5:
		return g.tr("Save health", "Tình trạng bản lưu")
	case 8:
		return g.tr("Farm profile", "Hồ sơ nông trại")
	case 7:
		return g.tr("Photo studio", "Phòng chụp ảnh")
	case 6:
		if g.opt.Save != nil {
			return g.tr("Save and quit", "Lưu và thoát")
		}
		return g.tr("Quit", "Thoát")
	}
	return ""
}
func (g *Game) pauseHitBox(row int) box {
	if !g.pauseUI.quit {
		return box{g.w/2 - 267, 138 + row*36, 534, 32}
	}
	n := 2
	if g.pauseUI.failed {
		n = 3
	}
	w := (522 - (n-1)*8) / n
	return box{g.w/2 - 261 + row*(w+8), 318, w, 43}
}
func (g *Game) pauseAccept(n int) error {
	v := &g.pauseUI
	if !v.quit {
		switch n {
		case 0:
			g.enter(playing)
		case 1:
			g.openPauseGuide()
		case 2:
			if g.opt.Save != nil {
				g.save()
				v.receipt = g.notice
			}
		case 3:
			g.reduced = !g.reduced
		case 4:
			g.openPrefs()
		case 5:
			g.healthOpen()
		case 8:
			g.profileOpen()
		case 7:
			g.openStudio()
		case 6:
			g.pauseClear()
			v.quit = true
		}
		return nil
	}
	if n == 0 {
		g.pauseClear()
		return nil
	}
	if n == 2 && v.failed {
		if v.discard {
			return ebiten.Termination
		}
		v.discard = true
		return nil
	}
	if g.opt.Save == nil {
		return ebiten.Termination
	}
	if e := g.opt.Save(g.state); e == nil {
		return ebiten.Termination
	}
	v.failed = true
	v.discard = false
	v.choice = 0
	v.receipt = g.tr("Save failed. Your farm is still open.", "Lưu thất bại. Nông trại vẫn đang mở.")
	return nil
}
func (g *Game) pauseInput(i input) error {
	v := &g.pauseUI
	if i.back || i.pause {
		if v.quit {
			g.pauseClear()
		} else {
			g.enter(playing)
		}
		return nil
	}
	n := 9
	target := &v.row
	if v.quit {
		n = 2
		if v.failed {
			n = 3
		}
		target = &v.choice
	}
	dir := 0
	if i.up != i.down {
		if i.up {
			dir = -1
		} else {
			dir = 1
		}
	}
	if i.nav && v.quit {
		dir = 1
		if i.planPrev {
			dir = -1
		}
	}
	if i.roll != 0 {
		dir = i.roll
	}
	if dir != 0 || i.up && i.down {
		if v.quit {
			*target = max(0, min(n-1, *target+dir))
			v.discard = false
		} else {
			*target = (*target + dir + n) % n
		}
		g.pressedButton = 0
		return nil
	}
	if (i.click || i.release || i.mouseHold) && (i.ok || i.interact) {
		g.pressedButton = 0
		return nil
	}
	if i.click || i.release {
		hit := 0
		for k := 0; k < n; k++ {
			if g.pauseHitBox(k).contains(i.mx, i.my) {
				hit = k + 1
				break
			}
		}
		if !g.clickButton(i, hit) {
			return nil
		}
		*target = hit - 1
		return g.pauseAccept(*target)
	}
	if i.ok && !i.mouseHold {
		return g.pauseAccept(*target)
	}
	return nil
}
func (g *Game) pauseDraw(s *ebiten.Image) {
	v := &g.pauseUI
	x := float64(g.w)/2 - 290.
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{25, 32, 25, 172})
	fill(s, x, 68, 580, 464, cream)
	border(s, x, 68, 580, 464, 3, deep)
	g.label(s, x+24, 84, g.tr("COZY HOLLOW   /   PAUSED", "COZY HOLLOW   /   TẠM DỪNG"), 12, wood)
	title := g.tr("Take a break", "Tạm dừng")
	if v.quit {
		title = g.tr("Leave the farm?", "Rời nông trại?")
	}
	g.label(s, x+24, 105, title, 24, deep)
	n := 9
	idx := v.row
	if v.quit {
		idx = v.choice
		n = 2
		if v.failed {
			n = 3
		}
		detail := g.tr("Stay is selected. Nothing has been written.", "Mặc định là ở lại. Chưa ghi dữ liệu.")
		if v.failed {
			detail = g.tr("Save failed. Retry, stay, or confirm leaving without saving.", "Không lưu được. Hãy thử lại, ở lại hoặc xác nhận thoát không lưu.")
		}
		g.fitLabel(s, x+24, 221, 530, detail, 16, wood)
	}
	for k := 0; k < n; k++ {
		b := g.pauseHitBox(k)
		bg, fg := trackDark, deep
		if k == idx {
			bg, fg = deep, cream
		}
		fill(s, float64(b.x), float64(b.y), float64(b.w), float64(b.h), bg)
		txt := g.pauseRowLabel(k)
		if v.quit {
			if k == 0 {
				txt = g.tr("Stay", "Ở lại")
			} else if k == 1 {
				txt = g.pauseRowLabel(6)
				if v.failed {
					txt = g.tr("Retry save", "Thử lưu lại")
				}
			} else {
				txt = g.tr("Discard", "Bỏ thay đổi")
				if v.discard {
					txt = g.tr("Confirm discard", "Xác nhận bỏ")
				}
			}
		}
		g.fitLabel(s, float64(b.x+12), float64(b.y+7), float64(b.w-22), txt, 16, fg)
	}
	g.fitLabel(s, x+24, 464, 532, v.receipt, 14, wood)
	g.fitLabel(s, x+24, 488, 530, g.tr("Arrows / D-pad: select   Enter / A: confirm   Esc / B: back", "Mũi tên / D-pad: chọn   Enter / A: xác nhận   Esc / B: quay lại"), 14, deep)
}
