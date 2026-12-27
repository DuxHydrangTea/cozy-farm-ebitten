package desktop

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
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
