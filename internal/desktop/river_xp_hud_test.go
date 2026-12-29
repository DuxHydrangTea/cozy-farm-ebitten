package desktop

import "testing"

func TestRiverXPNoticeAndProgress(t *testing.T) {
	var h riverXPHUD
	h.observe(99)
	if h.notice != 0 || h.value.level != 1 || h.value.fraction != .99 {
		t.Fatal(h)
	}
	h.observe(100)
	if h.notice != riverXPNoticeTicks || h.value.level != 2 || h.value.fraction != 0 || h.noticeTitle != "Lên cấp 2!" {
		t.Fatal(h)
	}
	h.observe(100)
	if h.notice != riverXPNoticeTicks-1 {
		t.Fatal("replay restarted toast")
	}
	h.observe(710)
	if h.value.level != 5 || h.noticeTitle != "Lên cấp 5!" {
		t.Fatal(h)
	}
	for i := 0; i < riverXPNoticeTicks; i++ {
		h.observe(710)
	}
	if h.notice != 0 {
		t.Fatal("toast never expired")
	}
	h.observe(0)
	if h.notice != 0 || h.value.level != 1 {
		t.Fatal("reset retained notice")
	}
	h.observe(19_285)
	if h.value.level != 20 || h.value.fraction != 0 {
		t.Fatal(h)
	}
}
func TestRiverXPBoxGeometry(t *testing.T) {
	for _, b := range []box{riverFarmXPBox, riverTownXPBox, riverInteriorXPBox, mmoFarmXPBox} {
		if b.x < 0 || b.y < 0 || b.x+b.w > 1280 || b.y+b.h > 720 || b.w < 240 || b.h < 32 {
			t.Fatal(b)
		}
	}
	for _, b := range []box{{22, 100, 260, 38}, {1050, 110, 155, 134}, riverTray, riverGuideBox} {
		if cropOverlap(riverFarmXPBox, b) > 0 {
			t.Fatal("farm XP collides with control", b)
		}
	}
}
