package desktop

import (
	"errors"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

type riverSaveWriter func(string, *r.State) error

func (g *riverGame) writeRiverObserved(path string, state *r.State) error {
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
		switch {
		case errors.Is(err, save.ErrRiverSaveConflict):
			g.saveConflict = true
			g.saveNotice = riverSaveNotice{text: "Bản lưu đã đổi. Mở lại game để tiếp tục lưu.", failed: true}
		case !g.saveConflict:
			g.saveNotice = riverSaveNotice{text: "Lỗi lưu: " + err.Error(), ticks: 240, failed: true}
		}
		if closing {
			// A failed close never discards the current window or starts a fresh farm.
			g.saveExit = riverSaveExit{open: true, failure: classifyRiverSaveExit(err)}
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

func (g *riverGame) drawRiverSaveNotice(dst *e.Image) {
	n := g.saveNotice
	if g.saveExit.open {
		g.drawRiverSaveExit(dst)
		return
	}
	if (n.ticks <= 0 && !g.saveConflict) || n.text == "" {
		return
	}
	tint := mint
	if n.failed {
		tint = farmAmber
	}
	fill(dst, 394, 13, 492, 42, deep)
	border(dst, 394, 13, 492, 42, 2, tint)
	g.ui.fitLabel(dst, 407, 23, 465, n.text, 19, tint)
}
