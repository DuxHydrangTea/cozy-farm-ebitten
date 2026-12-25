package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	gf "cozyfarm.local/golang/internal/testfixture/garden"
	r "cozyfarm.local/golang/internal/world/river"
	"errors"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"math"
	"testing"
)

// The WIP A-only registry lacks the real board, so focused UI tests use the
// A team's synthetic fixture; when C is integrated, run with real authored map.
func activateGardenBoardForTest(t *testing.T) {
	t.Helper()
	for _, f := range rc.Active().Town.Fixtures {
		if f.ID == r.GardenBoardID {
			return
		}
	}
	gf.Activate(t)
}
func TestGardenBoardPlayableScenes(t *testing.T) {
	activateGardenBoardForTest(t)
	for _, scene := range []string{"garden-funding", "garden-preview", "garden-partial", "garden-construction", "garden-completed", "garden-claim-preview", "garden-claimed", "garden-full", "garden-map", "garden-inauguration"} {
		t.Run(scene, func(t *testing.T) {
			g := farmCheckGame()
			defer g.closeGardenBoard()
			if err := g.prepareRiverFarmQAScene(scene); err != nil {
				t.Fatal(err)
			}
			if err := g.s.Validate(); err != nil {
				t.Fatal(err)
			}
			v := g.s.CommunityGardenView()
			if g.s.CommunityGarden == nil {
				if g.s.Version != 2 {
					t.Fatal("preview or map changed version")
				}
			} else if g.s.Version != r.GardenSaveVersion {
				t.Fatal("durable garden missing v5")
			}
			switch scene {
			case "garden-funding", "garden-map":
				if g.s.CommunityGarden != nil || g.s.Economy.TransactionSeq != 0 {
					t.Fatal("view changed state")
				}
			case "garden-preview":
				if g.gardenBoard.donate == nil || g.s.CommunityGarden != nil || g.s.Wood != 30 {
					t.Fatal("preview consumed")
				}
			case "garden-partial":
				if v.Lines[0].Donated != 1 || g.s.Wood != 29 || g.s.Economy.TransactionSeq != 1 {
					t.Fatal(v)
				}
			case "garden-construction":
				if v.Phase != r.GardenConstruction || g.s.Wood != 10 || g.s.Coins != 80 || g.s.BagQty(r.StoneItem) != 2 || g.s.BagQty(r.ProduceItem(r.CropWheat)) != 2 || g.s.Economy.TransactionSeq != 4 {
					t.Fatal(v)
				}
			case "garden-completed":
				if v.Phase != r.GardenCompleted || !v.ClaimReady || !v.InaugurationPending || g.s.Economy.TransactionSeq != 4 {
					t.Fatal(v)
				}
			case "garden-claim-preview":
				if g.gardenBoard.claim == nil || g.s.Economy.TransactionSeq != 4 {
					t.Fatal("claim preview")
				}
			case "garden-claimed":
				if v.ClaimReady || g.s.Economy.TransactionSeq != 5 || g.s.BagQty(r.SeedItem(r.CropWheat)) != 15 {
					t.Fatal(v)
				}
			case "garden-inauguration":
				if v.InaugurationPending || g.s.Economy.TransactionSeq != 4 || g.gardenModal() {
					t.Fatal("inauguration receipt", v)
				}
			case "garden-full":
				if v.ClaimDisabled != r.GardenBagFull || !v.ClaimReady || v.CanCarry || g.s.Economy.TransactionSeq != 4 {
					t.Fatal(v)
				}
			}
			for i, a := range g.gardenButtons() {
				if a.b.y+a.b.h+2 >= marketReceiptY || a.b.x < 116 || a.b.x+a.b.w > 1162 {
					t.Fatal("clip", a)
				}
				for _, b := range g.gardenButtons()[i+1:] {
					if cropOverlap(a.b, b.b) != 0 {
						t.Fatal("overlap", a, b)
					}
				}
			}
			g.ui = &Game{font: riverMetricsTestFont(t), riverMetrics: &riverTextMetrics{}}
			for _, v := range [][2]int{{960, 600}, {1280, 720}} {
				scale := math.Min(float64(v[0])/1280, float64(v[1])/720)
				_, h := text.Measure(marketHelpText, g.ui.labelFace(marketHelpSize), 0)
				if (marketPanelBottom-5-marketHelpY-h)*scale < 8 {
					t.Fatal("footer clips", v)
				}
			}
		})
	}
}
func TestGardenBoardFreshConfirmCancelFocusAndFailedClose(t *testing.T) {
	activateGardenBoardForTest(t)
	g := farmCheckGame()
	defer g.closeGardenBoard()
	if err := g.prepareRiverFarmQAScene("garden-preview"); err != nil {
		t.Fatal(err)
	}
	if g.gardenBoard.focus != gardenCancel {
		t.Fatal("unsafe default")
	}
	seq := g.s.Economy.TransactionSeq
	wood := g.s.Wood
	assertUnchanged := func() {
		if g.gardenPreviewing() || g.s.Economy.TransactionSeq != seq || g.s.Wood != wood || g.s.CommunityGarden != nil {
			t.Fatal("stale gift")
		}
	}
	preview := func() {
		if err := g.gardenQAClick(gardenPreview); err != nil {
			t.Fatal(err)
		}
	}
	x, y := 800, 535
	g.stepGardenInput(riverCollectionInput{focused: true, viewport: [2]int{1280, 720}})
	g.stepGardenInput(riverCollectionInput{focused: true, press: true, down: true, x: x, y: y})
	g.stepGardenInput(riverCollectionInput{focused: false, down: true, x: x, y: y})
	g.stepGardenInput(riverCollectionInput{focused: true, release: true, x: x, y: y})
	assertUnchanged()
	preview()
	g.stepGardenInput(riverCollectionInput{focused: true})
	g.stepGardenInput(riverCollectionInput{focused: true, press: true, down: true, x: x, y: y})
	g.stepGardenInput(riverCollectionInput{focused: true, viewport: [2]int{960, 600}, down: true, x: x, y: y})
	g.stepGardenInput(riverCollectionInput{focused: true, release: true, x: x, y: y})
	assertUnchanged()
	preview()
	g.stepGardenInput(riverCollectionInput{focused: true})
	g.stepGardenInput(riverCollectionInput{focused: true, press: true, down: true, x: x, y: y})
	g.path = "synthetic-garden"
	_, closing, err := g.beginRiverSaveFrame(false, true, func(string, *r.State) error { return errors.New("blocked") })
	if err != nil || !closing || !g.saveExit.open {
		t.Fatal("failed close", err)
	}
	if err = g.Update(); err != nil {
		t.Fatal(err)
	}
	g.stepRiverSaveExit(riverSaveExitInput{cancel: true})
	g.stepGardenInput(riverCollectionInput{focused: true, release: true, x: x, y: y})
	assertUnchanged()
	preview()
	if err = g.gardenQAClick(gardenConfirm); err != nil {
		t.Fatal(err)
	}
	if g.s.Economy.TransactionSeq != seq+1 || g.s.CommunityGarden == nil {
		t.Fatal("fresh action")
	}
}
func TestGardenBoardClaimCooldownAndCap(t *testing.T) {
	activateGardenBoardForTest(t)
	g := farmCheckGame()
	defer g.closeGardenBoard()
	if err := g.prepareRiverFarmQAScene("garden-full"); err != nil {
		t.Fatal(err)
	}
	seq := g.s.Economy.TransactionSeq
	for _, b := range g.gardenButtons() {
		if b.id == gardenClaim && b.enabled {
			t.Fatal("full bag claim enabled")
		}
	}
	g.gardenActivate(gardenClaim)
	if g.gardenPreviewing() || g.s.Economy.TransactionSeq != seq {
		t.Fatal("full bag mutated")
	}
	g.s.Economy.Bag = map[r.FarmItem]int{r.StoneItem: (r.BagSlots - 1) * r.StackLimit}
	if err := g.gardenQAClick(gardenClaim); err != nil {
		t.Fatal(err)
	}
	if err := g.gardenQAClick(gardenConfirm); err != nil {
		t.Fatal(err)
	}
	day := g.s.EconomyClock().DawnDay
	if v := g.s.CommunityGardenView(); v.ClaimReady || v.NextClaimDawnDay != day+3 || g.s.BagQty(r.SeedItem(r.CropWheat)) != 3 {
		t.Fatal(v)
	}
	g.closeGardenBoard()
	g.s.Advance(2 * r.Day)
	if err := g.gardenQABoard(); err != nil {
		t.Fatal(err)
	}
	if g.s.CommunityGardenView().ClaimReady {
		t.Fatal("early second claim")
	}
	g.closeGardenBoard()
	g.s.Advance(r.Day)
	if err := g.gardenQABoard(); err != nil {
		t.Fatal(err)
	}
	if err := g.gardenQAClick(gardenClaim); err != nil {
		t.Fatal(err)
	}
	if err := g.gardenQAClick(gardenConfirm); err != nil {
		t.Fatal(err)
	}
	if g.s.Economy.TransactionSeq != seq+2 || g.s.BagQty(r.SeedItem(r.CropWheat)) != 6 {
		t.Fatal("second claim")
	}
}

