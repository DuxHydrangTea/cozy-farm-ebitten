package desktop

import (
	"cozyfarm.local/golang/internal/studio"
	"cozyfarm.local/golang/internal/world"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"image"
	"path/filepath"
)

type studioKeys struct {
	open, shot, overlay, light, sky, anchor, home, zoomIn, zoomOut, fullscreen bool
	wheel, trigger                                                             float64
}

func (k studioKeys) any() bool {
	return k.open || k.shot || k.overlay || k.light || k.sky || k.anchor || k.home || k.zoomIn || k.zoomOut || k.fullscreen || k.wheel != 0 || k.trigger != 0
}
func (k *studioKeys) merge(o studioKeys) {
	k.shot = k.shot || o.shot
	k.overlay = k.overlay || o.overlay
	k.light = k.light || o.light
	k.sky = k.sky || o.sky
	k.anchor = k.anchor || o.anchor
	k.trigger += o.trigger
}
func studioKeyboard() studioKeys {
	_, w := ebiten.Wheel()
	return studioKeys{open: just(ebiten.KeyO), shot: just(ebiten.KeyF2), overlay: just(ebiten.KeyH), light: just(ebiten.KeyT), sky: just(ebiten.KeyY), anchor: just(ebiten.KeyTab), home: just(ebiten.KeyHome), zoomIn: just(ebiten.KeyEqual) || just(ebiten.KeyNumpadAdd), zoomOut: just(ebiten.KeyMinus) || just(ebiten.KeyNumpadSubtract), fullscreen: just(ebiten.KeyF11), wheel: w}
}
func studioPad(id ebiten.GamepadID) studioKeys {
	p := func(b ebiten.StandardGamepadButton) bool { return inpututil.IsStandardGamepadButtonJustPressed(id, b) }
	h := func(b ebiten.StandardGamepadButton) float64 {
		if ebiten.IsStandardGamepadButtonPressed(id, b) {
			return 1
		}
		return 0
	}
	return studioKeys{shot: p(ebiten.StandardGamepadButtonRightBottom), overlay: p(ebiten.StandardGamepadButtonRightStick), light: p(ebiten.StandardGamepadButtonFrontTopLeft), sky: p(ebiten.StandardGamepadButtonRightLeft), anchor: p(ebiten.StandardGamepadButtonFrontTopRight), trigger: h(ebiten.StandardGamepadButtonFrontBottomRight) - h(ebiten.StandardGamepadButtonFrontBottomLeft)}
}

type studioPane struct {
	entryTicks                                        int
	view                                              studio.View
	pending, presented, clean, painted, bookmarkValid bool
	bookmark                                          world.Camera
	width, height                                     int
	receipt                                           string
	receiptTicks                                      int
	phase                                             float64
	frame                                             *ebiten.Image
}

