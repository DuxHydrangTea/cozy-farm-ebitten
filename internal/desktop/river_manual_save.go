package desktop

import (
	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

type riverSaveWriter func(string, *r.State) error

func (g *riverGame) writeRiverObserved(path string, state *r.State) error {
	if g.browserWrite != nil {
		return g.browserWrite(state)
	}
	return save.SaveRiverObserved(path, state, &g.saveRevision)
}

type riverSaveNotice struct {
	text   string
	ticks  int
	failed bool
}

// riverSaveFrame coalesces keyboard, HUD, autosave and window-close
// requests. It is local to one update, never to the saved farm.
type riverSaveFrame struct{ handled bool }

func (f riverSaveExitFailure) toast() string {
	switch f {
	case riverSaveExitBusy:
		return "Bản lưu đang bận · Chờ rồi thử lưu lại"
	case riverSaveExitPermission:
		return "Không có quyền ghi · Kiểm tra quyền thư mục lưu"
	case riverSaveExitProtected:
		return "Tệp lưu đang được bảo vệ · Không ghi đè"
	case riverSaveExitConflict:
		return "Bản lưu đã đổi. Mở lại game để tiếp tục lưu."
	default:
		return "Không ghi được · Tiến độ vẫn trong cửa sổ này"
	}
}

func (g *riverGame) beginRiverSaveFrame(manual, closing bool, write riverSaveWriter) (riverSaveFrame, bool, error) {
	if g.saveNotice.ticks > 0 {
		g.saveNotice.ticks--
	}
	var frame riverSaveFrame
	if g.check || g.cropReview != nil {
		return frame, false, nil
	}
	err := frame.save(g, manual, false, closing, write)
	// A failed close-save keeps the current UI open. Don't run any further
	// input or advance time while Windows is asking to close this frame.
	return frame, closing, err
}

func (f *riverSaveFrame) save(g *riverGame, manual, auto, closing bool, write riverSaveWriter) error {
	if f.handled || (!manual && !auto && !closing) {
		return nil
	}
	f.handled = true
	if g.path == "" {
		if closing {
			return e.Termination
		}
		if manual {
			g.saveNotice = riverSaveNotice{text: "Bản xem thử không lưu tiến độ", ticks: 195}
		}
		return nil
	}
	if err := write(g.path, g.s); err != nil {
		failure := classifyRiverSaveExit(err)
		switch {
		case failure == riverSaveExitConflict:
			g.saveConflict = true
			g.saveNotice = riverSaveNotice{text: failure.toast(), failed: true}
		case !g.saveConflict:
			g.saveNotice = riverSaveNotice{text: failure.toast(), ticks: 240, failed: true}
		}
		if closing {
			// A failed close never discards the current window or starts a fresh farm.
			g.saveExit = riverSaveExit{open: true, failure: failure}
		}
		return nil
	}
	g.saveConflict = false
	if closing {
		return e.Termination
	}
	if manual {
		g.saveNotice = riverSaveNotice{text: "Đã lưu nông trại", ticks: 195}
	} else if g.saveNotice.failed {
		g.saveNotice = riverSaveNotice{}
	}
	return nil
}

const riverSaveToastY, riverSaveToastH = 13, 42

func riverSaveToastBounds() box { return box{394, riverSaveToastY, 492, riverSaveToastH} }

func (g *riverGame) riverSaveToastVisible() bool {
	n := g.saveNotice
	return !g.saveExit.open && (n.ticks > 0 || g.saveConflict) && n.text != ""
}

func (g *riverGame) drawRiverSaveNotice(dst *e.Image) {
	n := g.saveNotice
	if g.saveExit.open {
		g.drawRiverSaveExit(dst)
		return
	}
	if g.systemMenu.open {
		g.drawRiverSystemMenu(dst)
		return
	}
	if !g.riverSaveToastVisible() {
		return
	}
	tint := mint
	if n.failed {
		tint = farmAmber
	}
	b := riverSaveToastBounds()
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	fill(dst, x, y, w, h, deep)
	border(dst, x, y, w, h, 2, tint)
	g.ui.fitLabel(dst, 407, riverSaveToastY+10, 465, n.text, 19, tint)
}
