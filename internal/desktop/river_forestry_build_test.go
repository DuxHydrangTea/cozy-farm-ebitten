package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func testForestSpot(t *testing.T, g *riverGame, req r.TreeActionRequest) r.Cell {
	t.Helper()
	for row := 70; row <= 93; row++ {
		for col := 108; col <= 136; col++ {
			req.ToCell = r.At(row, col)
			if _, err := g.s.QuoteTreeAction(req); err == nil {
				return req.ToCell
			}
		}
	}
	t.Fatal("no valid site")
	return r.Cell{}
}
func TestForestryBuildTypedPlacementReturnMoveAndCancellation(t *testing.T) {
	g := farmCheckGame()
	g.build = true
	g.selectForestryRow(0)
	if g.s.TreeStock("tree.oak") != 0 {
		t.Fatal("fresh stock")
	}
	g.s.Forestry = &r.ForestryState{Stock: map[string]int{"tree.oak": 2}}
	g.s.Version = r.ForestrySaveVersion
	g.aim = testForestSpot(t, g, r.TreeActionRequest{Action: r.TreePlace, Species: "tree.oak"})
	p := g.aim
	g.construction(riverInput{use: true}, 0, 0)
	if g.s.TreeStock("tree.oak") != 2 || g.forestryBuild.ticket == nil {
		t.Fatal("first press spent or didn't quote")
	}
	g.construction(riverInput{use: true}, 0, 0)
	if g.s.TreeStock("tree.oak") != 2 {
		t.Fatal("same-frame repeat")
	}
	g.frame++
	g.construction(riverInput{use: true}, 0, 0)
	v, ok := g.s.TreeViewAt(p)
	if !ok || g.s.TreeStock("tree.oak") != 1 {
		t.Fatal("typed place")
	}
	g.frame++
	g.construction(riverInput{move: true}, 0, 0)
	if g.forestryBuild.moving.ID != v.ID {
		t.Fatal("move target")
	}
	g.aim = testForestSpot(t, g, r.TreeActionRequest{Action: r.TreeMove, TreeID: v.ID, Species: v.Species, FromCell: p})
	newCell := g.aim
	g.construction(riverInput{use: true}, 0, 0)
	if _, ok := g.s.TreeViewAt(p); !ok {
		t.Fatal("first move input mutated")
	}
	g.frame++
	g.construction(riverInput{use: true}, 0, 0)
	moved, ok := g.s.TreeViewAt(newCell)
	if !ok || moved.ID != v.ID || moved.MatureDawn != v.MatureDawn {
		t.Fatal("move lost tree identity")
	}
	g.frame++
	g.construction(riverInput{remove: true}, 0, 0)
	if g.s.TreeStock("tree.oak") != 1 {
		t.Fatal("first return mutated")
	}
	g.settleForestryBuild(false)
	if g.forestryBuild.ticket != nil || g.forestryBuild.active {
		t.Fatal("focus loss didn't cancel")
	}
	g.selectForestryRow(0)
	g.frame++
	g.construction(riverInput{remove: true}, 0, 0)
	g.frame++
	g.construction(riverInput{remove: true}, 0, 0)
	if g.s.TreeStock("tree.oak") != 2 {
		t.Fatal("eligible return")
	}
	if _, ok := g.s.TreeViewAt(newCell); ok {
		t.Fatal("returned tree still placed")
	}
	for _, o := range g.s.Objects {
		if o.IsTree() && o.PlantedTree == nil {
			g.aim = o.Foot
			g.construction(riverInput{move: true}, 0, 0)
			g.construction(riverInput{remove: true}, 0, 0)
			if g.s.Index(o.Foot) < 0 {
				t.Fatal("natural tree changed")
			}
			break
		}
	}
}
func TestForestryBuildCatalogMouseRows(t *testing.T) {
	g := farmCheckGame()
	g.build = true
	g.selectForestryRow(0)
	for i := 0; i < 3; i++ {
		y := 160 + 55*i + 20
		var in riverInput
		g.routeMouse(&in, 100, y, true, true, false)
		g.routeMouse(&in, 100, y, false, false, true)
		if g.forestryBuild.row != i || in.use {
			t.Fatal("wrong mouse row or leaked placement")
		}
	}
}

func TestForestryBuildSaveCancelsArmedActionAndRejectsGenericMoveMode(t *testing.T) {
	g := farmCheckGame()
	g.build = true
	g.selectForestryRow(0)
	g.s.Forestry = &r.ForestryState{Stock: map[string]int{"tree.oak": 1}}
	g.s.Version = r.ForestrySaveVersion
	g.aim = testForestSpot(t, g, r.TreeActionRequest{Action: r.TreePlace, Species: "tree.oak"})
	g.construction(riverInput{use: true}, 0, 0)
	ticket := g.forestryBuild.ticket
	if ticket == nil {
		t.Fatal("missing ticket")
	}
	g.pressedHUD, g.armedHUD, g.held = 1, rhMove, 1
	g.mouseWorld = true
	if !g.interruptForestryBuild() || g.forestryBuild.active || g.pressedHUD != 0 || g.armedHUD != 0 || g.held != 0 || g.mouseWorld {
		t.Fatal("save did not clear armed tree input")
	}
	if _, err := g.s.CommitTreeAction(ticket); err == nil || g.s.TreeStock("tree.oak") != 1 {
		t.Fatal("save left purchasable ticket")
	}
	g.moving = 0
	g.selectForestryRow(0)
	if g.forestryBuild.active {
		t.Fatal("tree mode hijacked generic building move")
	}
}

func TestForestryBuildMouseReturnRearmKeepsQuote(t *testing.T) {
	g := farmCheckGame()
	g.build = true
	g.selectForestryRow(0)
	g.s.Forestry = &r.ForestryState{Stock: map[string]int{"tree.oak": 1}}
	g.s.Version = r.ForestrySaveVersion
	at := testForestSpot(t, g, r.TreeActionRequest{Action: r.TreePlace, Species: "tree.oak"})
	treeIntegrationPlace(t, g, at)
	// Mouse presses use the same HUD router as Update. Aim changes manually
	// stand in for pointer transformation; full canvas input requires render QA.
	arm := func() {
		t.Helper()
		var in riverInput
		g.routeMouse(&in, 700, 675, true, true, false)
		g.pointer = false
		g.aim = at.Add(1, 0) // facing cell while the cursor is over the HUD
		g.construction(in, 0, 0)
		g.routeMouse(&in, 700, 675, false, false, true)
		g.construction(in, 0, 0)
		if g.armedHUD != rhRemove {
			t.Fatal("remove arm lost")
		}
	}
	target := func() {
		t.Helper()
		var in riverInput
		g.routeMouse(&in, 550, 300, true, true, false)
		if !in.remove || in.use {
			t.Fatal("target click didn't dispatch remove")
		}
		g.aim = at
		g.pointer = true
		g.construction(in, 0, 0)
		g.routeMouse(&riverInput{}, 550, 300, false, false, true)
	}
	arm()
	target()
	if g.forestryBuild.ticket == nil || g.s.TreeStock("tree.oak") != 0 {
		t.Fatal("first mouse action lost quote or mutated")
	}
	g.frame++
	arm()
	if g.forestryBuild.ticket == nil {
		t.Fatal("returning to HUD lost quote")
	}
	g.frame++
	target()
	if g.forestryBuild.ticket != nil || g.s.TreeStock("tree.oak") != 1 {
		t.Fatal("repeated mouse action failed")
	}
}
