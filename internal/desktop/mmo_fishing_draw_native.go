//go:build !js

package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
)

func (g *mmoShell) drawMMOFishing(dst *e.Image) {
	f := &g.fishing
	_, recovery := g.fishingRecovery[g.commandOwner()]
	if !f.open && !recovery {
		return
	}
	b := box{340, 100, 600, 240}
	mmoRect(dst, b, cream)
	mmoBorder(dst, b, ink)
	g.ui.label(dst, 365, 117, "Câu cá online", 25, ink)
	msg := f.message
	pendingCatch := false
	var phase r.FishingPhase
	if recovery {
		msg = "Đang tự xác minh lệnh cũ · Esc: quay lại"
	} else if f.view != nil {
		v := f.view
		phase = r.FishingPhase(v.Phase)
		switch phase {
		case r.FishingWaiting:
			msg = "Chờ cá cắn…"
		case r.FishingBite:
			msg = "Cá cắn! Nhấn Space khi thấy báo!"
		case r.FishingReeling:
			msg = fmt.Sprintf("Kéo đúng nhịp · vòng %d · trúng %d", v.ReelRound, v.ReelHits)
		}
		if v.Deadline > v.Tick {
			g.ui.label(dst, 365, 213, fmt.Sprintf("Còn %.1fs · Esc thu dây", float64(v.Deadline-v.Tick)/60), 18, ink)
		}
		if r.FishingPhase(v.Phase) == r.FishingReeling && v.ReelTargetEnd > v.ReelTargetStart {
			start := v.Deadline - 90
			if start < 0 {
				start = 0
			}
			span := max(int64(1), v.Deadline-start)
			px := func(t int64) float64 { return 365 + 550*float64(max(int64(0), min(span, t-start)))/float64(span) }
			fill(dst, 365, 245, 550, 18, track)
			fill(dst, px(v.ReelTargetStart), 245, px(v.ReelTargetEnd)-px(v.ReelTargetStart), 18, mint)
			fill(dst, px(v.Tick)-2, 242, 4, 24, maize)
		}
	} else if g.preview != nil {
		if v, _, err := g.preview.s.FishingStatus(); err == nil && v.Pending != nil {
			pendingCatch = true
			if f.confirm == "" {
				msg = fmt.Sprintf("Cá %s ×%d đang chờ nhận", fishItem(v.Pending).Name(), v.Pending.Quantity)
			}
		}
	}
	g.ui.fitLabel(dst, 365, 163, 550, msg, 19, ink)
	if !recovery {
		action, close, help := mmoFishingControls(f.confirm, f.mode, phase, f.handle != nil, pendingCatch)
		g.ui.fitLabel(dst, 365, 190, 550, help, 17, ink)
		g.button(dst, mmoFishCloseBox, close, false)
		g.button(dst, mmoFishActionBox, action, false)
	}
}
