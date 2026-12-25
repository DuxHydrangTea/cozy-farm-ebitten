package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"errors"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"math"
	"testing"
)

func TestKitchenPlayableScenes(t *testing.T) {
	for _, scene := range []string{"kitchen-locked", "kitchen-book", "kitchen-preview", "kitchen-working", "kitchen-ready", "kitchen-full", "kitchen-collected", "kitchen-map", "kitchen-order", "kitchen-confirm-order"} {
		t.Run(scene, func(t *testing.T) {
			g := farmCheckGame()
			if err := g.prepareRiverFarmQAScene(scene); err != nil {
				t.Fatal(err)
			}
			if err := g.s.ValidateEconomy(); err != nil {
				t.Fatal(err)
			}
			if scene == "kitchen-locked" && g.s.ResidentMet(r.KitchenChef) {
				t.Fatal("locked panel granted meeting")
			}
			if scene == "kitchen-full" {
				if _, err := g.s.PreviewKitchenCollect(g.s.KitchenJobs()[0].ID); !errors.Is(err, r.ErrEconomyCapacity) {
					t.Fatal("full bag accepted", err)
				}
			}
			for i, a := range g.kitchenButtons() {
				if a.b.y+a.b.h+2 >= marketReceiptY || a.b.x < 116 || a.b.x+a.b.w > 1162 {
					t.Fatal("button clips", a)
				}
				for _, b := range g.kitchenButtons()[i+1:] {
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
func TestKitchenFreshConfirmationAfterFailedSave(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("kitchen-preview"); err != nil {
		t.Fatal(err)
	}
	seq := g.s.Economy.TransactionSeq
	var x, y int
	for _, b := range g.kitchenButtons() {
		if b.id == kitchenConfirm {
			x, y = b.b.x+b.b.w/2, b.b.y+b.b.h/2
		}
	}
	g.kitchenPointer(x, y, true, false)
	g.path = "synthetic-kitchen"
	_, closing, err := g.beginRiverSaveFrame(false, true, func(string, *r.State) error { return errors.New("blocked") })
	if err != nil || !closing || !g.saveExit.open {
		t.Fatal("failed close fixture")
	}
	if err = g.Update(); err != nil {
		t.Fatal(err)
	}
	g.stepRiverSaveExit(riverSaveExitInput{cancel: true})
	g.kitchenPointer(x, y, false, true)
	if g.s.Economy.TransactionSeq != seq || g.kitchenPanel.ticket != nil || len(g.s.KitchenJobs()) != 0 {
		t.Fatal("stale press committed")
	}
	g.kitchenActivate(kitchenStart)
	g.kitchenPointer(x, y, true, false)
	g.kitchenPointer(x, y, false, true)
	if g.s.Economy.TransactionSeq != seq+1 || len(g.s.KitchenJobs()) != 1 {
		t.Fatal("fresh press failed")
	}
}

func TestKitchenIngredientLabelNoDuplication(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("kitchen-book"); err != nil {
		t.Fatal(err)
	}
	g.kitchenActivate(kitchenBatch5)
	for _, button := range g.kitchenButtons() {
		if button.id == kitchenChoice {
			if button.label != "Trứng ×10 · Có 30" {
				t.Fatalf("ingredient label: %q", button.label)
			}
			return
		}
	}
	t.Fatal("missing ingredient label")
}
