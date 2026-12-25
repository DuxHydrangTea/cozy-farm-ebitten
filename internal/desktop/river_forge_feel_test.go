package desktop

import (
	"path/filepath"
	"reflect"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestForgePolishRapidIndependentReceiptsAndReopen(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1}
	if err := g.prepareRiverFarmQAScene("forge-polish-rapid"); err != nil {
		t.Fatal(err)
	}
	s := g.s
	q := g.forge.receipts
	if q[0].sequence != 1 || q[1].sequence != 2 || q[0].age != 10 || q[1].age != 0 ||
		q[0].paid != (r.ToolUpgradePrice{Coins: 120, Wood: 10, Ore: 4}) || q[1].paid != q[0].paid ||
		s.ToolUpgrades.Axe != 1 || s.ToolUpgrades.Hoe != 1 {
		t.Fatalf("no simultaneous exact receipts after two different actual purchases: %+v", q)
	}
	for range forgeReceiptLife - 10 {
		g.forge.advanceReceipts()
	}
	if g.forge.receipts[0].visible() || !g.forge.receipts[1].visible() {
		t.Fatal("receipts did not age independently")
	}
	p := filepath.Join(t.TempDir(), "river.json")
	if err := save.SaveRiver(p, s); err != nil {
		t.Fatal(err)
	}
	s, err := save.OpenRiver(p)
	if err != nil {
		t.Fatal(err)
	}
	g = &riverGame{s: s, moving: -1}
	if !g.openForge() || g.forge.receipts != ([2]riverForgeReceipt{}) ||
		s.ToolUpgrades.Axe != 1 || s.ToolUpgrades.Hoe != 1 || s.Economy.TransactionSeq != 2 ||
		s.Coins != 10 || s.Wood != 5 || s.BagQty(r.OreItem) != 0 {
		t.Fatal("reopen lost paid upgrades or replayed successful purchase")
	}
}

func TestForgePolishNoReceiptForCancelStaleOrDuplicate(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1}
	if err := g.prepareRiverFarmQAScene("forge-review"); err != nil {
		t.Fatal(err)
	}
	s := g.s
	g.forgeActivate() // safe default is Back, not Buy
	g.forgeReview()
	g.forgeMove(1)
	s.Economy.Bag[r.OreItem]-- // invalidate the current ticket, though still enough for a new one
	if g.forgeActivate() || g.forge.receipts != ([2]riverForgeReceipt{}) || s.Economy.TransactionSeq != 0 {
		t.Fatal("cancel or stale ticket emitted a receipt")
	}
	g.forgeReview()
	b := forgeBoxes[forgeConfirm]
	click := func(down, up bool) bool { return g.forgePointer(b.x+1, b.y+1, down, up) }
	if click(true, false) || g.forge.pressed != forgeConfirm || g.forge.receipts != ([2]riverForgeReceipt{}) {
		t.Fatal("mouse press paid before release")
	}
	if !click(false, true) || click(false, true) || g.forge.receipts[0].sequence != 1 ||
		g.forge.receipts[1] != (riverForgeReceipt{}) || s.Economy.TransactionSeq != 1 {
		t.Fatal("confirmation release omitted or duplicated receipt")
	}
	g.forgeBack()
	if !g.openForge() || g.forge.receipts != ([2]riverForgeReceipt{}) {
		t.Fatal("opening a new panel replayed a receipt")
	}
}

func TestForgePolishSettlesSaveOverlayAndReducedMotion(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1, ui: &Game{}}
	if err := g.prepareRiverFarmQAScene("forge-polish-rapid"); err != nil {
		t.Fatal(err)
	}
	g.forge.pressed = forgeClose
	if g.forgePressDip(true, forgeClose) != 2 {
		t.Fatal("missing normal press feedback")
	}
	g.ui.reduced = true
	if g.forgePressDip(true, forgeClose) != 0 || !g.forge.receipts[0].visible() || !g.forge.receipts[1].visible() {
		t.Fatal("reduced motion must retain static receipt markers")
	}
	minute, frame, seq := g.s.Minutes, g.frame, g.s.Economy.TransactionSeq
	g.saveExit.open = true
	g.settleForgeOverlay()
	g.saveExit.open = false
	if g.forge.receipts[0].visible() || g.forge.receipts[1].visible() || g.forge.receipts[0].sequence != 1 ||
		g.forge.receipts[1].sequence != 2 || g.s.Minutes != minute || g.frame != frame || g.s.Economy.TransactionSeq != seq ||
		g.s.Coins != 10 || g.s.Wood != 5 || g.s.BagQty(r.OreItem) != 0 {
		t.Fatal("save overlay replayed feedback or changed gameplay")
	}
}

