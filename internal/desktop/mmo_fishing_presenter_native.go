//go:build !js

package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
)

// Show the actual F action only when the existing interactive eligibility
// accepts the mode/pose and a checked fishing spot or pending catch exists.
// This is presentation-only; no new input route, action or ticket.
func (g *mmoShell) mmoFishingHint() string {
	if g.fishingLocked() || !g.fishCanOpen() {
		return ""
	}
	_, geometry, ok := g.fishingScopeFresh()
	if !ok {
		return ""
	}
	view, rod, err := g.preview.s.FishingStatus()
	if err != nil {
		return ""
	}
	if view.Pending != nil && rod {
		return "F · Thu cá"
	}
	_, spot := geometry.spot()
	if !spot {
		return ""
	}
	if rod {
		return "F · Câu cá"
	}
	if geometry.canIntroduce() {
		return "F · Nhận cần câu"
	}
	return ""
}
func mmoFishingControls(confirm, mode string, phase r.FishingPhase, active, pending bool) (action, close, help string) {
	difficulty := "Thường"
	if mode == "easy" {
		difficulty = "Dễ"
	}
	switch {
	case confirm == "introduce":
		return "Nhận cần", "Hủy", "Enter hoặc bấm Nhận cần · Esc hủy"
	case confirm == "release":
		return "Xác nhận thả", "Hủy", "Enter hoặc bấm Xác nhận thả · Esc hủy"
	case pending && !active:
		return "Thu cá", "Đóng", "Enter thu · Delete xem xác nhận thả"
	case active:
		switch phase {
		case r.FishingWaiting:
			action = "Chờ cá cắn"
		case r.FishingBite:
			action = "Nhấn Space"
		case r.FishingReeling:
			action = "Kéo · Space"
		default:
			action = "Space"
		}
		return action, "Thu dây", "Độ khó: " + difficulty + " · Esc thu dây"
	default:
		return "Thả câu", "Đóng", "Độ khó: " + difficulty + " · J đổi · F đóng"
	}
}
