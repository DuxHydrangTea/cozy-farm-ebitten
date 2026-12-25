package desktop

import (
	"fmt"
	"math"
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestKitchenReadableCopy(t *testing.T) {
	if want := "Nạp nguyên liệu · chơi tiếp · nhận món. Hủy xem trước không mất đồ."; kitchenDefaultReceipt != want {
		t.Fatalf("unexpected receipt: %q", kitchenDefaultReceipt)
	}
	for _, reduced := range []bool{false, true} {
		for _, viewport := range [][2]int{{960, 600}, {1280, 720}} {
			t.Run(fmt.Sprintf("%dx%d/reduced=%t", viewport[0], viewport[1], reduced), func(t *testing.T) {
				g := farmCheckGame()
				if err := g.prepareRiverFarmQAScene("kitchen-book"); err != nil {
					t.Fatal(err)
				}
				g.ui = &Game{font: riverMetricsTestFont(t), riverMetrics: &riverTextMetrics{}, reduced: reduced}
				g.kitchenViewport(viewport[0], viewport[1])
				scale := math.Min(float64(viewport[0])/1280, float64(viewport[1])/720)
				fits := func(label string, available float64) {
					t.Helper()
					if w := g.ui.measure(label, 18) * scale; w > available*scale {
						t.Fatalf("copy would shrink at %v: %q (%f > %f)", viewport, label, w, available*scale)
					}
				}
				fits(kitchenDefaultReceipt, 968)
				seq := g.s.Economy.TransactionSeq
				for i, c := range r.KitchenRecipes() {
					g.kitchenActivate(kitchenRecipe + i)
					for slot, ingredient := range c.Ingredients {
						if len(ingredient.Allowed) < 2 {
							continue
						}
						g.kitchenActivate(kitchenChoice + slot)
						check := func(selected r.FarmItem) {
							t.Helper()
							var found int
							for _, b := range g.kitchenButtons() {
								j := b.id - kitchenOption
								if j < 0 || j >= len(ingredient.Allowed) {
									continue
								}
								item := ingredient.Allowed[j]
								want := fmt.Sprintf("%s · cần %d / có %d", item.Name(), g.kitchenNeed(c, slot, item), g.s.BagQty(item))
								if item == selected {
									want = "Đã chọn: " + want
									found++
								}
								if b.label != want {
									t.Errorf("got %q, want %q", b.label, want)
								}
								if strings.ContainsAny(b.label, "✓→") {
									t.Fatal("unsupported glyph", b.label)
								}
								fits(b.label, float64(b.b.w-16-37))
							}
							if found != 1 {
								t.Fatal("missing unique selection")
							}
						}
						check(g.kitchenPanel.choices[slot])
						for j, item := range ingredient.Allowed {
							g.kitchenActivate(kitchenOption + j)
							g.kitchenActivate(kitchenChoice + slot)
							check(item)
						}
						g.kitchenActivate(kitchenCancel)
					}
				}
				if g.s.Economy.TransactionSeq != seq || len(g.s.KitchenJobs()) != 0 || g.kitchenPanel.ticket != nil {
					t.Fatal("copy/picker test changed economy")
				}
			})
		}
	}
}

func TestKitchenReadableRepeatedTotals(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		for _, viewport := range [][2]int{{960, 600}, {1280, 720}} {
			t.Run(fmt.Sprintf("%dx%d/reduced=%t", viewport[0], viewport[1], reduced), func(t *testing.T) {
				g := farmCheckGame()
				if err := g.prepareRiverFarmQAScene("kitchen-variants-picker"); err != nil {
					t.Fatal(err)
				}
				g.ui = &Game{font: riverMetricsTestFont(t), riverMetrics: &riverTextMetrics{}, reduced: reduced}
				g.kitchenViewport(viewport[0], viewport[1])
				scale := math.Min(float64(viewport[0])/1280, float64(viewport[1])/720)
				p := &g.kitchenPanel
				seq := g.s.Economy.TransactionSeq
				g.kitchenActivate(kitchenCancel)
				tomato := r.ProduceItem(r.CropTomato)
				carrot := r.ProduceItem(r.CropCarrot)
				if p.choices[0] != tomato || p.choices[1] != tomato {
					t.Fatal("fixture needs repeated tomato")
				}
				g.s.Economy.Bag[tomato] = 28
				for _, batch := range []int{1, 5, 10} {
					g.kitchenActivate(map[int]int{1: kitchenBatch1, 5: kitchenBatch5, 10: kitchenBatch10}[batch])
					// Select both equal and distinct using real picker controls.
					for _, other := range []r.FarmItem{tomato, carrot} {
						c, _ := g.kitchenCandidate()
						g.kitchenActivate(kitchenChoice + 1)
						for i, choice := range c.Ingredients[1].Allowed {
							if choice == other {
								g.kitchenActivate(kitchenOption + i)
								break
							}
						}
						for _, b := range g.kitchenButtons() {
							i := b.id - kitchenChoice
							if i < 0 || i > 1 {
								continue
							}
							item := p.choices[i]
							qty := fmt.Sprintf(" ×%d", batch)
							if item == tomato && other == tomato {
								qty = fmt.Sprintf(" · tổng cần %d", batch*2)
							}
							want := fmt.Sprintf("Rau %d: %s%s · Có %d ›", i+1, item.Name(), qty, g.s.BagQty(item))
							if b.label != want {
								t.Fatalf("got %q want %q", b.label, want)
							}
							if g.ui.measure(b.label, 18)*scale > float64(b.b.w-16)*scale {
								t.Fatalf("label would shrink: %q", b.label)
							}
						}
						g.kitchenActivate(kitchenStart)
						if p.ticket == nil {
							t.Fatal("expected valid preview")
						}
						j := p.ticket.Job()
						if other == tomato {
							if len(j.Inputs) != 1 || j.Inputs[0].Item != tomato || j.Inputs[0].Quantity != 2*batch {
								t.Fatal(j.Inputs)
							}
						} else {
							if len(j.Inputs) != 2 {
								t.Fatal(j.Inputs)
							}
							for _, line := range j.Inputs {
								if line.Quantity != batch || (line.Item != carrot && line.Item != tomato) {
									t.Fatal(line)
								}
							}
						}
						if len(j.Outputs) != 1 || j.Outputs[0].Item != r.SaladItem || j.Outputs[0].Quantity != batch || j.Outputs[0].Item.Price() != 16 {
							t.Fatal(j.Outputs)
						}
						g.kitchenActivate(kitchenCancel)
					}
				}
				if g.s.Economy.TransactionSeq != seq || len(g.s.KitchenJobs()) != 0 || p.ticket != nil || g.s.BagQty(tomato) != 28 || g.s.BagQty(carrot) != 30 {
					t.Fatal("preview changed economy")
				}
			})
		}
	}
}
