package desktop

import (
	"io/fs"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestMiningPolishRapidMixedReceiptsAndReopen(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1}
	if err := g.prepareRiverFarmQAScene("surface-mining-polish-rapid"); err != nil {
		t.Fatal(err)
	}
	f := &g.miningFeel
	if f.owner != g.s || f.sequence != 2 || f.receipt[0].count != 2 || f.receipt[1].count != 2 ||
		f.receipt[0].age <= f.receipt[1].age || f.impact.item != r.OreItem || f.impact.remaining != 0 {
		t.Fatalf("missing separate committed receipts: %+v", f)
	}
	p := filepath.Join(t.TempDir(), "river.json")
	if err := save.SaveRiver(p, g.s); err != nil {
		t.Fatal(err)
	}
	s, err := save.OpenRiver(p)
	if err != nil {
		t.Fatal(err)
	}
	opened := &riverGame{s: s, moving: -1}
	if err := opened.stepRiver(riverInput{}, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if s.BagQty(r.StoneItem) != 2 || s.BagQty(r.OreItem) != 2 || s.Economy.TransactionSeq != 2 ||
		opened.miningFeel != (riverMiningFeel{}) {
		t.Fatal("reopen lost reward or replayed feedback")
	}
	for range miningReceiptLife {
		if err := g.stepRiver(riverInput{}, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	if f.receipt != ([2]riverMiningReceipt{}) || f.impact != (riverMiningImpact{}) {
		t.Fatal("feedback kept running after expiry")
	}
}

func TestMiningPolishDamageCancelAndFullBag(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1}
	if err := g.prepareRiverFarmQAScene("surface-mining-hit"); err != nil {
		t.Fatal(err)
	}
	n, ok := g.s.SurfaceResourceAt(r.At(64, 98))
	if !ok || g.miningFeel.impact.remaining != n.Remaining || g.miningRecoil(n) == 0 ||
		g.s.Fits(n.Anchor.Center()) || g.miningFeel.receipt != ([2]riverMiningReceipt{}) {
		t.Fatal("damage must affect only impact feedback and actual node hits")
	}
	full := &riverGame{s: r.New(), moving: -1}
	if err := full.prepareRiverFarmQAScene("surface-mining-full"); err != nil {
		t.Fatal(err)
	}
	if full.miningFeel.impact != (riverMiningImpact{}) || full.miningFeel.receipt != ([2]riverMiningReceipt{}) ||
		full.s.Economy.TransactionSeq != 0 {
		t.Fatal("blocked reward created success feedback")
	}
	g = &riverGame{s: r.New(), moving: -1}
	if err := g.prepareRiverFarmQAScene("surface-mining-ready"); err != nil {
		t.Fatal(err)
	}
	step := func(in riverInput) {
		t.Helper()
		if err := g.stepRiver(in, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	step(riverInput{use: true})
	for range poseTicks - 1 {
		step(riverInput{})
	}
	step(riverInput{cancel: true})
	if g.miningFeel.impact != (riverMiningImpact{}) || g.swing != nil || g.s.Economy.TransactionSeq != 0 {
		t.Fatal("canceled strike emitted success")
	}
}

func TestMiningReceiptDeduplicatesAndAggregatesOneMaterial(t *testing.T) {
	s := r.New()
	n, ok := s.SurfaceResourceAt(r.At(64, 98))
	if !ok {
		t.Fatal("no ore")
	}
	n.Remaining = 1
	var f riverMiningFeel
	f.struck(s, n)
	tx := r.EconomyTransaction{Outputs: []r.ItemAmount{{Item: n.Item, Quantity: n.Quantity}}, EventKind: r.EventItemObtained, SourceID: n.ID}
	e := r.EconomyEvent{Sequence: 3, Transaction: tx}
	f.collected(s, n, e)
	f.collected(s, n, e)
	e.Sequence++
	f.collected(s, n, e)
	e.Sequence++
	e.Transaction.SourceID = "unrelated"
	f.collected(s, n, e)
	if f.receipt[1].count != 2*n.Quantity || f.receipt[0].count != 0 || f.sequence != 4 {
		t.Fatalf("bad ore subtotal or duplicate: %+v", f)
	}
	f.advance(r.New())
	if f != (riverMiningFeel{}) {
		t.Fatal("replacement state retained old receipt")
	}
}

func TestMiningPolishModalSettlesAndKeepsSequence(t *testing.T) {
	type modal struct {
		name  string
		open  func(*testing.T, *riverGame, int)
		close func(*riverGame)
	}
	for _, m := range []modal{
		{"bag", func(_ *testing.T, g *riverGame, _ int) { g.openRiverBag() }, func(g *riverGame) { g.closeRiverInventory("") }},
		{"map", func(_ *testing.T, g *riverGame, _ int) { g.showRiverMap() }, func(g *riverGame) { g.closeRiverMap() }},
		{"help", func(_ *testing.T, g *riverGame, _ int) { g.riverHelpFrame(true, false) }, func(g *riverGame) { g.riverHelpFrame(true, false) }},
		{"crop", func(t *testing.T, g *riverGame, _ int) {
			if !g.tryOpenCropPicker(true) {
				t.Fatal("crop not opened")
			}
		}, func(g *riverGame) { g.closeCropPicker() }},
		{"shipping", func(_ *testing.T, g *riverGame, _ int) { g.openFarmPanel(farmShipping, -1) }, func(g *riverGame) { g.farmActivate(fClose) }},
		{"jobs", func(t *testing.T, g *riverGame, mill int) {
			g.openFarmPanel(farmWorkshop, mill)
			farmClick(t, g, fTimedToggle)
			if !g.farmPanel.timedOpen {
				t.Fatal("jobs not opened")
			}
		}, func(g *riverGame) { g.farmActivate(fClose) }},
	} {
		t.Run(m.name, func(t *testing.T) {
			g := &riverGame{s: r.New(), moving: -1}
			if err := g.prepareRiverFarmQAScene("surface-mining-polish-rapid"); err != nil {
				t.Fatal(err)
			}
			// Settle the swing via real gameplay; the receipt is still live.
			for g.swing != nil {
				if err := g.stepRiver(riverInput{}, 0, 0, false); err != nil {
					t.Fatal(err)
				}
			}
			if g.miningFeel.receipt[1].count != 2 {
				t.Fatal("setup lost receipt")
			}
			mill := -1
			if m.name == "jobs" {
				g.s.Stock[r.Mill] = 1
				for row := 53; row <= 76 && mill < 0; row++ {
					for col := 72; col <= 121; col++ {
						o := r.Object{Kind: r.Mill, Foot: r.At(row, col)}
						if g.s.Fits(o.Door().Center()) && g.s.Place(o, -1, false) == "" && g.s.Place(o, -1, true) == "" {
							mill = g.s.Index(o.Foot)
							g.s.Player = o.Door().Center()
							break
						}
					}
				}
				if mill < 0 {
					t.Fatal("fixture could not place workshop")
				}
			}
			minute, frame, coins, wood, seq := g.s.Minutes, g.frame, g.s.Coins, g.s.Wood, g.s.Economy.TransactionSeq
			m.open(t, g, mill)
			m.close(g)
			if g.miningFeel.impact != (riverMiningImpact{}) || g.miningFeel.receipt != ([2]riverMiningReceipt{}) ||
				g.miningFeel.sequence != seq || g.s.Minutes != minute || g.frame != frame || g.s.Coins != coins || g.s.Wood != wood ||
				g.s.Economy.TransactionSeq != seq || g.s.BagQty(r.OreItem) != 2 || g.s.BagQty(r.StoneItem) != 2 {
				t.Fatal("modal changed gameplay or replayed feedback")
			}
		})
	}
}

func TestMiningPolishReducedMotionPreservesStaticFacts(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1, ui: &Game{}}
	if err := g.prepareRiverFarmQAScene("surface-mining-hit"); err != nil {
		t.Fatal(err)
	}
	n, _ := g.s.SurfaceResourceAt(r.At(64, 98))
	normal := g.miningRecoil(n)
	if normal == 0 || !g.miningMotion() {
		t.Fatal("missing default impact")
	}
	impact := g.miningFeel.impact
	g.ui.reduced = true
	if g.miningRecoil(n) != 0 || g.miningMotion() || g.miningFeel.impact != impact || impact.remaining != n.Remaining {
		t.Fatal("reduced movement modified static remaining strike facts")
	}
	g = &riverGame{s: r.New(), moving: -1, ui: &Game{reduced: true}}
	if err := g.prepareRiverFarmQAScene("surface-mining-polish-rapid"); err != nil {
		t.Fatal(err)
	}
	if g.miningMotion() || g.miningFeel.receipt[0].count != 2 || g.miningFeel.receipt[1].count != 2 {
		t.Fatal("reduced motion lost actual pickup quantities")
	}
}

// Both save-exit entry paths run the same Update guard as the live game.
// Abandoned mouse releases must not restart Mine after Stay or Escape.
func TestMiningPolishSaveExitDoesNotReplay(t *testing.T) {
	for _, tc := range []struct {
		name        string
		failedClose bool
		resume      riverSaveExitInput
	}{
		{"failed-close-stay", true, riverSaveExitInput{confirm: true}},
		{"failed-close-escape", true, riverSaveExitInput{cancel: true}},
		{"bag-exit-stay", false, riverSaveExitInput{confirm: true}},
		{"bag-exit-escape", false, riverSaveExitInput{cancel: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &riverGame{s: r.New(), moving: -1}
			if err := g.prepareRiverFarmQAScene("surface-mining-polish-rapid"); err != nil {
				t.Fatal(err)
			}
			step := func(in riverInput) {
				t.Helper()
				if err := g.stepRiver(in, 0, 0, false); err != nil {
					t.Fatal(err)
				}
			}
			for g.swing != nil {
				step(riverInput{})
			}
			anchor := r.At(60, 88) // a fresh node, distinct from the rapid rewards
			node, ok := g.s.SurfaceResourceAt(anchor)
			if !ok || node.Remaining <= 1 || g.miningFeel.receipt[1].count != 2 {
				t.Fatal("fixture lacks fresh target or committed receipt")
			}
			g.s.Player = anchor.Add(1, 0).Center()
			g.follow.reset(g.s.Player)
			g.dir, g.tool, g.pointer = r.At(-1, 0), r.Clear, false
			mouse := func(press, down, release bool) {
				t.Helper()
				var in riverInput
				g.routeMouse(&in, 640, 460, press, down, release)
				step(in)
			}
			mouse(true, true, false)
			if !g.mouseWorld || g.held == 0 || g.swing != nil || g.aim != anchor {
				t.Fatal("fixture did not arm a mining gesture")
			}
			minute, tick, seq := g.s.Minutes, g.frame, g.s.Economy.TransactionSeq
			g.path = filepath.Join(t.TempDir(), "save.json")
			write := func(string, *r.State) error { return fs.ErrPermission }
			if tc.failedClose {
				_, closing, err := g.beginRiverSaveFrame(false, true, write)
				if !closing || err != nil || !g.saveExit.open || g.saveExit.failure != riverSaveExitPermission {
					t.Fatal("fixture failed to open failed-save exit", err)
				}
			} else {
				g.openRiverBag()
				g.invAction(invExit)
				if !g.saveExit.open || !g.saveExit.saveBeforeExit {
					t.Fatal("fixture failed to open bag exit")
				}
			}
			if err := g.Update(); err != nil {
				t.Fatal(err)
			}
			saveFirst := g.saveExit.saveBeforeExit
			exit := g.stepRiverSaveExit(tc.resume)
			if exit || g.saveExit.open {
				t.Fatal("resume unexpectedly exited")
			}
			if err := g.finishRiverSaveExit(exit, saveFirst, write); err != nil {
				t.Fatal(err)
			}
			if !tc.failedClose {
				g.closeRiverInventory("")
			}
			if g.s.Minutes != minute || g.frame != tick {
				t.Fatal("overlay stepped play")
			}
			mouse(false, false, true)
			after, _ := g.s.SurfaceResourceAt(anchor)
			if g.held != 0 || g.mouseWorld || g.swing != nil || after.Remaining != node.Remaining || g.s.Economy.TransactionSeq != seq ||
				g.miningFeel.sequence != seq || g.miningFeel.impact != (riverMiningImpact{}) ||
				g.miningFeel.receipt != ([2]riverMiningReceipt{}) || g.s.BagQty(r.StoneItem) != 2 || g.s.BagQty(r.OreItem) != 2 {
				t.Fatal("old release replayed mining feedback or changed gameplay")
			}
			mouse(true, true, false)
			mouse(false, false, true)
			if g.swing == nil || g.swing.mining.node.ID != node.ID {
				t.Fatal("fresh mouse gesture didn't queue Mine")
			}
			for range poseTicks {
				step(riverInput{})
			}
			after, _ = g.s.SurfaceResourceAt(anchor)
			if after.Remaining != node.Remaining-1 || g.miningFeel.impact.remaining != after.Remaining || g.s.Economy.TransactionSeq != seq {
				t.Fatal("fresh strike didn't hit exactly once")
			}
		})
	}
}

func TestMiningPolishFocusSettlesOnlyMining(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1}
	if err := g.prepareRiverFarmQAScene("surface-mining-polish-rapid"); err != nil {
		t.Fatal(err)
	}
	// Also verify a post-impact pose isn't reset; the credited reward stands.
	sw := g.swing
	g.settleMiningUpdate(false)
	g.settleMiningUpdate(true)
	if g.swing != sw || g.miningFeel.sequence != 2 || g.miningFeel.receipt != ([2]riverMiningReceipt{}) ||
		g.s.Economy.TransactionSeq != 2 || g.s.BagQty(r.StoneItem) != 2 || g.s.BagQty(r.OreItem) != 2 {
		t.Fatal("focus transition replayed or rolled back committed feedback")
	}

	g = &riverGame{s: r.New(), moving: -1}
	if err := g.prepareRiverFarmQAScene("surface-mining-ready"); err != nil {
		t.Fatal(err)
	}
	if err := g.stepRiver(riverInput{use: true}, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if g.swing == nil {
		t.Fatal("fixture didn't queue the pre-impact swing")
	}
	node := g.swing.mining.node
	g.settleMiningUpdate(false)
	g.settleMiningUpdate(true)
	for range poseTicks {
		if err := g.stepRiver(riverInput{}, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	after, _ := g.s.SurfaceResourceAt(node.Anchor)
	if g.swing != nil || after.Remaining != node.Remaining || g.miningFeel.impact != (riverMiningImpact{}) {
		t.Fatal("uncommitted impact crossed focus loss")
	}
	g.held, g.mouseWorld, g.aim = 1, true, r.At(-1, -1)
	g.swing = &toolSwing{} // legacy Clear does not carry a mining snapshot
	g.settleMiningUpdate(false)
	if g.held != 1 || !g.mouseWorld || g.swing == nil {
		t.Fatal("mining interruption altered an unrelated Clear input")
	}
}

// Every interrupted Clear gesture loses mining authorization, including
// a gesture that never aimed at a node until its stale release.
func TestMiningPolishDraggedGestureInterruption(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		focus, keyboard, neutral bool
	}{
		{"mouse-focus", true, false, false},
		{"mouse-neutral-focus", true, false, true},
		{"mouse-failed-close", false, false, false},
		{"mouse-neutral-failed-close", false, false, true},
		{"keyboard-or-pad-focus", true, true, false},
		{"keyboard-or-pad-neutral-focus", true, true, true},
		{"keyboard-or-pad-failed-close", false, true, false},
		{"keyboard-or-pad-neutral-failed-close", false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &riverGame{s: r.New(), moving: -1}
			if err := g.prepareRiverFarmQAScene("surface-mining-ready"); err != nil {
				t.Fatal(err)
			}
			anchor := g.aim
			node, ok := g.s.SurfaceResourceAt(anchor)
			if !ok {
				t.Fatal("fixture lacks mining target")
			}
			other := r.Locate(g.s.Player)
			if _, mining := g.s.SurfaceResourceAt(other); mining {
				t.Fatal("fixture player must be off a mining node")
			}
			step := func(p r.Cell, press, down, release bool) {
				t.Helper()
				var in riverInput
				mx, my := 0, 0
				if tc.keyboard {
					g.pointer = false
					if p == anchor {
						g.dir = r.At(-1, 0)
					} else {
						g.dir = r.At(0, 1)
					}
					in.use, in.down = press, down
				} else {
					cam := g.cameraPixels()
					mx, my = p.Col*32+16-cam.x, p.Row*32+16-cam.y
					if g.hitHUD(mx, my) != 0 {
						t.Fatal("fixture world point intersects HUD")
					}
					over, _ := g.routeMouse(&in, mx, my, press, down, release)
					g.routeRiverAim(in, mx, my, over, press, down, false)
				}
				if err := g.stepRiver(in, mx, my, false); err != nil {
					t.Fatal(err)
				}
			}
			if tc.neutral {
				step(other, true, true, false)
			} else {
				step(anchor, true, true, false)
				if g.held == 0 || g.aim != anchor || g.swing != nil {
					t.Fatal("fixture did not arm mining")
				}
				step(other, false, true, false)
			}
			if g.held == 0 || g.aim == anchor || g.swing != nil {
				t.Fatal("fixture did not drag off target while held")
			}
			if _, mining := g.s.SurfaceResourceAt(g.aim); mining {
				t.Fatal("fixture still aims at mining")
			}
			if tc.focus {
				g.settleMiningUpdate(false)
				g.settleMiningUpdate(false) // repeated loss must not grant permission
				g.settleMiningUpdate(true)
			} else {
				g.path = filepath.Join(t.TempDir(), "save.json")
				write := func(string, *r.State) error { return fs.ErrPermission }
				_, closing, err := g.beginRiverSaveFrame(false, true, write)
				if err != nil || !closing || !g.saveExit.open {
					t.Fatal("failed close fixture", err)
				}
				if err := g.Update(); err != nil {
					t.Fatal(err)
				}
				if g.stepRiverSaveExit(riverSaveExitInput{confirm: true}) || g.saveExit.open {
					t.Fatal("stay failed")
				}
			}
			step(anchor, false, false, true)
			for range poseTicks {
				if err := g.stepRiver(riverInput{}, 0, 0, false); err != nil {
					t.Fatal(err)
				}
			}
			now, _ := g.s.SurfaceResourceAt(anchor)
			if now.Remaining != node.Remaining || g.swing != nil || g.miningFeel.impact != (riverMiningImpact{}) || g.s.Economy.TransactionSeq != 0 {
				t.Fatalf("stale release hit node: %d -> %d", node.Remaining, now.Remaining)
			}
			step(anchor, true, true, false)
			step(anchor, false, false, true)
			if g.swing == nil {
				t.Fatal("fresh press didn't schedule strike")
			}
			for range poseTicks {
				if err := g.stepRiver(riverInput{}, 0, 0, false); err != nil {
					t.Fatal(err)
				}
			}
			now, _ = g.s.SurfaceResourceAt(anchor)
			if now.Remaining != node.Remaining-1 || g.s.Economy.TransactionSeq != 0 {
				t.Fatal("fresh press did not strike once")
			}
		})
	}
}

func TestMiningPolishLegacyClearHeldUnchanged(t *testing.T) {
	for _, kind := range []string{"rock", "tree"} {
		for _, saveExit := range []bool{false, true} {
			name := kind + "/focus"
			if saveExit {
				name = kind + "/failed-close"
			}
			t.Run(name, func(t *testing.T) {
				g := &riverGame{s: r.New(), moving: -1, tool: r.Clear}
				var target r.Cell
				found := false
				for _, object := range g.s.Objects {
					if kind == "rock" && object.Kind != r.Rock || kind == "tree" && !object.IsTree() {
						continue
					}
					for _, dir := range []r.Cell{r.At(-1, 0), r.At(1, 0), r.At(0, -1), r.At(0, 1)} {
						p := object.Foot.Add(-dir.Row, -dir.Col)
						if !g.s.Fits(p.Center()) {
							continue
						}
						g.s.Player = p.Center()
						for _, q := range g.s.Targets(r.Clear, object.Foot, dir, 0) {
							if q.Cell == object.Foot && q.Status == r.Ready {
								target, g.dir, found = object.Foot, dir, true
								break
							}
						}
						if found {
							break
						}
					}
					if found {
						break
					}
				}
				if !found {
					t.Fatal("fixture lacks accessible legacy object")
				}
				if _, mining := g.s.SurfaceResourceAt(target); mining {
					t.Fatal("fixture legacy object overlaps surface node")
				}
				g.follow.reset(g.s.Player)
				before := g.s.Objects[g.s.Index(target)]
				wood := g.s.Wood
				step := func(in riverInput) {
					t.Helper()
					if err := g.stepRiver(in, 0, 0, false); err != nil {
						t.Fatal(err)
					}
				}
				step(riverInput{use: true, down: true})
				if g.held == 0 || g.aim != target {
					t.Fatal("legacy gesture didn't arm")
				}
				held := g.held
				if saveExit {
					g.path = filepath.Join(t.TempDir(), "save.json")
					_, closing, err := g.beginRiverSaveFrame(false, true, func(string, *r.State) error { return fs.ErrPermission })
					if err != nil || !closing || !g.saveExit.open {
						t.Fatal("failed-close fixture", err)
					}
					if err := g.Update(); err != nil {
						t.Fatal(err)
					}
					if g.stepRiverSaveExit(riverSaveExitInput{confirm: true}) || g.saveExit.open {
						t.Fatal("stay failed")
					}
				} else {
					g.settleMiningUpdate(false)
					g.settleMiningUpdate(true)
				}
				if g.held != held {
					t.Fatal("unrelated Clear charge was invalidated")
				}
				step(riverInput{})
				if g.swing == nil || g.swing.mining.farm != nil {
					t.Fatal("legacy release did not schedule ordinary tool")
				}
				for range poseTicks {
					step(riverInput{})
				}
				i := g.s.Index(target)
				if kind == "rock" {
					if i >= 0 || g.s.Wood != wood+2 {
						t.Fatal("legacy rock didn't pay exactly +2 wood")
					}
				} else if i >= 0 && g.s.Objects[i].ChopDamage != before.ChopDamage+1 {
					t.Fatal("legacy tree did not receive exactly one cut")
				}
				if g.miningFeel.impact != (riverMiningImpact{}) || g.s.Economy.TransactionSeq != 0 {
					t.Fatal("legacy Clear created surface-mining feedback or B0 grant")
				}
			})
		}
	}
}
