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
