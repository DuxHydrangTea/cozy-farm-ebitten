package desktop

import (
	"fmt"
	"math"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

func TestMiningReceiptHUDComposedGeometry(t *testing.T) {
	for _, scene := range []string{"surface-mining-polish-pin-f8", "surface-mining-polish-pin-f8-reduced"} {
		t.Run(scene, func(t *testing.T) {
			g := farmCheckGame()
			g.ui = &Game{font: riverMetricsTestFont(t), riverMetrics: &riverTextMetrics{}}
			if err := g.prepareRiverFarmQAScene(scene); err != nil {
				t.Fatal(err)
			}
			pinned := false
			for _, o := range g.s.ResidentOffers() {
				pinned = pinned || o.Pinned
			}
			if !pinned || !g.mapPin.hasPin || g.riverMapPinBearing() == "" || !g.riverCollisionVisible() ||
				g.miningFeel.owner != g.s || g.miningFeel.receipt[0].count != 2 || g.miningFeel.receipt[1].count != 2 ||
				g.s.BagQty(r.StoneItem) != 2 || g.s.BagQty(r.OreItem) != 2 || g.s.Economy.TransactionSeq != 2 ||
				g.path != "" || g.residentOrders.open || g.farmPanel.open || g.mapOpen || !g.fishing.selected {
				t.Fatal("composition fixture did not actually display both committed receipts, pinned waypoint and F8")
			}
			if g.miningMotion() != (scene == "surface-mining-polish-pin-f8") {
				t.Fatal("incorrect reduced-motion fixture")
			}
			// Exact rectangles authored in drawRiverWaypointHUD,
			// drawRiverCollision and riverStatus; controls use their UI
			// layout directly, including the actual fishing button glow,
			// idle/status HUD and the mid-reel strip.
			reserved := []box{
				{1050, 250, 155, 48}, {1019, 312, 238, 103},
				{22, 20, 306, 70}, {972, 20, 285, 70},
				riverTray, riverGuideBox,
				riverWorldNoticeBounds(riverWorldNoticeY), riverSaveToastBounds(),
				fishControlInkBounds(fishFarmRodHUD), fishControlInkBounds(fishFarmModeHUD), fishStatusHUD, fishReelHUD,
			}
			for _, c := range g.controlsHUD() {
				reserved = append(reserved, c.b)
			}
			lw, lh := g.Layout(960, 600)
			for _, size := range [][2]int{{1280, 720}, {960, 600}} {
				scale := math.Min(float64(size[0])/float64(lw), float64(size[1])/float64(lh))
				ox, oy := (float64(size[0])-float64(lw)*scale)/2, (float64(size[1])-float64(lh)*scale)/2
				project := func(b box) box {
					// Conservative physical coverage includes fractional
					// pixels when Ebitengine scales and letterboxes.
					x, y := int(math.Floor(ox+float64(b.x)*scale)), int(math.Floor(oy+float64(b.y)*scale))
					right, bottom := int(math.Ceil(ox+float64(b.x+b.w)*scale)), int(math.Ceil(oy+float64(b.y+b.h)*scale))
					return box{x, y, right - x, bottom - y}
				}
				rows := [2]box{miningReceiptBounds(0), miningReceiptBounds(1)}
				if cropOverlap(project(rows[0]), project(rows[1])) != 0 {
					t.Fatal("receipt rows overlap")
				}
				for i, b := range rows {
					p := project(b)
					if p.x < 0 || p.y < 0 || p.x+p.w > size[0] || p.y+p.h > size[1] {
						t.Fatalf("receipt clipped at %v: %+v", size, p)
					}
					for _, q := range reserved {
						if cropOverlap(b, q) != 0 || cropOverlap(p, project(q)) != 0 {
							t.Fatalf("receipt %d overlaps HUD at %v: %+v vs %+v", i, size, p, project(q))
						}
					}
					// Upper bound of a single bag material; normal short
					// quantities are easier to read. Same font measurement
					// and fit rule as the production label.
					label := fmt.Sprintf("+%d %s", r.BagSlots*r.StackLimit, riverMiningReceiptItems[i].Name())
					fontSize := 18.
					width := float64(b.w - 42)
					if w := g.ui.measure(label, fontSize); w > width {
						fontSize *= width / w
					}
					tw, th := text.Measure(label, g.ui.labelFace(fontSize), 0)
					if tw > width+0.5 || th > float64(b.h-5) || fontSize*scale < 12 {
						t.Fatalf("longest receipt label illegible or clipped: %q scale=%.2f size=%.2f w=%.2f h=%.2f", label, scale, fontSize, tw, th)
					}
					t.Logf("%dx%d row %d %v, max label %q %.1fpx physical, width %.1f logical", size[0], size[1], i, p, label, fontSize*scale, tw)
				}
			}
		})
	}
}

func TestMiningReceiptFishingPendingModalSettlesWithoutReplay(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("fishing-pending"); err != nil {
		t.Fatal(err)
	}
	pending := g.fishQAView().Pending
	if pending == nil || g.fishing.panel != fishPanelCatch {
		t.Fatal("fixture has no real pending fish")
	}
	g.fishingPanelAction(fishChoiceLater, false, false)
	if err := g.fishQAStance(r.FishingLakePier); err != nil {
		t.Fatal(err)
	}
	if g.s.InTown() || g.fishing.selected {
		t.Fatal("travel failed to stow rod")
	}
	if err := g.runSurfaceMiningQA("surface-mining-polish-rapid"); err != nil {
		t.Fatal(err)
	}
	for g.swing != nil {
		if err := g.stepRiver(riverInput{}, 0, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	if g.miningFeel.receipt[0].count != 2 || g.miningFeel.receipt[1].count != 2 {
		t.Fatal("missing real mining receipts before modal")
	}
	g.fishingToggle()
	if g.fishing.panel != fishPanelCatch {
		t.Fatal("pending fish panel didn't open")
	}
	g.settleMiningUpdate(true)
	g.fishingPanelAction(fishChoiceLater, false, false)
	if g.miningFeel.impact != (riverMiningImpact{}) || g.miningFeel.receipt != ([2]riverMiningReceipt{}) || g.miningFeel.sequence != 2 ||
		g.s.BagQty(r.StoneItem) != 2 || g.s.BagQty(r.OreItem) != 2 || g.s.Economy.TransactionSeq != 2 || g.fishQAView().Pending == nil ||
		*g.fishQAView().Pending != *pending {
		t.Fatal("fishing modal replayed mining feedback or altered committed/pending rewards")
	}
}