// Keyboard and standard D-pad/A normalize to the same live input commands.
// Mouse uses unchanged logical hitboxes; no physical controller claimed.
func TestForgePolishLiveInputModes(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		for _, mode := range []string{"mouse", "keyboard", "pad"} {
			name := mode
			if reduced {
				name += "-reduced"
			}
			t.Run(name, func(t *testing.T) {
				g := &riverGame{s: r.New(), moving: -1, ui: &Game{reduced: reduced}}
				if err := g.prepareRiverFarmQAScene("forge-shop"); err != nil {
					t.Fatal(err)
				}
				step := func(in riverForgeInput) bool { in.focused = true; return g.stepForgeInput(in) }
				click := func(id int) bool {
					b := forgeBoxes[id]
					x, y := b.x+b.w/2, b.y+b.h/2
					if step(riverForgeInput{x: x, y: y, down: true}) {
						t.Fatal("press paid")
					}
					return step(riverForgeInput{x: x, y: y, up: true})
				}
				review := func() {
					if mode == "mouse" {
						click(forgeReview)
					} else {
						step(riverForgeInput{activate: true})
					}
				}
				confirm := func() bool {
					if mode == "mouse" {
						return click(forgeConfirm)
					}
					step(riverForgeInput{next: true})
					return step(riverForgeInput{activate: true})
				}
				review()
				if g.forge.ticket == nil {
					t.Fatal("missing review")
				}
				step(riverForgeInput{cancel: true})
				if g.forge.ticket != nil || g.forge.receipts != ([2]riverForgeReceipt{}) {
					t.Fatal("cancel receipt")
				}
				// Full slots are not a reason to block a pure debit; but stale, insufficient
				// Ore ticket must fail without leaving a false success receipt.
				for _, crop := range r.Crops() {
					for _, id := range []r.FarmItem{r.SeedItem(crop), r.ProduceItem(crop)} {
						if g.s.BagSpace(r.OreItem).UsedSlots < r.BagSlots && g.s.BagQty(id) == 0 {
							g.s.Economy.Bag[id] = 1
						}
					}
				}
				if g.s.BagSpace(r.OreItem).UsedSlots != r.BagSlots {
					t.Fatal("bag not full")
				}
				review()
				g.s.Economy.Bag[r.OreItem] = 3
				if confirm() || g.forge.receipts != ([2]riverForgeReceipt{}) || g.s.Economy.TransactionSeq != 0 {
					t.Fatal("stale/full bag charged")
				}
				g.s.Economy.Bag[r.OreItem] = 8
				review()
				if !confirm() || g.forge.receipts[0].sequence != 1 || g.s.Coins != 130 || g.s.Wood != 15 || g.s.BagQty(r.OreItem) != 4 || g.s.BagSpace(r.OreItem).UsedSlots != r.BagSlots {
					t.Fatal("fresh full bag debit failed")
				}
				if g.s.ToolUpgrades.Axe != 1 || g.forge.receipts[1].visible() {
					t.Fatal("wrong receipt")
				}
				// Input during modal cannot move or cast. Select the other tool, begin
				// a fresh review, then focus loss discards it and settles the real receipt.
				before := g.s.Player
				g.stepTown(riverInput{dx: 1, act: true}, false)
				if g.s.Player != before || !g.townModalOpen() || !g.fishingOtherModal() {
					t.Fatal("forge input leaked")
				}
				if mode == "mouse" {
					click(forgeHoe)
				} else {
					step(riverForgeInput{next: true})
				}
				review()
				ticket := g.forge.ticket
				if ticket == nil {
					t.Fatal("missing hoe review")
				}
				b := forgeBoxes[forgeConfirm]
				step(riverForgeInput{x: b.x + 1, y: b.y + 1, down: true})
				if g.stepForgeInput(riverForgeInput{}) || g.forge.ticket != nil || g.forge.receipts[0].visible() {
					t.Fatal("focus loss did not settle")
				}
				if step(riverForgeInput{x: b.x + 1, y: b.y + 1, up: true}) {
					t.Fatal("focus resumed stale release")
				}
				if _, err := g.s.CommitForgeUpgrade(ticket); err == nil {
					t.Fatal("cancelled quote committed")
				}
				review()
				if !confirm() || g.forge.receipts[1].sequence != 2 || g.s.Coins != 10 || g.s.Wood != 5 || g.s.BagQty(r.OreItem) != 0 {
					t.Fatal("fresh second purchase")
				}
				if err := g.updateTown(&riverSaveFrame{handled: true}); err != nil || g.forge.receipts[1].visible() || g.forge.receipts[1].sequence != 2 {
					t.Fatal("F5 replayed successful feedback", err)
				}
				if g.s.Economy.TransactionSeq != 2 || g.s.ToolUpgrades != (r.ToolProgress{Axe: 1, Hoe: 1}) {
					t.Fatal("extra or missing debit")
				}
			})
		}
	}
}

