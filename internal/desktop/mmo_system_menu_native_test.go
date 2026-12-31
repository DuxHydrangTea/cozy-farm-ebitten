//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestMMOSystemMenuExplicitLogoutAndNeutral(t *testing.T) {
	var m mmoSystemMenu
	step := func(in mmoSystemInput, allowed bool) mmoSystemAction {
		in.ready = true
		return m.step(in, allowed)
	}
	quiet := func() { step(mmoSystemInput{quiet: true}, true) }
	click := func(hit int, allowed bool) mmoSystemAction {
		if a := step(mmoSystemInput{press: true, down: true, hit: hit}, allowed); a != mmoSystemNone {
			t.Fatal("action on press")
		}
		return step(mmoSystemInput{release: true, hit: hit}, allowed)
	}
	m.begin(false)
	if a := step(mmoSystemInput{escape: true, activate: true}, true); a != mmoSystemNone || !m.open {
		t.Fatal("opening edge closed/logged out")
	}
	quiet()
	if a := click(mmoSystemLeave, true); a != mmoSystemNone || !m.confirm || !m.neutral || m.focus != mmoSystemStay {
		t.Fatal("first click must only ask confirmation")
	}
	if a := step(mmoSystemInput{release: true, hit: mmoSystemLeave, activate: true}, true); a != mmoSystemNone {
		t.Fatal("old release escaped gate")
	}
	quiet()
	if a := step(mmoSystemInput{choose: true, activate: true}, true); a != mmoSystemNone {
		t.Fatal("simultaneous select/activate logged out")
	}
	if a := step(mmoSystemInput{escape: true, activate: true}, true); a != mmoSystemNone || m.confirm || !m.open {
		t.Fatal("Escape must go back")
	}
	quiet()
	if a := step(mmoSystemInput{escape: true}, true); a != mmoSystemNone || m.open || !m.blocks() {
		t.Fatal("close failed or leaked same frame")
	}
	if a := step(mmoSystemInput{press: true, down: true, hit: mmoSystemLeave}, true); a != mmoSystemNone || !m.blocks() {
		t.Fatal("held pointer leaked")
	}
	quiet()
	if m.blocks() {
		t.Fatal("neutral latch stuck")
	}

	m.begin(true)
	quiet()
	// Focus loss discards an armed confirmation; stale release cannot logout.
	step(mmoSystemInput{press: true, down: true, hit: mmoSystemLeave}, true)
	m.step(mmoSystemInput{ready: false}, true)
	step(mmoSystemInput{release: true, hit: mmoSystemLeave}, true)
	if !m.open || !m.neutral {
		t.Fatal("focus loss forgot the guard")
	}
	quiet()
	if a := click(mmoSystemLeave, false); a != mmoSystemNone || !m.confirm {
		t.Fatal("pending nonrecovery command canceled")
	}
	step(mmoSystemInput{press: true, down: true, hit: mmoSystemLeave}, true)
	if a := step(mmoSystemInput{hit: 0}, true); a != mmoSystemNone || m.pressed != 0 {
		t.Fatal("dragged-out release confirmed")
	}
	step(mmoSystemInput{press: true, down: true, hit: mmoSystemLeave}, true)
	if a := step(mmoSystemInput{hit: mmoSystemLeave}, true); a != mmoSystemLogout || m.open || !m.blocks() {
		t.Fatal("explicit press + physical release did not logout exactly once")
	}
	if a := step(mmoSystemInput{release: true, hit: mmoSystemLeave}, true); a != mmoSystemNone {
		t.Fatal("duplicate logout")
	}
}

func TestMMOSystemEscapeRoutesAndStateUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name   string
		setup  func(*mmoShell)
		verify func(*mmoShell) bool
	}{
		{"selected-tool", func(g *mmoShell) { g.commands.kind = protocol.CommandHarvest }, func(g *mmoShell) bool { return g.commands.kind == "" && !g.systemMenu.open }},
		{"idle-menu", func(g *mmoShell) {}, func(g *mmoShell) bool { return g.systemMenu.open && !g.systemMenu.confirm }},
		{"build-review", func(g *mmoShell) { g.building.open = true; g.building.review = &mmoBuildReview{} }, func(g *mmoShell) bool { return g.building.open && g.building.review == nil && !g.systemMenu.open }},
		{"build-panel", func(g *mmoShell) { g.building.open = true }, func(g *mmoShell) bool { return !g.building.open && !g.systemMenu.open }},
		{"product-review", func(g *mmoShell) { g.productive.open = true; g.productive.review = &mmoProductiveReview{} }, func(g *mmoShell) bool { return g.productive.open && g.productive.review == nil && !g.systemMenu.open }},
		{"shipping-review", func(g *mmoShell) { g.shipping.open = true; g.shipping.armed = true }, func(g *mmoShell) bool { return g.shipping.open && !g.shipping.armed && !g.systemMenu.open }},
		{"shipping-panel", func(g *mmoShell) { g.shipping.open = true }, func(g *mmoShell) bool { return !g.shipping.open && !g.systemMenu.open }},
		{"map-reading", func(g *mmoShell) { g.farmMap.phase = "reading" }, func(g *mmoShell) bool {
			return g.farmMap.phase == "reading" && g.farmMap.abandoned && !g.systemMenu.open
		}},
		{"help", func(g *mmoShell) { g.helpUI.open = true }, func(g *mmoShell) bool { return !g.helpUI.open && g.helpUI.releaseBlocked && !g.systemMenu.open }},
		{"town-review", func(g *mmoShell) { g.townShop.open = true; g.townShop.review = &mmoTownTradeReview{} }, func(g *mmoShell) bool { return g.townShop.open && g.townShop.review == nil && !g.systemMenu.open }},
		{"indoor", func(g *mmoShell) { g.indoor.mode = "room" }, func(g *mmoShell) bool { return g.indoor.mode == "room" && g.systemMenu.open }},
		{"town", func(g *mmoShell) { g.town.mode = "recover_join" }, func(g *mmoShell) bool { return g.town.mode == "recover_join" && g.systemMenu.open }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, m, original := makeMMOCommandQA(t)
			g.commands.kind = ""
			owner := g.commandOwner()
			req := protocol.CommandRequest{Type: protocol.CommandHarvest, ExpectedRevision: 1}
			g.tracker.begin(owner, req, client.ModeFarm, nil)
			g.tracker.interrupt(owner)
			g.commands.retry = &req
			token := g.auth.AccessToken
			epoch := g.sessionEpoch
			tc.setup(g)
			g.handleMMOSystemEscape(time.Now())
			actual, _ := json.Marshal(g.preview.s)
			if !tc.verify(g) || g.auth.AccessToken != token || g.sessionEpoch != epoch || g.pending != nil || len(m.requests) != 0 || !bytes.Equal(actual, original) || g.commands.retry == nil || !g.tracker.unresolved(owner) || g.tracker.pending(owner).request.Type != req.Type || !g.systemMenu.blocks() {
				t.Fatalf("unexpected route: menu=%+v auth=%t pending=%t state=%t", g.systemMenu, g.auth.AccessToken == token, g.pending != nil, bytes.Equal(actual, original))
			}
		})
	}
}
