package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// The same immutable presentation is used in the farm, town and interior.
// TotalXP belongs to the authoritative State, not to this HUD.
const riverXPNoticeTicks = 150 // 2.5s at the existing 60 TPS

var (
	riverFarmXPBox     = box{990, 54, 250, 32} // inside the existing water panel
	riverTownXPBox     = box{998, 73, 242, 32} // below the town clock
	riverInteriorXPBox = box{620, 26, 260, 44}
	mmoFarmXPBox       = box{510, 12, 250, 36} // existing header, not a button
)

type riverXPView struct {
	level, total    int64
	title, progress string
	fraction        float64
}

func riverXPViewFor(total int64) riverXPView {
	p := r.XPProgress(total)
	v := riverXPView{level: int64(p.Level), total: total, title: fmt.Sprintf("Lv %d", p.Level)}
	if p.Required <= 0 {
		v.progress, v.fraction = "Tối đa", 1
	} else {
		v.progress = fmt.Sprintf("%d / %d EXP", p.Current, p.Required)
		v.fraction = min(1, max(0, float64(p.Current)/float64(p.Required)))
	}
	return v
}

type riverXPHUD struct {
	seen        bool
	value       riverXPView
	notice      int
	noticeTitle string
}

// Observe only on Update after a successful gameplay mutation / accepted
// snapshot. No XP award, no persisted UI state and no animation clock in Draw.
// Initial load is silent; repeated/replayed snapshots cannot restart the toast.
func (h *riverXPHUD) tickNotice() {
	if h.notice > 0 {
		h.notice--
	}
}
func (h *riverXPHUD) observe(total int64) {
	h.tickNotice()
	if h.seen && h.value.total == total {
		return
	}
	next := riverXPViewFor(total)
	if h.seen && total > h.value.total && next.level > h.value.level {
		h.notice = riverXPNoticeTicks
		h.noticeTitle = fmt.Sprintf("Lên cấp %d!", next.level)
	} else if !h.seen || total < h.value.total {
		h.notice = 0
		h.noticeTitle = ""
	}
	h.seen, h.value = true, next
}

func (g *riverGame) observeRiverXP() {
	if g.s != nil {
		g.xpHUD.observe(g.s.TotalXP)
	}
}

func (g *riverGame) drawRiverXP(dst *e.Image, b box) {
	if g == nil || g.s == nil || g.ui == nil {
		return
	}
	h := &g.xpHUD
	v := h.value
	if !h.seen || v.total != g.s.TotalXP {
		// Draw-only fixtures and initial snapshot display are safe and silent.
		v = riverXPViewFor(g.s.TotalXP)
	}
	x, y, w, height := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	bg := rgb{36, 55, 49, 255}
	edge := rgb{115, 141, 102, 255}
	accent := rgb{158, 199, 116, 255}
	title := v.title
	if h.seen && h.value.total == g.s.TotalXP && h.notice > 0 {
		title, edge, accent = h.noticeTitle, mocLaGold, mocLaGold
	}
	fill(dst, x, y, w, height, bg)
	border(dst, x, y, w, height, 1, edge)
	// Use integer logical pixels, fixed font size with bounded fit, and
	// stable value labels so the track does not jump when the number changes.
	titleW := 94.
	g.ui.fitLabel(dst, x+7, y+2, titleW, title, 17, cream)
	g.ui.fitLabel(dst, x+titleW+10, y+2, w-titleW-17, v.progress, 16, cream)
	trackW := w - 14
	barY := y + height - 8
	fill(dst, x+7, barY, trackW, 5, rgb{15, 33, 30, 255})
	if n := int(trackW * v.fraction); n > 0 {
		fill(dst, x+7, barY, float64(n), 5, accent)
	}
}