func TestForgePolishLayoutAndReducedScene(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1, ui: &Game{font: riverMetricsTestFont(t)}}
	if err := g.prepareRiverFarmQAScene("forge-polish-reduced"); err != nil {
		t.Fatal(err)
	}
	if !g.ui.reduced || !g.forge.receipts[0].visible() || !g.forge.receipts[1].visible() {
		t.Fatal("reduced scene lost receipts")
	}
	panel := box{300, 102, 680, 478}
	// Both active control sets are exclusive, and receipt text/marker cannot
	// obscure fixed interaction zones. Layout is the actual logical 1280x720.
	for _, controls := range [][]int{{forgeAxe, forgeHoe, forgeClose, forgeReview}, {forgeCancel, forgeConfirm}} {
		for i, id := range controls {
			b := forgeBoxes[id]
			if cropOverlap(panel, b) != b.w*b.h {
				t.Fatal("button outside panel", id)
			}
			for _, other := range controls[i+1:] {
				if cropOverlap(b, forgeBoxes[other]) != 0 {
					t.Fatal("controls overlap", id, other)
				}
			}
			if cropOverlap(b, forgeReceiptLine) != 0 || cropOverlap(b, forgeStatusLine) != 0 {
				t.Fatal("receipt covers button", id)
			}
		}
	}
	for i, t0 := range forgeTools {
		card := forgeBoxes[forgeAxe+i]
		badge := forgeReceiptBadge(card)
		icon := box{card.x + 19, card.y + 22, 32, 32}
		label := box{card.x + 66, card.y + 12, int(g.ui.measure(t0.name, 22)) + 2, 28}
		tier := box{card.x + 67, card.y + 43, int(g.ui.measure("Cấp 1", 16)) + 2, 21}
		if cropOverlap(card, badge) != badge.w*badge.h || cropOverlap(icon, badge) != 0 || cropOverlap(label, badge) != 0 || cropOverlap(tier, badge) != 0 || g.ui.measure("+1 cấp", 14) > float64(badge.w-8) {
			t.Fatal("badge clips actual card content", i)
		}
	}
	if cropOverlap(forgeReceiptLine, forgeStatusLine) != 0 || g.ui.measure(g.forge.receipts[1].label(), 16) > float64(forgeReceiptLine.w) {
		t.Fatal("payment text overlaps or clips")
	}
	for _, size := range [][2]float64{{1280, 720}, {960, 600}} {
		scale := min(size[0]/1280, size[1]/720)
		dx, dy := (size[0]-1280*scale)/2, (size[1]-720*scale)/2
		for _, b := range []box{panel, forgeBoxes[forgeAxe], forgeBoxes[forgeHoe], forgeBoxes[forgeClose], forgeBoxes[forgeReview], forgeBoxes[forgeCancel], forgeBoxes[forgeConfirm], forgeReceiptBadge(forgeBoxes[forgeAxe]), forgeReceiptBadge(forgeBoxes[forgeHoe]), forgeReceiptLine, forgeStatusLine} {
			if float64(b.x)*scale+dx < 0 || float64(b.x+b.w)*scale+dx > size[0] || float64(b.y)*scale+dy < 0 || float64(b.y+b.h)*scale+dy > size[1] {
				t.Fatal("viewport clipping", size, b)
			}
		}
		if 16*scale < 12 || 14*scale < 10.5 {
			t.Fatal("receipt text unusable", size)
		}
	}
}

// Market escrow and the public fishing guide remain independent of forge
// feedback. Only the active modal owns a world interaction; a real market
// deposit is not reverted or charged again when entering/leaving the forge.
func TestForgePolishMarketAndFishingGuideIsolation(t *testing.T) {
	g := marketQA(t, "market-stall-stock")
	s := g.s
	stall := s.PlayerMarketView()
	seq := s.Economy.TransactionSeq
	marketPos := s.Player
	if !g.townModalOpen() || g.marketPanel.mode != r.MarketStallMode {
		t.Fatal("missing market panel")
	}
	s.Player = r.At(34, 40).Center()
	if g.openForge() {
		t.Fatal("forge overlapped active market")
	}
	g.closePlayerMarket()
	s.Coins, s.Wood = 250, 25
	s.Economy.Bag[r.OreItem] = 8
	if !g.openForge() {
		t.Fatal("forge failed after market close")
	}
	g.forgeReview()
	g.forgeMove(1)
	if !g.forgeActivate() || g.forge.receipts[0].sequence != seq+1 {
		t.Fatal("forge commit")
	}
	if !reflect.DeepEqual(stall, s.PlayerMarketView()) {
		t.Fatal("forge changed escrow")
	}
	s.Player = marketPos
	g.stepTown(riverInput{act: true}, false)
	if g.marketPanel.mode != 0 || g.forge.owner != s {
		t.Fatal("market interaction leaked through forge")
	}
	if err := g.fishQAPublicPondRoad(); err != nil {
		t.Fatal(err)
	}
	view, rod := g.fishingStatus()
	if _, ok := g.fishingGuideSpot(view, rod); ok {
		t.Fatal("fishing guide leaked through modal")
	}
	g.stepTown(riverInput{fishRaw: riverFishingRawInput{Keyboard: true}}, false)
	if g.fishingModal() {
		t.Fatal("rod input leaked through modal")
	}
	g.forgeBack()
	if _, ok := g.fishingGuideSpot(view, rod); !ok {
		t.Fatal("closing forge failed to restore existing public guide")
	}
	s.Player = marketPos
	g.stepTown(riverInput{act: true}, false)
	if g.marketPanel.mode != r.MarketStallMode || !reflect.DeepEqual(stall, s.PlayerMarketView()) || s.Economy.TransactionSeq != seq+1 {
		t.Fatal("market reopened with duplicated ledger")
	}
}
