package desktop

import (
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/quests"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
)

func questTestGame(t *testing.T, npc int) *Game {
	t.Helper()
	s := farm.New()
	s.Area, s.Clock = farm.Town, 140
	p := town.Positions(s.Day, s.Clock)[npc]
	s.Player = world.Vec{X: p.X, Y: p.Y + 20}
	g := &Game{state: s, w: 960, h: 600}
	if target := g.nearTarget(); target.Kind != "npc" || target.Index != npc {
		t.Fatalf("fixture not in reach of %s: %+v", town.Name(npc), target)
	}
	return g
}

func questTestStep(t *testing.T, g *Game, i input) {
	t.Helper()
	if err := g.step(i); err != nil {
		t.Fatal(err)
	}
}

func TestQuestOpensFromWorldAndAcceptsThenDeliversOnSeparateEdges(t *testing.T) {
	g := questTestGame(t, town.Mira)
	g.state.Inv[farm.Wheat] = 4
	coins := g.state.Coins
	questTestStep(t, g, input{slot: -1, interact: true, confirm: true})
	if g.menu != neighbor || !g.questsView.open || g.questsView.row != 0 ||
		g.state.Quests[town.Mira][0].Status != quests.Offered {
		t.Fatalf("fresh world interaction should open, not accept: %+v %+v", g.questsView, g.state.Quests)
	}
	questTestStep(t, g, input{slot: -1, confirm: true})
	if offered := g.questPaint(); offered.action != questAccept {
		t.Fatalf("unexpected offer: %+v", offered)
	}
	questTestStep(t, g, input{slot: -1, confirm: true})
	if g.state.Quests[town.Mira][0].Status != quests.Offered {
		t.Fatal("holding the opener must not accept")
	}
	questTestStep(t, g, input{slot: -1, ok: true, interact: true, padHeld: true})
	if q := g.state.Quests[town.Mira][0]; q.Status != quests.Active || q.Deadline != g.state.Day+1 {
		t.Fatalf("fresh acceptance should quote an inclusive deadline: %+v", q)
	}
	if g.state.Inv[farm.Wheat] != 4 || g.state.Coins != coins {
		t.Fatal("acceptance must not transfer goods or coins")
	}
	questTestStep(t, g, input{slot: -1, ok: true})
	if g.state.Inv[farm.Wheat] != 4 {
		t.Fatal("a stale accept frame must not turn into a delivery")
	}
	if delivered := g.questPaint(); delivered.action != questDeliver {
		t.Fatalf("expected a deliverable order: %+v", delivered)
	}
	questTestStep(t, g, input{slot: -1, padHeld: true})
	if g.state.Quests[town.Mira][0].Status != quests.Active {
		t.Fatal("holding A must not deliver")
	}
	questTestStep(t, g, input{slot: -1, ok: true, interact: true, padHeld: true})
	g.questPaint()
	questTestStep(t, g, input{slot: -1, ok: true})
	if g.state.Quests[town.Mira][0].Status != quests.Complete || g.state.Inv[farm.Wheat] != 2 || g.state.Coins != coins+30 {
		t.Fatal("delivery should take 2 wheat and pay 30 coins exactly once")
	}
	questTestStep(t, g, input{slot: -1, back: true, ok: true})
	if g.menu != playing || g.questsView.open || g.state.Coins != coins+30 {
		t.Fatal("back must take precedence and return to world")
	}
}