func TestGardenInaugurationOnlyVisibleLiveWorld(t *testing.T) {
	g := farmCheckGame()
	defer g.closeGardenBoard()
	if err := g.prepareRiverFarmQAScene("garden-completed"); err != nil {
		t.Fatal(err)
	}
	seq, coins := g.s.Economy.TransactionSeq, g.s.Coins
	g.notice = 0
	g.observeGardenInauguration()
	if !g.s.CommunityGardenView().InaugurationPending {
		t.Fatal("board overlay consumed marker")
	}
	g.closeGardenBoard()
	g.mapOpen = true
	g.observeGardenInauguration()
	if !g.s.CommunityGardenView().InaugurationPending {
		t.Fatal("F4 consumed marker")
	}
	g.mapOpen = false
	if err := g.townQAWalk(r.TownExit()); err != nil {
		t.Fatal(err)
	}
	g.notice = 0
	g.observeGardenInauguration()
	if !g.s.CommunityGardenView().InaugurationPending {
		t.Fatal("offscreen marker consumed")
	}
	if err := g.gardenQABoard(); err != nil {
		t.Fatal(err)
	}
	g.closeGardenBoard()
	g.notice = 0
	g.observeGardenInauguration()
	if g.s.CommunityGardenView().InaugurationPending || g.notice <= 0 || g.s.Economy.TransactionSeq != seq || g.s.Coins != coins {
		t.Fatal("not one-shot genuine ceremony")
	}
	g.notice = 0
	g.observeGardenInauguration()
	if g.notice != 0 {
		t.Fatal("replayed ceremony")
	}
}

