package desktop

import (
	"errors"
	"io/fs"

	"cozyfarm.local/golang/internal/save"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type riverSaveExit struct {
	open, discard  bool // discard is focus on the right-hand action, never automatic.
	saveBeforeExit bool
	failure        riverSaveExitFailure
}

type riverSaveExitFailure uint8

const (
	riverSaveExitGeneral riverSaveExitFailure = iota
	riverSaveExitBusy
	riverSaveExitPermission
	riverSaveExitProtected
	riverSaveExitConflict
)

func classifyRiverSaveExit(err error) riverSaveExitFailure {
	switch {
	case errors.Is(err, save.ErrRiverSaveConflict):
		return riverSaveExitConflict
	case errors.Is(err, save.ErrBusy):
		return riverSaveExitBusy
	case errors.Is(err, fs.ErrPermission):
		return riverSaveExitPermission
	case errors.Is(err, save.ErrProtected):
		return riverSaveExitProtected
	default:
		return riverSaveExitGeneral
	}
}

func (f riverSaveExitFailure) labels() (title, reason, next string) {
	title = "Không lưu được nông trại"
	next = "Ở lại để thử F5 hoặc đóng cửa sổ lại."
	switch f {
	case riverSaveExitConflict:
		return "Bản lưu đã thay đổi", "Không ghi đè tiến độ mới hơn trên đĩa.", "Cửa sổ này không thể lưu vào bản đã đổi."
	case riverSaveExitBusy:
		reason = "Bản lưu đang bận, chưa ghi được."
	case riverSaveExitPermission:
		reason = "Không có quyền ghi vào bản lưu."
	case riverSaveExitProtected:
		reason = "Tệp lưu hoặc bản sao đang được bảo vệ."
	default:
		reason = "Không thể ghi tiến độ vào đĩa."
	}
	return title, reason, next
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
	// The higher-priority overlay consumes input edges. Invalidate a
	// resident board press and quote before processing Stay or exit.
	g.interruptResidentOrderInput()
	g.interruptForgeInput()
	if in.cancel {
		g.saveExit = riverSaveExit{}
		return false
	}
	// Direction and confirm together can never switch to or force discard.
	// Choosing it without a mouse requires a separate press.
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
		discard := g.saveExit.discard && !in.left
		g.saveExit = riverSaveExit{}
		return discard
	}
	if in.left != in.right {
		g.saveExit.discard = in.right
	}
	return false
}

func (g *riverGame) finishRiverSaveExit(chosen, saveFirst bool, write riverSaveWriter) error {
	if !chosen {
		return nil
	}
	if !saveFirst {
		return e.Termination
	} // Explicitly discard only on the failed-save screen.
	var frame riverSaveFrame
	// A failed save replaces the request with the existing safe-default dialog.
	return frame.save(g, false, false, true, write)
}

func (g *riverGame) drawRiverSaveExit(dst *e.Image) {
	fill(dst, 0, 0, 1280, 720, rgb{13, 25, 19, 156})
	if g.systemMenu.open {
		mocLaDraw(dst, "panel_paper", box{342, 246, 596, 270})
	} else {
		fill(dst, 342, 246, 596, 270, farmCream)
		border(dst, 342, 246, 596, 270, 3, oak)
	}
	title, reason, next := g.saveExit.failure.labels()
	detail, right := "Thoát sẽ bỏ thay đổi chưa lưu ở cửa sổ này.", "Thoát không lưu"
	if g.saveExit.saveBeforeExit {
		title, reason = "Thoát game?", "Tiến độ sẽ được lưu trước khi đóng."
		next, detail, right = "Nếu lưu lỗi, game sẽ giữ cửa sổ mở.", "Chọn Ở lại để tiếp tục chơi.", "Lưu và thoát"
		if g.path == "" {
			title, reason = "Thoát bản xem thử?", "Bản xem thử không ghi tiến độ."
			next, detail, right = "Chỉ đóng cửa sổ khi xác nhận.", "Chọn Ở lại để tiếp tục xem.", "Thoát xem thử"
		}
	}
	g.ui.center(dst, 640, 266, title, 29, bark)
	g.ui.center(dst, 640, 312, reason, 20, bark)
	g.ui.center(dst, 640, 344, next, 18, farmMuted)
	g.ui.center(dst, 640, 374, detail, 18, farmMuted)
	button := func(b box, chosen bool, title string) {
		x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		if g.systemMenu.open {
			fg := mocLaButton(dst, b, b == riverSaveStayBox, true, chosen, false)
			g.ui.center(dst, x+w/2, y+15, title, 19, fg)
			return
		}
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
	button(riverSaveDiscardBox, g.saveExit.discard, right)
	g.ui.center(dst, 640, 484, "Trái / Phải hoặc D-pad chọn  ·  Enter/A xác nhận  ·  Esc/B quay lại", 15, farmMuted)
}
