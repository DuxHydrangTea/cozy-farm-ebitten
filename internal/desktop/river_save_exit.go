package desktop

import (
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type riverSaveExit struct {
	open, discard bool
}

var (
	riverSaveStayBox    = box{374, 420, 233, 54}
	riverSaveDiscardBox = box{672, 420, 233, 54}
)

type riverSaveExitInput struct {
	left, right, cancel, confirm, click bool
	mx, my                              int
}

func (g *riverGame) updateRiverSaveExit() bool {
	tap := inpututil.IsKeyJustPressed
	x, y := e.CursorPosition()
	input := riverSaveExitInput{
		left:    tap(e.KeyArrowLeft) || tap(e.KeyA),
		right:   tap(e.KeyArrowRight) || tap(e.KeyD),
		cancel:  tap(e.KeyEscape) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight),
		confirm: tap(e.KeyEnter) || tap(e.KeySpace),
		click:   inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft),
		mx:      x, my: y,
	}
	for _, id := range e.AppendGamepadIDs(nil) {
		if !e.IsStandardGamepadLayoutAvailable(id) {
			continue
		}
		hit := func(button e.StandardGamepadButton) bool {
			return inpututil.IsStandardGamepadButtonJustPressed(id, button)
		}
		input.left = input.left || hit(e.StandardGamepadButtonLeftLeft)
		input.right = input.right || hit(e.StandardGamepadButtonLeftRight)
		input.cancel = input.cancel || hit(e.StandardGamepadButtonRightRight)
		input.confirm = input.confirm || hit(e.StandardGamepadButtonRightBottom)
		break
	}
	return g.stepRiverSaveExit(input)
}

func (g *riverGame) stepRiverSaveExit(in riverSaveExitInput) bool {
	if !g.saveExit.open {
		return false
	}
	if in.cancel {
		g.saveExit = riverSaveExit{}
		return false
	}
	// Confirm retains the prior focus even if direction arrives in the same
	// frame. Leaving without saving requires an explicit second key action.
	if in.click {
		switch {
		case riverSaveStayBox.contains(in.mx, in.my):
			g.saveExit = riverSaveExit{}
			return false
		case riverSaveDiscardBox.contains(in.mx, in.my):
			g.saveExit = riverSaveExit{}
			return true
		default:
			return false
		}
	}
	if in.confirm {
		discard := g.saveExit.discard
		g.saveExit = riverSaveExit{}
		return discard
	}
	if in.left != in.right {
		g.saveExit.discard = in.right
	}
	return false
}

func (g *riverGame) drawRiverSaveExit(dst *e.Image) {
	fill(dst, 0, 0, 1280, 720, rgb{13, 25, 19, 156})
	fill(dst, 342, 246, 596, 260, farmCream)
	border(dst, 342, 246, 596, 260, 3, oak)
	g.ui.center(dst, 640, 268, "Bản lưu đã thay đổi", 29, bark)
	g.ui.center(dst, 640, 317, "Không ghi đè tiến độ mới hơn trên đĩa.", 20, bark)
	g.ui.center(dst, 640, 348, "Thoát sẽ bỏ thay đổi chưa lưu ở cửa sổ này.", 18, farmMuted)
	button := func(b box, chosen bool, title string) {
		x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		paper, ink := deep, farmCream
		if chosen {
			paper, ink = farmGreen, white
		}
		fill(dst, x, y, w, h, paper)
		if chosen {
			border(dst, x, y, w, h, 3, farmAmber)
		} else {
			border(dst, x, y, w, h, 2, ink)
		}
		g.ui.center(dst, x+w/2, y+15, title, 19, ink)
	}
	button(riverSaveStayBox, !g.saveExit.discard, "Ở lại")
	button(riverSaveDiscardBox, g.saveExit.discard, "Thoát không lưu")
	g.ui.center(dst, 640, 484, "← / → hoặc D-pad chọn  ·  Enter/A xác nhận  ·  Esc/B quay lại", 15, farmMuted)
}
