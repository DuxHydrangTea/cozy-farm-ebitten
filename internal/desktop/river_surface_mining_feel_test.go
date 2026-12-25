package desktop

import (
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
		name        string
		open, close func(*riverGame)
	}
	for _, m := range []modal{
		{"bag", func(g *riverGame) { g.openRiverBag() }, func(g *riverGame) { g.closeRiverInventory("") }},
		{"map", func(g *riverGame) { g.showRiverMap() }, func(g *riverGame) { g.closeRiverMap() }},
		{"help", func(g *riverGame) { g.riverHelpFrame(true, false) }, func(g *riverGame) { g.riverHelpFrame(true, false) }},
		{"crop", func(g *riverGame) {
			if !g.tryOpenCropPicker(true) {
				t.Fatal("crop not opened")
			}
		}, func(g *riverGame) { g.closeCropPicker() }},
		{"farm", func(g *riverGame) { g.openFarmPanel(farmShipping, -1) }, func(g *riverGame) { g.farmPanel.open = false }},
		{"save exit", func(g *riverGame) { g.saveExit.open = true; g.settleMiningModal() }, func(g *riverGame) { g.saveExit.open = false }},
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
			minute, frame, coins, wood, seq := g.s.Minutes, g.frame, g.s.Coins, g.s.Wood, g.s.Economy.TransactionSeq
			m.open(g)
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
