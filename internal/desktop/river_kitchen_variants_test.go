package desktop

import (
	"errors"
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestKitchenVariantsScenes(t *testing.T) {
	scenes := []string{"bread", "salad", "picker", "fish-locked", "fish", "tart-locked", "tart", "queue", "full", "claim", "order", "save"}
	wantQuotes := map[string]struct {
		item           r.FarmItem
		price, minutes int
	}{
		"bread": {r.BreadItem, 20, 30}, "salad": {r.SaladItem, 16, 20}, "fish": {r.CookedFishItem, 16, 30}, "tart": {r.FruitTartItem, 28, 45},
	}
	for _, name := range scenes {
		for _, suffix := range []string{"", "-reduced"} {
			t.Run(name+suffix, func(t *testing.T) {
				g := farmCheckGame()
				if err := g.prepareRiverFarmQAScene("kitchen-variants-" + name + suffix); err != nil {
					t.Fatal(err)
				}
				if err := g.s.ValidateEconomy(); err != nil {
					t.Fatal(err)
				}
				if got := g.ui != nil && g.ui.reduced; got != (suffix != "") {
					t.Fatal("wrong motion mode", got)
				}
				if want, ok := wantQuotes[name]; ok {
					ticket := g.kitchenPanel.ticket
					if ticket == nil {
						t.Fatal("preview missing")
					}
					j := ticket.Job()
					if len(j.Outputs) != 1 || j.Outputs[0].Item != want.item || j.Outputs[0].Quantity != 1 ||
						j.Outputs[0].Item.Price() != want.price || j.ReadyMinute-j.StartMinute != want.minutes {
						t.Fatal("wrong quote", j)
					}
				}
				switch name {
				case "full":
					jobs := g.s.KitchenJobs()
					if len(jobs) != 2 {
						t.Fatal("job lost")
					}
					if _, err := g.s.PreviewKitchenCollect(jobs[0].ID); !errors.Is(err, r.ErrEconomyCapacity) {
						t.Fatal(err)
					}
				case "queue", "save":
					if len(g.s.KitchenJobs()) != 2 {
						t.Fatal("queue lost")
					}
					c, _ := g.kitchenCandidate()
					if _, err := g.s.PreviewKitchenStart(c.ID, g.kitchenPanel.choices, g.kitchenPanel.batch); !errors.Is(err, r.ErrProcessingFull) {
						t.Fatal(err)
					}
				case "order":
					o, ok := g.residentSelected()
					if !ok || o.TemplateID != "hoa-bread" || g.residentOrders.review == nil {
						t.Fatal("wrong order", o)
					}
				}
				for _, viewport := range [][2]int{{960, 600}, {1280, 720}} {
					g.kitchenViewport(viewport[0], viewport[1])
					buttons := g.kitchenButtons()
					for i, a := range buttons {
						if a.b.x < 116 || a.b.x+a.b.w > 1162 || a.b.y+a.b.h+2 >= marketReceiptY {
							t.Fatal(viewport, "clipping", a)
						}
						for _, b := range buttons[i+1:] {
							if cropOverlap(a.b, b.b) != 0 {
								t.Fatal(viewport, "overlap", a, b)
							}
						}
					}
				}
			})
		}
	}
}

func TestKitchenVariantsSelectAggregateGuardAndCancel(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("kitchen-variants-picker"); err != nil {
		t.Fatal(err)
	}
	p := &g.kitchenPanel
	seq := g.s.Economy.TransactionSeq
	if len(g.kitchenButtons()) != 10 {
		t.Fatal("expected nine vegetable choices plus cancel")
	}
	find := func(id int) farmButton {
		t.Helper()
		for _, b := range g.kitchenButtons() {
			if b.id == id {
				return b
			}
		}
		t.Fatalf("missing button %d", id)
		return farmButton{}
	}
	x, y := find(kitchenOption).b.x+10, find(kitchenOption).b.y+10
	old := p.choices[0]
	g.kitchenViewport(960, 600)
	g.kitchenPointer(x, y, true, false)
	g.kitchenViewport(1280, 720)
	g.kitchenPointer(x, y, false, true)
	if p.picker != 1 || p.choices[0] != old {
		t.Fatal("stale resize click changed selection")
	}
	g.kitchenPointer(x, y, true, false)
	g.kitchenPointer(x, y, false, true)
	g.kitchenActivate(kitchenChoice + 1)
	if !strings.Contains(find(kitchenOption).label, "cần 10 / có 30") {
		t.Fatal(find(kitchenOption).label)
	}
	g.kitchenActivate(kitchenOption)
	if p.picker != 0 || p.choices[0] != p.choices[1] {
		t.Fatal("same vegetable should be selectable twice")
	}
	g.kitchenActivate(kitchenBatch10)
	if got := find(kitchenChoice).label; !strings.Contains(got, "tổng cần 20 · Có 30") {
		t.Fatal(got)
	}
	g.kitchenActivate(kitchenStart)
	j := p.ticket.Job()
	if len(j.Inputs) != 1 || j.Inputs[0].Quantity != 20 || j.Batch != 10 {
		t.Fatal("incorrect combined quote", j)
	}
	g.kitchenActivate(kitchenCancel)
	if p.ticket != nil || len(g.s.KitchenJobs()) != 0 || g.s.Economy.TransactionSeq != seq || g.s.BagQty(p.choices[0]) != 30 {
		t.Fatal("cancel changed economy")
	}
	g.kitchenActivate(kitchenChoice)
	g.kitchenNavigate(1)
	g.interruptKitchenInput()
	if p.picker != 0 || p.choices[0] != p.choices[1] {
		t.Fatal("interrupt changed selection")
	}
}

func TestKitchenOriginalFoodMapping(t *testing.T) {
	if err := validateOriginalFood(); err != nil {
		t.Fatal(err)
	}
	g := farmCheckGame()
	if err := g.loadOriginalFood(); err != nil {
		t.Fatal(err)
	}
	for _, row := range originalFoodItems {
		im := g.originalFoodIcon(row.item)
		if im == nil || im.Bounds().Dx() != 16 || im.Bounds().Dy() != 16 || g.originalFoodIcon(row.item) != im {
			t.Fatal(row)
		}
	}
	if g.originalFoodIcon(r.OmeletteItem) != nil || g.originalFoodIcon(r.CommonFishItem) != nil {
		t.Fatal("overrode old no-outline sheets")
	}
}