func TestGardenBoardKeyboardFocusQuantityAndOverallProgress(t *testing.T) {
	g := farmCheckGame()
	defer g.closeGardenBoard()
	if err := g.prepareRiverFarmQAScene("garden-funding"); err != nil {
		t.Fatal(err)
	}
	if g.gardenBoard.focus != gardenLine || g.gardenBoard.qty != 1 {
		t.Fatal("initial focus")
	}
	g.stepGardenInput(riverCollectionInput{focused: true, dx: 1})
	if g.gardenBoard.focus != gardenPlus {
		t.Fatal("right focus", g.gardenBoard.focus)
	}
	g.stepGardenInput(riverCollectionInput{focused: true, confirmTap: true, confirmDown: true})
	if g.gardenBoard.qty != 2 {
		t.Fatal("quantity increment")
	}
	g.stepGardenInput(riverCollectionInput{focused: true})
	g.stepGardenInput(riverCollectionInput{focused: true, dy: 1})
	if g.gardenBoard.focus != gardenPreview {
		t.Fatal("preview focus", g.gardenBoard.focus)
	}
	g.stepGardenInput(riverCollectionInput{focused: true, confirmTap: true, confirmDown: true})
	if g.gardenBoard.donate == nil || g.gardenBoard.focus != gardenCancel || g.gardenBoard.donate.Quote().Quantity != 2 {
		t.Fatal("unsafe confirm/quantity")
	}
	g.stepGardenInput(riverCollectionInput{focused: true, confirmDown: true})
	if g.s.CommunityGarden != nil {
		t.Fatal("held confirm mutated")
	}
	g.stepGardenInput(riverCollectionInput{focused: true})
	g.stepGardenInput(riverCollectionInput{focused: true, confirmTap: true})
	if g.gardenPreviewing() || g.s.CommunityGarden != nil {
		t.Fatal("default cancel")
	}
	if err := g.gardenQAClick(gardenLine); err != nil {
		t.Fatal(err)
	}
	if err := g.gardenQAClick(gardenMax); err != nil {
		t.Fatal(err)
	}
	if g.gardenBoard.qty != 20 {
		t.Fatal("max")
	}
	if err := g.gardenQAClick(gardenPreview); err != nil {
		t.Fatal(err)
	}
	if err := g.gardenQAClick(gardenConfirm); err != nil {
		t.Fatal(err)
	}
	if complete, ratio := gardenOverallProgress(g.s.CommunityGardenView()); complete != 1 || ratio != .25 {
		t.Fatal("equal material share", complete, ratio)
	}
}
