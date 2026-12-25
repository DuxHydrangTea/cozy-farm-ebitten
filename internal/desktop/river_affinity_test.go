package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"errors"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"math"
	"testing"
)

func TestAffinityPlayableScenes(t *testing.T) {
	for _, scene := range []string{"affinity-empty", "affinity-talk", "affinity-diary", "affinity-gift-list", "affinity-preview", "affinity-receipt", "affinity-story", "affinity-remote"} {
		t.Run(scene, func(t *testing.T) {
			g := farmCheckGame()
			defer g.closeAffinity(false)
			if err := g.prepareRiverFarmQAScene(scene); err != nil {
				t.Fatal(err)
			}
			if err := g.s.ValidateEconomy(); err != nil {
				t.Fatal(err)
			}
			switch scene {
			case "affinity-empty":
				if g.s.Economy.Affinity != nil {
					t.Fatal("diary grants meeting")
				}
			case "affinity-talk":
				if g.affinityNoticeID != "hoa" || g.s.ResidentAffinity("hoa", g.affinityTick()).Score != 1 || g.affinityModal() {
					t.Fatal("dialogue")
				}
			case "affinity-preview":
				if g.affinityPanel.ticket == nil || g.s.Economy.TransactionSeq != 0 {
					t.Fatal("preview mutated")
				}
			case "affinity-receipt":
				if g.s.ResidentAffinity("lien", g.affinityTick()).Score != 6 || g.s.Economy.TransactionSeq != 1 || g.affinityPanel.expression != "smile" {
					t.Fatal("gift receipt")
				}
			case "affinity-story":
				if v := g.s.ResidentAffinity("lien", g.affinityTick()); v.Score != 25 || !v.Stories[0].Seen || g.affinityPanel.mode != 2 {
					t.Fatal("real story", v)
				}
			case "affinity-remote":
				for _, b := range g.affinityButtons() {
					if b.id == affGift && b.enabled {
						t.Fatal("remote gift")
					}
				}
			}
			for i, a := range g.affinityButtons() {
				if a.b.y+a.b.h+2 >= marketReceiptY || a.b.x < 116 || a.b.x+a.b.w > 1162 {
					t.Fatal("clipped control", a)
				}
				for _, b := range g.affinityButtons()[i+1:] {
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
				if scale*18 < 13 {
					t.Fatal("text too small", v)
				}
			}
		})
	}
}
func TestAffinityModalFreshInputAfterFocusResizeAndFailedClose(t *testing.T) {
	g := farmCheckGame()
	defer g.closeAffinity(false)
	if err := g.prepareRiverFarmQAScene("affinity-preview"); err != nil {
		t.Fatal(err)
	}
	seq := g.s.Economy.TransactionSeq
	before := g.s.BagQty(r.ProduceItem(r.CropCarrot))
	x, y := 800, 535
	preview := func() {
		if err := g.affinityQAClick(affItem); err != nil {
			t.Fatal(err)
		}
		if g.affinityPanel.ticket == nil {
			t.Fatal("no ticket")
		}
	}
	assertUnchanged := func() {
		if g.s.Economy.TransactionSeq != seq || g.s.BagQty(r.ProduceItem(r.CropCarrot)) != before || g.affinityPanel.ticket != nil {
			t.Fatal("stale action committed")
		}
	}
	g.stepAffinityInput(riverCollectionInput{focused: true, viewport: [2]int{1280, 720}})
	g.stepAffinityInput(riverCollectionInput{focused: true, press: true, down: true, x: x, y: y})
	g.stepAffinityInput(riverCollectionInput{focused: false, down: true, x: x, y: y})
	g.stepAffinityInput(riverCollectionInput{focused: true, release: true, x: x, y: y})
	assertUnchanged()
	preview()
	g.stepAffinityInput(riverCollectionInput{focused: true})
	g.stepAffinityInput(riverCollectionInput{focused: true, press: true, down: true, x: x, y: y})
	g.stepAffinityInput(riverCollectionInput{focused: true, viewport: [2]int{960, 600}, down: true, x: x, y: y})
	g.stepAffinityInput(riverCollectionInput{focused: true, release: true, x: x, y: y})
	assertUnchanged()
	preview()
	g.stepAffinityInput(riverCollectionInput{focused: true})
	g.stepAffinityInput(riverCollectionInput{focused: true, press: true, down: true, x: x, y: y})
	g.path = "synthetic-affinity"
	_, closing, err := g.beginRiverSaveFrame(false, true, func(string, *r.State) error { return errors.New("blocked") })
	if err != nil || !closing || !g.saveExit.open {
		t.Fatal("failed close", err)
	}
	if err = g.Update(); err != nil {
		t.Fatal(err)
	}
	g.stepRiverSaveExit(riverSaveExitInput{cancel: true})
	g.stepAffinityInput(riverCollectionInput{focused: true, release: true, x: x, y: y})
	assertUnchanged()
	preview()
	if err = g.affinityQAClick(affConfirm); err != nil {
		t.Fatal(err)
	}
	if g.s.Economy.TransactionSeq != seq+1 {
		t.Fatal("fresh input rejected")
	}
}
func TestAffinityAllResidentWalkAndGreetTimeline(t *testing.T) {
	g := farmCheckGame()
	g.s.Minutes = 720
	g.s.Player = r.FarmTownGate().Center()
	if !g.travelTown() {
		t.Fatal("town")
	}
	for _, p := range r.AffinityProfiles() {
		if err := g.affinityQAMeet(p.ID); err != nil {
			t.Fatal(err)
		}
		if v := g.s.ResidentAffinity(p.ID, g.affinityTick()); !v.Met || v.Score != 1 {
			t.Fatal("wrong actor", v)
		}
	}
	if len(g.s.Economy.Affinity.Residents) != 8 || g.s.Economy.TransactionSeq != 0 {
		t.Fatal("timeline")
	}
}

func TestAffinityKeyboardFocusAndCancelDefault(t *testing.T) {
	g := farmCheckGame()
	defer g.closeAffinity(false)
	if err := g.prepareRiverFarmQAScene("affinity-diary"); err != nil {
		t.Fatal(err)
	}
	if g.affinityPanel.focus != affProfile || g.affinityID() != "lien" {
		t.Fatal("initial focus")
	}
	g.stepAffinityInput(riverCollectionInput{focused: true, dy: 1})
	if g.affinityID() != "hai" || g.affinityPanel.focus != affProfile+1 {
		t.Fatal("row navigation")
	}
	g.stepAffinityInput(riverCollectionInput{focused: true, dy: -1})
	g.stepAffinityInput(riverCollectionInput{focused: true, dx: 1})
	if g.affinityPanel.focus != affGift {
		t.Fatal("right to gift", g.affinityPanel.focus)
	}
	g.stepAffinityInput(riverCollectionInput{focused: true, confirmTap: true, confirmDown: true})
	if g.affinityPanel.mode != 1 || g.affinityPanel.focus != affBack {
		t.Fatal("gift menu")
	}
	g.stepAffinityInput(riverCollectionInput{focused: true})
	g.stepAffinityInput(riverCollectionInput{focused: true, dy: 1})
	if g.affinityPanel.focus < affItem || g.affinityPanel.focus >= affItem+affinityGiftPageSize {
		t.Fatal("gift focus", g.affinityPanel.focus)
	}
	g.stepAffinityInput(riverCollectionInput{focused: true, confirmTap: true, confirmDown: true})
	if g.affinityPanel.mode != 3 || g.affinityPanel.focus != affBack {
		t.Fatal("unsafe default")
	}
	g.stepAffinityInput(riverCollectionInput{focused: true, confirmDown: true})
	if g.s.Economy.TransactionSeq != 0 {
		t.Fatal("held confirm gave gift")
	}
	g.stepAffinityInput(riverCollectionInput{focused: true})
	g.stepAffinityInput(riverCollectionInput{focused: true, confirmTap: true})
	if g.affinityPanel.ticket != nil || g.s.Economy.TransactionSeq != 0 {
		t.Fatal("cancel default")
	}
}
