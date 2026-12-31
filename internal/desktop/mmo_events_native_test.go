//go:build !js

package desktop

import (
	"testing"
	"time"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMOPresentationReplay(t *testing.T) {
	p := &riverGame{s: &r.State{}}
	g := mmoShell{
		mmoWorldView:    mmoWorldView{preview: p},
		mmoPresentation: mmoPresentation{notice: "ok"},
	}
	g.town.mode = "town"
	now := time.Unix(10, 0)
	p.observeRiverXP()
	p.s.TotalXP = 100000
	g.events.snapshot(p)
	g.flushPresentation(now)
	if p.xpHUD.notice != riverXPNoticeTicks || g.townHUDNotice.text != "ok" {
		t.Fatal("missing event")
	}
	g.events.snapshot(p)
	g.flushPresentation(now.Add(mmoTownNoticeDuration))
	if p.xpHUD.notice != riverXPNoticeTicks-1 || g.townHUDNotice.text != "" {
		t.Fatal("replayed notice")
	}
	g.events.snapshot(p)
	g.preview = &riverGame{s: &r.State{}}
	g.flushPresentation(now)
	if g.preview.xpHUD.seen || g.events.xp.preview != nil {
		t.Fatal("event survived preview change")
	}
}

func TestMMONoticeDelivery(t *testing.T) {
	var g mmoShell
	g.town.mode = "town"
	now := time.Unix(100, 0)
	for id := msgDynamic + 1; id < msgCount; id++ {
		spec := mmoNotices[id]
		if (id == msgClear) != (spec.format == "") || (id == msgClear) != (spec.kind == noticeClear) {
			t.Fatalf("missing template %d", id)
		}
	}
	g.notify(msgCooldown)
	g.notify(msgHarvestCount, 100)
	n := g.events.notice
	if !n.pending || n.id != msgHarvestCount || n.kind != noticeReceipt || g.notice != "Server đã thu +100 nông sản vào túi." || n.text != g.notice || g.townHUDNotice.text != "" {
		t.Fatal("receipt publication", n)
	}
	g.flushPresentation(now)
	if g.townHUDNotice.text != n.text || g.events.notice.pending {
		t.Fatal("coalesced delivery")
	}
	now = now.Add(mmoTownNoticeDuration)
	g.notify(msgClear)
	g.notify(msgHarvestCount, 100)
	g.flushPresentation(now)
	if g.townHUDNotice.text != "" {
		t.Fatal("duplicate receipt extended its expiry")
	}
	g.notify(msgClear)
	g.flushPresentation(now)
	g.notify(msgHarvestCount, 100)
	g.flushPresentation(now)
	if g.townHUDNotice.text != n.text || g.townHUDNotice.status(true, true, true) != "Đang xác minh lệnh cũ" {
		t.Fatal("retry priority or rearm")
	}
	g.town.mode = ""
	g.notifyText(noticeHint, "review")
	g.flushPresentation(now)
	if g.townHUDNotice.text != "" || g.notice != "review" {
		t.Fatal("farm routing")
	}
	g.town.mode = "town"
	g.flushPresentation(now)
	if g.townHUDNotice.text != "review" {
		t.Fatal("missing notice on entry")
	}
}
