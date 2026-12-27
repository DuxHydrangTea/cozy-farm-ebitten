package desktop

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

func TestRealtimePresentationDuration(t *testing.T) {
	for _, tc := range []struct {
		m    int
		text string
	}{
		{-1, "0 phút"}, {0, "0 phút"}, {1, "1 phút"}, {59, "59 phút"}, {60, "1 giờ"}, {61, "1 giờ 1 phút"}, {1440, "24 giờ"}, {1500, "25 giờ"},
	} {
		if got := realtimeDuration(tc.m); got != tc.text {
			t.Fatalf("%d minutes: %q", tc.m, got)
		}
	}
	if got := realtimeWetDuration(.001); got != "2 phút" {
		t.Fatal("rounding would understate estimate", got)
	}
}

func TestRealtimePresentationClockSleepAndLegacy(t *testing.T) {
	g := &riverGame{s: r.New()}
	if g.riverRealClockActive() || strings.Contains(g.riverRealtimeClockText(), "giờ thực") || g.riverSleepPrompt() != riverSleepHint {
		t.Fatal("changed legacy UI")
	}
	staged, err := g.s.StageRealtimeMigration(time.Unix(1767000000, 0), realtime.Vietnam, r.DefaultRealtimeProductionRules())
	if err != nil {
		t.Fatal(err)
	}
	g.s = staged
	g.realtimeSession.view.Active = true
	before, err := json.Marshal(g.s)
	if err != nil {
		t.Fatal(err)
	}
	if !g.riverRealClockActive() || !strings.Contains(g.riverRealtimeClockText(), "giờ thực") || !strings.Contains(g.riverSleepPrompt(), "Không tua giờ") {
		t.Fatal("missing actual clock/sleep copy")
	}
	if got := g.riverRealtimeCropSchedule(r.CropWheat); !strings.Contains(got, "5 giờ") || strings.Contains(got, "ngày") {
		t.Fatal("wheat actual schedule", got)
	}
	if got := g.riverRealtimeCropETA(r.Plot{Crop: r.CropWheat, Growth: .5}); !strings.Contains(got, "2 giờ 30 phút") {
		t.Fatal("actual crop ETA", got)
	}
	g.inputHints.pad = true
	if !strings.Contains(g.riverSleepPrompt(), "bấm X") || strings.Contains(g.riverSleepPrompt(), "06:00") {
		t.Fatal("controller sleep hint", g.riverSleepPrompt())
	}
	for _, line := range g.riverHelpLines(riverFarmHelpKeyboard) {
		if strings.Contains(line, "chốt chi trả và sản xuất") {
			t.Fatal("stale dawn production claim", line)
		}
	}
	g.riverSleepDawnReached(g.s.NextDawnDay())
	if g.msg != riverRealtimeSleepNotice {
		t.Fatal("sleep implied time skip", g.msg)
	}
	after, err := json.Marshal(g.s)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(before, after) {
		t.Fatal("presentation modified durable state")
	}
}

func TestRealtimePresentationModalCopy(t *testing.T) {
	g := &riverGame{s: r.New(), msg: riverSleepRetry}
	if g.riverClockModalText() != "Thời gian tạm dừng" ||
		g.riverMapForecastHeading() != "Dự báo · 12 giờ tới" ||
		g.riverDisplayedNotice() != riverSleepRetry {
		t.Fatal("legacy modal copy changed")
	}
	staged, err := g.s.StageRealtimeMigration(time.Unix(1767000000, 0), realtime.Vietnam, r.DefaultRealtimeProductionRules())
	if err != nil {
		t.Fatal(err)
	}
	g.s = staged
	g.realtimeSession.view.Active = true
	if g.riverClockModalText() != "Giờ thực vẫn chạy" ||
		g.riverMapForecastHeading() != "Dự báo 12 giờ lúc mở" ||
		!strings.Contains(g.riverDisplayedNotice(), "để nghỉ. Không tua giờ.") {
		t.Fatal("V10 modal/sleep copy", g.riverDisplayedNotice())
	}
	// Consume the daily local-order tip so the actual visitor fallback
	// selects the house/rest hint, then exercise both real input labels.
	day := -1
	if g.s.Minutes >= 360 {
		day = (g.s.Minutes - 360) / r.Day
	}
	g.s.Economy.LocalOrders = &r.LocalOrderProgress{Completed: 1, LastFulfilledDay: day}
	g.s.Can = g.s.Capacity()
	before, err := json.Marshal(g.s)
	if err != nil {
		t.Fatal(err)
	}
	face, err := riverDesktopFace()
	if err != nil {
		t.Fatal(err)
	}
	ui := &Game{font: face, riverMetrics: &riverTextMetrics{}}
	for _, pad := range []bool{false, true} {
		g.inputHints.pad = pad
		tip := g.riverVisitorTip()
		if !strings.Contains(tip, g.riverHint("E ở cửa", "X ở cửa")) ||
			!strings.Contains(tip, g.riverHint("F4 xem", "LT xem")) ||
			!strings.Contains(tip, "không tua giờ") {
			t.Fatal("visitor rest copy", tip)
		}
		for _, tc := range []struct {
			line        string
			width, size float64
		}{
			{g.riverClockModalText(), 188, 16},
			{g.riverMapForecastHeading(), 188, 15},
			{g.riverClockModalText() + g.riverHint(" · F5 lưu", " · Lưu trong Túi"), 265, 17},
			{g.riverClockModalText() + " · Không thay đổi đồ đạc", 632, 17},
			{g.riverDisplayedNotice(), 565, 17},
			{"Khách: " + tip, 565, 17},
		} {
			size := tc.size
			if w := ui.measure(tc.line, size); w > tc.width {
				size *= tc.width / w
			}
			if size*.75 < 10.5 {
				t.Fatalf("copy too small at 960×600: %q size %.1f", tc.line, size)
			}
			for _, glyph := range text.AppendLazyGlyphs(nil, tc.line, ui.labelFace(size), nil) {
				if glyph.GID == 0 {
					t.Fatalf("missing glyph in %q at %d", tc.line, glyph.StartIndexInBytes)
				}
			}
		}
	}
	after, err := json.Marshal(g.s)
	if err != nil || !slices.Equal(before, after) {
		t.Fatal("modal presentation mutated state", err)
	}
}
