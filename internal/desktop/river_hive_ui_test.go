package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func hiveUISpot(t *testing.T, g *riverGame, req r.HiveActionRequest) r.Cell {
	t.Helper()
	for row := 70; row <= 93; row++ {
		for col := 108; col <= 136; col++ {
			req.ToCell = r.At(row, col)
			if _, err := g.s.QuoteHiveAction(req); err == nil {
				return req.ToCell
			}
		}
	}
	t.Fatal("no legal hive spot")
	return r.Cell{}
}
func hiveUITwo(g *riverGame, in riverInput) {
	g.construction(in, 0, 0)
	g.frame++
	g.construction(in, 0, 0)
	g.frame++
}
func TestHiveBuildBuyPlaceMoveReturnAndMouseRearm(t *testing.T) {
	g := farmCheckGame()
	g.build = true
	g.kind = r.Hive
	g.s.Coins = 1000
	g.construction(riverInput{buy: true}, 0, 0)
	if g.hiveBuild.ticket == nil || g.s.HiveStock() != 0 || g.s.Coins != 1000 {
		t.Fatal("buy preview mutated")
	}
	g.construction(riverInput{buy: true}, 0, 0)
	if g.s.Coins != 1000 {
		t.Fatal("same frame bought")
	}
	g.frame++
	g.construction(riverInput{buy: true}, 0, 0)
	g.frame++
	if g.s.Coins != 904 || g.s.HiveStock() != 1 {
		t.Fatal("buy failed")
	}
	at := hiveUISpot(t, g, r.HiveActionRequest{Action: r.HivePlace})
	g.aim = at
	hiveUITwo(g, riverInput{use: true})
	v, ok := g.s.HiveViewAt(at)
	if !ok || v.ID == 0 || g.s.HiveStock() != 0 {
		t.Fatal("place")
	}
	g.construction(riverInput{move: true}, 0, 0)
	if g.hiveBuild.moving.ID != v.ID {
		t.Fatal("move selection")
	}
	dst := hiveUISpot(t, g, r.HiveActionRequest{Action: r.HiveMove, HiveID: v.ID, FromCell: at})
	g.aim = dst
	hiveUITwo(g, riverInput{use: true})
	moved, ok := g.s.HiveViewAt(dst)
	if !ok || moved.ID != v.ID || moved.NextReadyMinute != v.NextReadyMinute {
		t.Fatal("identity/timer changed")
	}
	arm := func() {
		var in riverInput
		g.routeMouse(&in, 700, 675, true, true, false)
		g.aim = dst.Add(1, 0)
		g.pointer = false
		g.construction(in, 0, 0)
		g.routeMouse(&in, 700, 675, false, false, true)
		g.construction(in, 0, 0)
	}
	target := func() {
		var in riverInput
		g.routeMouse(&in, 550, 300, true, true, false)
		if !in.remove || in.use {
			t.Fatal("return click routed wrong")
		}
		g.aim = dst
		g.pointer = true
		g.construction(in, 0, 0)
		g.routeMouse(&riverInput{}, 550, 300, false, false, true)
	}
	arm()
	target()
	if g.hiveBuild.ticket == nil || g.s.HiveStock() != 0 {
		t.Fatal("return preview")
	}
	g.frame++
	arm()
	if g.hiveBuild.ticket == nil {
		t.Fatal("HUD rearm lost quote")
	}
	g.frame++
	target()
	if g.s.HiveStock() != 1 {
		t.Fatal("return not completed")
	}
	if _, ok := g.s.HiveViewAt(dst); ok {
		t.Fatal("returned hive still exists")
	}
	g.frame++
	g.construction(riverInput{buy: true}, 0, 0)
	g.settleHiveBuild(false)
	if g.hiveBuild.ticket != nil {
		t.Fatal("focus did not cancel")
	}
}
func TestHivePanelCancelAndUpgradeAtRealDoor(t *testing.T) {
	g := farmCheckGame()
	g.build = true
	g.kind = r.Hive
	g.s.Coins = 1000
	hiveUITwo(g, riverInput{buy: true})
	g.aim = hiveUISpot(t, g, r.HiveActionRequest{Action: r.HivePlace})
	hiveUITwo(g, riverInput{use: true})
	idx := g.s.Index(g.aim)
	g.build = false
	if g.s.Objects[idx].Kind != r.Hive {
		t.Fatal("missing hive")
	}
	g.s.Player = g.s.Objects[idx].Door().Center()
	g.dir = r.At(-1, 0)
	if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil || !g.hivePanel.open {
		t.Fatal("E at door did not open", err)
	}
	v, _ := g.hivePanelView()
	g.activateHivePanel(hiveUpgrade)
	if g.hivePanel.ticket == nil || g.hivePanel.focus != hiveCancel || g.s.Coins != 904 {
		t.Fatal("upgrade preview or unsafe default")
	}
	g.interruptHivePanel()
	if g.hivePanel.ticket != nil || g.s.Coins != 904 {
		t.Fatal("interruption mutated")
	}
	g.activateHivePanel(hiveUpgrade)
	g.activateHivePanel(hiveConfirm)
	upgraded, ok := g.hivePanelView()
	if !ok || upgraded.ID != v.ID || upgraded.Level != 2 || upgraded.Bees != 5 || upgraded.Capacity != 12 || g.s.Coins != 840 {
		t.Fatal("upgrade result", upgraded, g.s.Coins)
	}
	g.s.Advance(upgraded.NextReadyMinute - g.s.Minutes)
	v2, _ := g.hivePanelView()
	if v2.Honey <= 0 {
		t.Fatal("production")
	}
	g.activateHivePanel(hiveCollect)
	if g.hivePanel.ticket == nil || g.hivePanel.focus != hiveCancel || g.s.BagQty(r.HoneyItem) != 0 {
		t.Fatal("collect preview")
	}
	g.activateHivePanel(hiveConfirm)
	collected, ok := g.hivePanelView()
	if !ok || collected.Honey != 0 || g.s.BagQty(r.HoneyItem) != v2.Honey {
		t.Fatal("collect all")
	}
	g.closeHivePanel()
	// Reopen by actual camera-relative mouse hit routed to the same farm input.
	cam := g.cameraPixels()
	a := g.s.Objects[idx].Anchor()
	mx, my := int(2*a.X)-cam.x, int(2*a.Y)-cam.y
	var in riverInput
	over, _ := g.routeMouse(&in, mx, my, true, true, false)
	g.routeRiverAim(in, mx, my, over, true, true, false)
	if err := g.stepRiver(in, mx, my, false); err != nil || !g.hivePanel.open {
		t.Fatal("mouse click at hive did not open", err, mx, my)
	}
	g.closeHivePanel()
	if g.hivePanel.open {
		t.Fatal("close")
	}
}

func TestHiveLevelLegendUnitEconomy(t *testing.T) {
	s := r.New()
	s.Version = 11
	for _, tc := range []struct {
		level        int
		legacy, unit string
	}{
		{1, "Cấp 1: 3 ong / 8 mật", "Cấp 1: 3 ong / 80 mật"},
		{2, "Cấp 2: 5 ong / 12 mật", "Cấp 2: 5 ong / 120 mật"},
		{3, "Cấp 3: 7 ong / 18 mật", "Cấp 3: 7 ong / 180 mật"},
	} {
		s.UnitEconomy = false
		s.Version = 11
		if got := hiveLevelLegend(s, tc.level); got != tc.legacy {
			t.Fatalf("V11 level %d: %q", tc.level, got)
		}
		s.UnitEconomy = true
		s.Version = r.UnitEconomySaveVersion
		if got := hiveLevelLegend(s, tc.level); got != tc.unit {
			t.Fatalf("V12 level %d: %q", tc.level, got)
		}
	}
}
