package desktop

import (
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverVisitorTalkUsesExactReachAndPreservesDoor(t *testing.T) {
	g := farmCheckGame()
	g.route = g.s.VisitorRoute()
	if err := g.prepareRiverFarmQAScene("visitor"); err != nil {
		t.Fatal(err)
	}
	if !g.aimedRiverVisitor() || !strings.Contains(g.msg, "Giếng ở") || g.s.Can != 1 {
		t.Fatal("visitor did not report well without refilling", g.msg)
	}
	aim := g.aim
	g.aim = aim.Add(10, 0)
	if g.aimedRiverVisitor() {
		t.Fatal("visitor captured E outside their cell")
	}
	g.aim, g.s.Player = aim, r.StarterPosition().Center()
	if g.aimedRiverVisitor() {
		t.Fatal("visitor captured E at range")
	}
	g.s.Minutes = 360
	door := g.s.Objects[0].Door()
	g.s.Player, g.dir, g.aim = door.Add(1, 0).Center(), r.At(-1, 0), door
	if g.aimedRiverVisitor() {
		t.Fatal("visitor stole door")
	}
	if err := g.stepRiver(riverInput{act: true}, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if g.s.Minutes != 360+r.Day {
		t.Fatal("E at occupied door did not retain sleep behavior", g.s.Minutes)
	}
}

func TestRiverVisitorTipUsesQueueAndCurrentWell(t *testing.T) {
	g := farmCheckGame()
	g.s.Can = 1
	g.s.Player = r.At(10, 10).Center()
	g.s.Objects[2].Foot = r.At(9, 15) // Well's door is exactly east.
	if got := g.riverVisitorTip(); !strings.Contains(got, "phía đông (~5 ô)") {
		t.Fatal("tip did not use moved well", got)
	}
	g.s.Economy.Bag[r.EggItem] = 2
	if !g.s.Ship(r.EggItem, 2) {
		t.Fatal("setup shipment")
	}
	before := g.s.Coins
	if got := g.riverVisitorTip(); !strings.Contains(got, "10 xu") || g.s.Coins != before || g.s.ShipQty(r.EggItem) != 2 {
		t.Fatal("shipment tip incorrect or mutated state", got)
	}
}

func TestRiverVisitorMotionUsesSamePoseAndFreezesPause(t *testing.T) {
	g := farmCheckGame()
	g.route = g.s.VisitorRoute()
	g.ui = &Game{}
	g.s.Minutes = 420
	g.s.Phase = 0
	g.s.Remaining = 100
	normal, ok := g.riverVisitorAnimation()
	if !ok || !normal.Walking {
		t.Fatal("expected active trip", normal)
	}
	pos, face, walk, present := g.riverVisitorPose()
	if !present || pos != normal.Position || face != normal.Facing || walk != normal.Walking {
		t.Fatal("interaction/render pose drift")
	}
	g.ui.reduced = true
	reduced, ok := g.riverVisitorAnimation()
	if !ok || reduced.Position != normal.Position || reduced.Facing != normal.Facing || !reduced.Walking || reduced.Column != 2 {
		t.Fatal("reduced motion moves actor", reduced)
	}
	g.ui.reduced = false
	if !g.riverHelpFrame(true, false) {
		t.Fatal("help didn't open")
	}
	for i := 0; i < 180; i++ {
		if !g.riverHelpFrame(false, false) {
			t.Fatal("help didn't consume frame")
		}
		if p, _ := g.riverVisitorAnimation(); p != normal {
			t.Fatal("paused actor moved", p)
		}
	}
	if !g.riverHelpFrame(true, false) {
		t.Fatal("help didn't close")
	}
	g.advanceRiverFrame()
	if p, _ := g.riverVisitorAnimation(); p.Position == normal.Position {
		t.Fatal("advance didn't move active actor")
	}
	g.s.Minutes = 572
	if p, _ := g.riverVisitorAnimation(); p.Walking {
		t.Fatal("home idle selected walk", p)
	}
	g.ui.reduced = true
	if p, _ := g.riverVisitorAnimation(); p.Walking || p.Column != 0 {
		t.Fatal("reduced idle wrong", p)
	}
}