func (g *Game) studioAllowed() bool {
	return !g.opt.Demo && !g.opt.Smoke && !g.opt.StartHealth && g.opt.SavePhoto != nil
}
func (g *Game) studioCancel() {
	g.photo.pending = false
	g.photo.presented = false
	g.photo.painted = false
	g.pressedButton = 0
}
func (g *Game) openStudio() {
	g.studioCancel()
	g.photo = studioPane{entryTicks: g.ticks, view: studio.Begin(g.camera, g.w, g.h), phase: float64(g.ticks) / 60, frame: g.photo.frame}
	g.enter(studioPanel)
}
func (g *Game) photoButton(n int) box {
	w := min(710, g.w-40)
	left := (g.w-w)/2 + 10
	return box{left + n*((w-20)/5), g.h - 51, (w-20)/5 - 4, 29}
}
func (g *Game) studioInput(i input) error {
	v := &g.photo
	k := i.studio
	if i.back || i.pause || k.open {
		g.studioCancel()
		g.enter(playing)
		return nil
	}
	if i.save || i.load || g.opt.StartHealth {
		g.studioCancel()
		return nil
	}
	if v.receiptTicks > 0 {
		v.receiptTicks--
	}
	if !g.reduced {
		v.phase += 1.0 / 60
	}
	if i.click || i.release {
		hit := 0
		if v.view.Overlay && v.painted {
			for j := 0; j < 5; j++ {
				if g.photoButton(j).contains(i.mx, i.my) {
					hit = j + 1
					break
				}
			}
		}
		if !g.clickButton(i, hit) {
			return nil
		}
		if k.shot || i.padHeld || i.confirm {
			return nil
		}
		switch hit {
		case 1:
			k.anchor = true
		case 2:
			k.light = true
		case 3:
			k.sky = true
		case 4:
			k.shot = true
		case 5:
			g.studioCancel()
			g.enter(playing)
			return nil
		}
	}
	if k.fullscreen {
		g.studioCancel()
		if !g.opt.Smoke {
			if v.bookmarkValid {
				v.view.Camera = v.bookmark
				v.bookmarkValid = false
			} else {
				v.bookmark = v.view.Camera
				v.bookmarkValid = true
			}
			ebiten.SetFullscreen(!ebiten.IsFullscreen())
		}
		return nil
	}
	before := v.view.Camera
	sa, sl, ss := v.view.Anchor, v.view.Light, v.view.Sky
	if k.overlay {
		v.view.Overlay = !v.view.Overlay
		g.pressedButton = 0
	}
	if k.light {
		v.view.Light = (v.view.Light + 1) % 5
	}
	if k.sky {
		v.view.Sky = (v.view.Sky + 1) % 5
	}
	if k.anchor {
		v.view.CycleSubject(&g.state, g.trackedSubject(), g.w, g.h)
	}
	if k.home {
		v.view.Reset(g.w, g.h)
	} else {
		v.view.Adjust(g.w, g.h, 1.0/60, i.dx, i.dy, k.wheel, k.trigger, k.zoomIn, k.zoomOut)
	}
	if before != v.view.Camera || sa != v.view.Anchor || sl != v.view.Light || ss != v.view.Sky || k.home {
		v.pending = false
		v.bookmarkValid = false
	}
	if k.shot && !i.mouseHold {
		v.pending = false
		if !g.studioAllowed() {
			v.receipt = g.tr("Preview only. Photos are saved in Play.", "Chỉ xem trước. Mở chế độ Chơi để lưu ảnh.")
			v.receiptTicks = 230
			return nil
		}
		if v.painted {
			v.pending = true
			v.width, v.height = g.w, g.h
		}
	}
	return nil
}
func (g *Game) studioShot(s *ebiten.Image) {
	v := &g.photo
	if !v.pending {
		return
	}
	v.pending = false
	if g.menu != studioPanel || !g.studioAllowed() || g.w != v.width || g.h != v.height {
		return
	}
	b := s.Bounds()
	if !validPhotoFrame(b.Dx(), b.Dy()) {
		return
	}
	frame := image.NewRGBA(b)
	s.ReadPixels(frame.Pix)
	base, err := g.opt.SavePhoto(g.state.Day, g.state.Area, true, frame)
	if err != nil {
		v.receipt = g.tr("Photo not saved. Your farm is unchanged.", "Không lưu được ảnh. Nông trại không thay đổi.")
	} else {
		v.receipt = fmt.Sprintf("%s · %s · %d × %d", g.tr("Photo saved", "Đã lưu ảnh"), filepath.Base(base), b.Dx(), b.Dy())
	}
	v.receiptTicks = 225
}
func (g *Game) drawStudio(s *ebiten.Image) {
	v := &g.photo
	src := s
	if v.pending && g.studioAllowed() {
		if v.frame == nil || v.frame.Bounds() != s.Bounds() {
			if v.frame != nil {
				v.frame.Deallocate()
			}
			v.frame = ebiten.NewImageWithOptions(s.Bounds(), &ebiten.NewImageOptions{Unmanaged: true}) // framebuffer origin, not a packed sprite atlas
		}
		src = v.frame
	}
	camera, ticks := g.camera, g.ticks
	v.view.Adjust(g.w, g.h, 0, 0, 0, 0, 0, false, false)
	g.camera = v.view.Camera
	g.ticks = v.entryTicks // composing pauses world animation; only preview weather runs
	v.clean = true
	g.render(src)
	v.clean = false
	g.camera, g.ticks = camera, ticks
	if src != s {
		s.DrawImage(src, nil)
		v.presented = true // same-frame physical geometry comes from DrawFinalScreen
	}
	v.painted = true
	if v.view.Overlay {
		g.studioOverlay(s)
	}
	if v.receiptTicks > 0 {
		w := min(680, g.w-36)
		x := float64((g.w - w) / 2)
		fill(s, x, 83, float64(w), 29, deep)
		g.fitLabel(s, x+12, 89, float64(w-24), v.receipt, 14, cream)
	}
}
func (g *Game) studioOverlay(s *ebiten.Image) {
	v := &g.photo.view
	w := float64(g.w)
	h := float64(g.h)
	fw := float64(min(710, g.w-40))
	fx := (w - fw) / 2
	fill(s, (w-548)/2, 14, 548, 55, deep)
	g.center(s, w/2, 18, g.tr("PHOTO STUDIO", "PHÒNG CHỤP ẢNH"), 13, maize)
	anchor := g.tr("Free camera", "Máy ảnh tự do")
	if v.Anchor >= 0 && v.Anchor < 4 {
		a := studio.Subjects(&g.state, g.trackedSubject())[v.Anchor]
		anchor = g.tr(a.EN, a.VI)
	}
	light := g.tr([5]string{"Live light", "Dawn", "Noon", "Dusk", "Night"}[v.Light], [5]string{"Ánh sáng hiện tại", "Bình minh", "Buổi trưa", "Hoàng hôn", "Ban đêm"}[v.Light])
	sky := g.tr([5]string{"Live sky", "Clear", "Cloudy", "Rain", "Flurries"}[v.Sky], [5]string{"Trời hiện tại", "Trời quang", "Nhiều mây", "Mưa", "Tuyết"}[v.Sky])
	g.center(s, w/2, 40, fmt.Sprintf("%s   ·   %s   ·   %s   ·   %.2f×", anchor, light, sky, v.Camera.Zoom), 15, cream)
	l, r, t, b := 25., w-25, 83., h-91
	col := photoColor(cream, .26)
	if g.highContrast {
		col = photoColor(white, .58)
	}
	for j := 1; j <= 2; j++ {
		x := l + (r-l)*float64(j)/3
		y := t + (b-t)*float64(j)/3
		stroke(s, x, t, x, b, 1, col)
		stroke(s, l, y, r, y, 1, col)
	}
	for _, x := range []float64{l, r} {
		for _, y := range []float64{t, b} {
			dx, dy := 20., 20.
			if x == r {
				dx = -dx
			}
			if y == b {
				dy = -dy
			}
			stroke(s, x, y, x+dx, y, 2, cream)
			stroke(s, x, y, x, y+dy, 2, cream)
		}
	}
	fill(s, fx, h-80, fw, 66, deep)
	help := g.tr("WASD: pan   +/-: zoom   Home: reset   H: hide   F11: fullscreen", "WASD: di chuyển   +/-: thu phóng   Home: đặt lại   H: ẩn   F11: toàn màn hình")
	if g.activePad {
		help = g.tr("Stick: pan   LT/RT: zoom   R3: hide controls", "Cần trái: di chuyển   LT/RT: thu phóng   R3: ẩn hướng dẫn")
	}
	g.fitLabel(s, fx+13, h-74, fw-26, help, 13, cream)
	en := [5]string{"Tab: subject", "T: light", "Y: sky", "F2: photo", "O / Esc: exit"}
	vi := [5]string{"Tab: chủ thể", "T: ánh sáng", "Y: bầu trời", "F2: chụp", "O / Esc: thoát"}
	if g.activePad {
		en = [5]string{"RB: subject", "LB: light", "X: sky", "A: photo", "B: exit"}
		vi = [5]string{"RB: chủ thể", "LB: ánh sáng", "X: bầu trời", "A: chụp", "B: thoát"}
	}
	for j := 0; j < 5; j++ {
		p := g.photoButton(j)
		bg := track
		if j == 3 && g.studioAllowed() {
			bg = maize
		}
		fill(s, float64(p.x), float64(p.y), float64(p.w), float64(p.h), bg)
		label := g.tr(en[j], vi[j])
		if j == 3 && !g.studioAllowed() {
			label = g.tr("Preview only", "Chỉ xem trước")
		}
		g.fitLabel(s, float64(p.x+6), float64(p.y+5), float64(p.w-12), label, 13, deep)
	}
}
func (g *Game) setupStudioSmoke(scene string) error {
	g.state.Clock = 180
	g.camera = g.fit(true, g.state.Player.X, g.state.Player.Y)
	g.openStudio()
	if scene == "studio-weather" || scene == "studio-clear" {
		g.photo.view.Sky = 3
		if scene == "studio-clear" {
			g.photo.view.Sky = 1
		}
		g.photo.view.Light = 3
		g.photo.view.CycleSubject(&g.state, g.trackedSubject(), g.w, g.h)
	}
	if scene == "studio-clean" {
		g.photo.view.Overlay = false
	}
	return nil
}
