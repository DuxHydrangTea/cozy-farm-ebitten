//go:build !js

package desktop

import (
	"strings"
	"testing"
	"time"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMOTownHUDNoticeLifetimeAndRetryPriority(t *testing.T) {
	now := time.Now()
	var n mmoTownHUDNotice
	n.observe(now, true, "Server đã ghi nhận chào hỏi.")
	if n.status(true, false, false) != "Server đã ghi nhận chào hỏi." {
		t.Fatal("missing notice")
	}
	if n.status(true, true, true) != "R: gửi lại đúng lệnh cũ" {
		t.Fatal("retry obscured")
	}
	if n.status(true, true, false) != "Đang chờ xác nhận server…" {
		t.Fatal("busy obscured")
	}
	n.observe(now.Add(6*time.Second), true, "Server đã ghi nhận chào hỏi.")
	if n.status(true, false, false) != "E: giao dịch / tương tác" {
		t.Fatal("notice did not expire")
	}
	n.observe(now.Add(7*time.Second), true, "Server đã ghi nhận chào hỏi.")
	if n.text != "" {
		t.Fatal("stale text rearmed")
	}
	n.observe(now.Add(8*time.Second), true, "")
	n.observe(now.Add(9*time.Second), true, "Server đã ghi nhận chào hỏi.")
	if n.text == "" {
		t.Fatal("identical new operation lost")
	}
	n.observe(now.Add(10*time.Second), false, "Server đã ghi nhận chào hỏi.")
	if n.text != "" || n.observed != "" {
		t.Fatal("mode transition retained notice")
	}
}
func TestMMOFishingContextualLabelsFitLogicalButtons(t *testing.T) {
	face, e := riverSessionFace(nil)
	if e != nil {
		t.Fatal(e)
	}
	u := &Game{font: face, riverMetrics: &riverTextMetrics{}}
	for _, tc := range []struct {
		confirm, mode       string
		phase               r.FishingPhase
		active, pending     bool
		action, close, want string
	}{
		{confirm: "introduce", action: "Nhận cần", close: "Hủy", want: "Enter"},
		{confirm: "release", pending: true, action: "Xác nhận thả", close: "Hủy", want: "Esc"},
		{pending: true, action: "Thu cá", close: "Đóng", want: "Delete"},
		{mode: "standard", action: "Thả câu", close: "Đóng", want: "Thường"},
		{mode: "easy", action: "Thả câu", close: "Đóng", want: "Dễ"},
		{mode: "easy", active: true, phase: r.FishingWaiting, action: "Chờ cá cắn", close: "Thu dây", want: "Dễ"},
		{active: true, phase: r.FishingBite, action: "Nhấn Space", close: "Thu dây", want: "Esc"},
		{active: true, phase: r.FishingReeling, action: "Kéo · Space", close: "Thu dây", want: "Esc"},
	} {
		a, c, h := mmoFishingControls(tc.confirm, tc.mode, tc.phase, tc.active, tc.pending)
		if a != tc.action || c != tc.close || !strings.Contains(h, tc.want) {
			t.Fatalf("wrong labels %q/%q/%q", a, c, h)
		}
		if u.measure(a, 23) > float64(mmoFishActionBox.w-12) || u.measure(c, 23) > float64(mmoFishCloseBox.w-12) {
			t.Fatalf("button clipped %q / %q", a, c)
		}
		if u.measure(h, 17) > 550 {
			t.Fatalf("help too long %q", h)
		}
	}
}
