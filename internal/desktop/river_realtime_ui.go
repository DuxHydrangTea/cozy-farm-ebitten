package desktop

import (
	"fmt"
	"math"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// This view-only adapter reads the reconciled farm minute, never wall time.
// Existing debug and legacy QA sessions retain all old clock copy.
func (g *riverGame) riverRealClockActive() bool {
	return g.s != nil && g.s.Realtime != nil && g.s.RealtimeRules != nil && g.realtimeView().Active
}

// All actual-clock modals stop input, not elapsed time. Keep the original
// wording for legacy/debug owners.
func (g *riverGame) riverClockModalText() string {
	if g.riverRealClockActive() {
		return "Giờ thực vẫn chạy"
	}
	return "Thời gian tạm dừng"
}

func (g *riverGame) riverMapForecastHeading() string {
	if g.riverRealClockActive() {
		return "Dự báo 12 giờ lúc mở"
	}
	return "Dự báo · 12 giờ tới"
}

func realtimeDuration(minutes int) string {
	minutes = max(0, minutes)
	if minutes >= 60 {
		if minutes%60 == 0 {
			return fmt.Sprintf("%d giờ", minutes/60)
		}
		return fmt.Sprintf("%d giờ %d phút", minutes/60, minutes%60)
	}
	return fmt.Sprintf("%d phút", minutes)
}

func realtimeWetDuration(days float64) string {
	return realtimeDuration(max(1, int(math.Ceil(days*float64(r.Day)-1e-9))))
}

func (g *riverGame) riverRealtimeClockText() string {
	s := g.s
	legacy := fmt.Sprintf("Ngày %02d     •     %02d:%02d", s.Minutes/r.Day+1, s.Minutes%r.Day/60, s.Minutes%60)
	if !g.riverRealClockActive() {
		return legacy
	}
	return fmt.Sprintf("Ngày %02d · %02d:%02d · giờ thực", s.Minutes/r.Day+1, s.Minutes%r.Day/60, s.Minutes%60)
}

func (g *riverGame) riverRealtimeCropSchedule(c r.Crop) string {
	if !g.riverRealClockActive() {
		return farmCropTiming(c)
	}
	schedule := g.s.CropHarvestSchedule(c)
	if schedule.RecurringWetDays > 0 {
		return fmt.Sprintf("Đủ ẩm: đầu ~%s · sau ~%s", realtimeWetDuration(schedule.FirstWetDays), realtimeWetDuration(schedule.RecurringWetDays))
	}
	return fmt.Sprintf("Đủ ẩm: ~%s · thu một vụ", realtimeWetDuration(schedule.FirstWetDays))
}

func (g *riverGame) riverRealtimeCropETA(f r.Plot) string {
	return "~" + realtimeWetDuration(g.s.CropTiming(f).WetDaysLeft) + " nếu đủ ẩm"
}

func (g *riverGame) riverRealtimeSleepHint() string {
	return g.riverHint("Hướng vào cửa nhà rồi bấm E để nghỉ. Không tua giờ.", "Hướng vào cửa nhà rồi bấm X để nghỉ. Không tua giờ.")
}

const riverRealtimeSleepNotice = "Đã nghỉ. Thời gian tiếp tục theo giờ thực."

// Top-level modal overlays all zones and existing panels. Host blocks input,
// runs bounded reconciliation and retries; UI does not schedule or mutate
// simulation. A conflict can only be recovered by reopening a valid save.
func (g *riverGame) drawRiverRealtimeStatus(dst *e.Image) {
	v := g.realtimeView()
	if !v.Active || g.ui == nil || g.saveExit.open {
		return
	}
	u := g.ui
	if v.Syncing || v.ErrorText != "" {
		fill(dst, 0, 0, 1280, 720, rgb{23, 36, 32, 190})
		fill(dst, 300, 218, 680, 264, farmCream)
		border(dst, 300, 218, 680, 264, 3, farmLine)
		fill(dst, 300, 218, 680, 62, farmGreen)
		title := "Đang đồng bộ giờ thực"
		if v.ErrorText != "" {
			title = "Chưa thể đồng bộ giờ thực"
		}
		u.fitLabel(dst, 324, 231, 632, title, 28, farmCream)
		if v.ErrorText != "" {
			u.fitLabel(dst, 324, 302, 632, v.ErrorText, 18, bark)
			if g.saveConflict {
				u.fitLabel(dst, 324, 345, 632, "Bản lưu đã thay đổi. Mở lại game để tiếp tục.", 18, bark)
			} else {
				u.fitLabel(dst, 324, 345, 632, "Game đang thử lưu lại; chưa áp dụng thêm tiến trình.", 18, bark)
			}
		} else {
			u.fitLabel(dst, 324, 302, 632, "Còn đối soát: "+realtimeDuration(v.RemainingMinutes), 24, bark)
			u.fitLabel(dst, 324, 350, 632, "Cây trồng, chuồng nuôi và sản xuất đang được cập nhật.", 18, farmMuted)
		}
		u.fitLabel(dst, 324, 410, 632, "Tạm khóa thao tác để bảo toàn bản lưu.", 18, bark)
		return
	}
	if v.ClockBackwards {
		fill(dst, 352, 8, 576, 34, rgb{45, 48, 32, 248})
		u.fitLabel(dst, 363, 13, 554, "Đồng hồ hệ thống đi lùi · chờ bắt kịp giờ đã lưu", 16, farmCream)
	}
}