func TestQuestRejectsMouseWhenSelectionQuoteBagOrReachChanges(t *testing.T) {
	g := questTestGame(t, town.Theo)
	g.w = 840
	g.state.Quests.Refresh(g.state.Day, g.state.Level)
	g.state.Inv[farm.Egg] = 9
	coins := g.state.Coins
	oldPos := g.state.Player
	questTestStep(t, g, input{slot: -1, interact: true})
	b := questBoxes(g.w)
	press := input{slot: -1, click: true, mouseHold: true, mx: b.apply.x + 1, my: b.apply.y + 1}
	release := input{slot: -1, release: true, mx: press.mx, my: press.my}
	g.questPaint()
	questTestStep(t, g, input{slot: -1, down: true, ok: true})
	if g.questsView.row != 1 || g.state.Quests[town.Theo][0].Status != quests.Offered ||
		g.state.Quests[town.Theo][1].Status != quests.Offered {
		t.Fatal("selection+confirmation must consume selection only")
	}
	g.questPaint()
	questTestStep(t, g, press)
	// A legitimate newly presented quote must not inherit an older press.
	g.state.Inv[farm.Egg]--
	g.questPaint()
	questTestStep(t, g, release)
	if g.state.Quests[town.Theo][1].Status != quests.Offered {
		t.Fatal("changed bag readout must invalidate a pending press")
	}
	g.questPaint()
	questTestStep(t, g, press)
	g.questClear()
	g.questPaint()
	questTestStep(t, g, release)
	if g.state.Quests[town.Theo][1].Status != quests.Offered {
		t.Fatal("focus/layout invalidation must clear a pending press")
	}
	g.questPaint()
	questTestStep(t, g, press)
	questTestStep(t, g, release)
	g.questPaint()
	if g.state.Quests[town.Theo][1].Status != quests.Active {
		t.Fatal("matching button press/release must accept")
	}
	questTestStep(t, g, press)
	g.state.Player = world.GateTown
	questTestStep(t, g, release)
	if g.state.Quests[town.Theo][1].Status != quests.Active || g.state.Inv[farm.Egg] != 8 ||
		g.state.Coins != coins {
		t.Fatal("out-of-reach release must not deliver")
	}
	g.state.Player = oldPos
	g.questPaint()
	questTestStep(t, g, press)
	questTestStep(t, g, input{slot: -1, release: true, mx: b.panel.x + 14, my: b.panel.y + 10})
	questTestStep(t, g, release)
	if g.state.Quests[town.Theo][1].Status != quests.Active {
		t.Fatal("a canceled drag must not subsequently deliver")
	}
	g.questPaint()
	questTestStep(t, g, press)
	questTestStep(t, g, release)
	if g.state.Quests[town.Theo][1].Status != quests.Complete || g.state.Inv[farm.Egg] != 3 ||
		g.state.Coins != coins+150 {
		t.Fatal("matching release should deliver exactly 5 eggs for 150 coins")
	}
}

func TestQuestShowsStockAndDeadlineBlockersWithoutChangingState(t *testing.T) {
	g := questTestGame(t, town.Mira)
	g.vi = true
	g.state.Quests.Refresh(g.state.Day, g.state.Level)
	if !g.state.Quests.Accept(town.Mira, 0, g.state.Day) {
		t.Fatal("setup could not accept")
	}
	g.state.Stash[farm.Wheat] = 12
	questTestStep(t, g, input{slot: -1, interact: true})
	g.questPaint()
	if q := g.questLive(); q.action != questNoAction || q.delivery != quests.BagShort || g.questHint(q) != "Hãy mang đủ hàng trong túi." {
		t.Fatalf("chest goods must not be available for delivery: %+v", q)
	}
	base := g.state
	questTestStep(t, g, input{slot: -1, ok: true})
	if g.state != base {
		t.Fatal("blocked delivery mutated state")
	}
	g.state.Inv[farm.Wheat], g.state.Coins = 2, 1000000000
	if q := g.questPaint(); q.action != questNoAction || q.delivery != quests.PouchFull {
		t.Fatalf("would overflow pouch: %+v", q)
	}
	g.state.Coins = 0
	g.state.Day = g.state.Quests[town.Mira][0].Deadline
	if q := g.questPaint(); q.action != questDeliver {
		t.Fatalf("deadline is inclusive: %+v", q)
	}
	g.state.Day++
	g.state.Quests.Refresh(g.state.Day, g.state.Level)
	if q := g.questPaint(); q.action != questNoAction || q.delivery != quests.Late {
		t.Fatalf("expired order should remain visible without actions: %+v", q)
	}
	g.state.Day = farm.LastDay
	g.state.Quests.Refresh(g.state.Day, g.state.Level)
	if q := g.questPaint(); q.action != questNoAction || g.questHint(q) != "Ngày cuối không nhận đơn mới." {
		t.Fatalf("final-day offer must be visibly disabled: %+v", q)
	}
	questTestStep(t, g, input{slot: -1, lang: true})
	if g.vi || g.questsView.painted {
		t.Fatal("language switch must invalidate displayed confirmation")
	}
}

func TestQuestControlsInsideCompactAndWideViewport(t *testing.T) {
	for _, width := range []int{840, 960, 1440} {
		b := questBoxes(width)
		for _, control := range []struct {
			r   box
			hit int
		}{
			{b.back, questBackHit}, {b.apply, questApplyHit}, {b.rows[0], questRow1Hit}, {b.rows[1], questRow2Hit},
		} {
			r := control.r
			if r.w < 40 || r.h < 28 || !b.panel.contains(r.x, r.y) || !b.panel.contains(r.x+r.w-1, r.y+r.h-1) ||
				b.hit(r.x, r.y) != control.hit || b.hit(r.x+r.w-1, r.y+r.h-1) != control.hit {
				t.Errorf("width %d: unusable target %+v", width, control)
			}
		}
	}
}
