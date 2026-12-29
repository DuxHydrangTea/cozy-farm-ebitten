//go:build !js

package desktop

import (
	"encoding/json"
	"testing"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMOXPSnapshotInstallAndReconnectSilent(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	install := func(total int64, revision int64) {
		t.Helper()
		f := m.farm
		f.FarmID = g.auth.FarmID
		f.Revision = revision
		s, err := decodeMMOFarm(f)
		if err != nil {
			t.Fatal(err)
		}
		s.TotalXP = total
		f.Snapshot, err = json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		loaded := client.Loaded{Profile: client.Profile{Account: g.auth.Account, FarmID: g.auth.FarmID, AppearanceID: protocol.DefaultAppearanceKey}, Farm: f}
		if !g.installMMOSnapshot(loaded, s) {
			t.Fatal(g.notice)
		}
	}
	g.preview.s.TotalXP = 99
	g.preview.observeRiverXP()
	install(100, 2)
	g.preview.observeRiverXP()
	if h := g.preview.xpHUD; h.notice != riverXPNoticeTicks || h.value.level != 2 {
		t.Fatal("foreground level-up not shown", h)
	}
	install(100, 2)
	g.preview.observeRiverXP()
	if h := g.preview.xpHUD; h.notice != riverXPNoticeTicks-1 {
		t.Fatal("replayed snapshot restarted toast", h)
	}
	g.hideMMOPreview()
	install(710, 3)
	g.preview.observeRiverXP()
	if h := g.preview.xpHUD; h.notice != 0 || h.value.level != 5 || h.value.total != 710 {
		t.Fatal("reconnect replayed level-up", h)
	}
	g.resetSession()
	g.auth = m.a
	g.auth.Account.ID = "xp-other"
	g.auth.FarmID = "xp-other-farm"
	g.cachedPreview = &riverGame{s: r.New()}
	g.cachedPreview.xpHUD.observe(100)
	install(3360, 1)
	g.preview.observeRiverXP()
	if h := g.preview.xpHUD; h.notice != 0 || h.value.level != 10 || h.value.total != 3360 {
		t.Fatal("new owner inherited toast", h)
	}
}
