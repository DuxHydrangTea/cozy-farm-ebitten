package desktop

import (
	"encoding/json"
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverTargetMarksAreUniqueWithoutColor(t *testing.T) {
	seen := map[[5]uint8]bool{}
	for status := r.Invalid; status <= r.BagFull; status++ {
		mark := riverCueFor(status)
		if mark.glyph == ([5]uint8{}) || seen[mark.glyph] {
			t.Fatalf("status %d cannot be distinguished without color", status)
		}
		for _, row := range mark.glyph {
			if row > 0b11111 {
				t.Fatalf("status %d extends past the badge", status)
			}
		}
		seen[mark.glyph] = true
	}
	if riverCueFor(r.Status(-1)) != riverCueFor(r.Invalid) {
		t.Fatal("unexpected statuses must not cause a renderer panic")
	}
}

func TestRiverWideWaterPreviewClearsOnlyTheDetailCardAndReapTipAgrees(t *testing.T) {
	g := farmCheckGame()
	f := r.Plot{Crop: r.CropWheat, Planted: true, Growth: 1}
	g.s.Level, g.tool, g.held = 2, r.Pour, 23
	if g.riverWaterPreviewIsWide() {
		t.Fatal("single-cell aiming must keep inspection")
	}
	g.held = 24
	if !g.riverWaterPreviewIsWide() {
		t.Fatal("multi-cell preview must not be covered by inspection")
	}
	g.held = 0
	if g.riverWaterPreviewIsWide() {
		t.Fatal("releasing the tool must restore inspection")
	}
	g.tool = r.Reap
	g.s.Economy.Bag = map[r.FarmItem]int{r.EggItem: r.BagSlots * r.StackLimit}
	if !strings.Contains(g.riverFarmCardTip(f), "Túi đầy") {
		t.Fatal("ripe card still claims harvesting is ready")
	}
	g.s.Economy.Bag[r.EggItem] -= r.StackLimit
	if g.riverFarmCardTip(f) != "Sẵn sàng thu hoạch" {
		t.Fatal("available bag space did not restore the ready message")
	}
}

func TestRiverFullBagToolsFailImmediatelyWithoutSwingOrEffects(t *testing.T) {
	for _, tool := range []r.Tool{r.Reap, r.Clear} {
		t.Run(r.Tools[tool], func(t *testing.T) {
			g := farmCheckGame()
			g.tool = tool
			g.s.Economy.Bag = map[r.FarmItem]int{r.EggItem: r.BagSlots * r.StackLimit}
			if tool == r.Reap {
				p := r.At(59, 94)
				g.s.Fields[p.ID()] = r.Plot{Crop: r.CropWheat, Planted: true, Growth: 1}
				g.dir = r.At(0, 1)
				g.s.Player = p.Add(0, -1).Center()
			} else {
				ok := false
			weeds:
				for _, o := range g.s.Objects {
					if o.Kind != r.Weed {
						continue
					}
					for _, d := range []r.Cell{r.At(1, 0), r.At(-1, 0), r.At(0, 1), r.At(0, -1)} {
						pos := o.Foot.Add(-d.Row, -d.Col).Center()
						if g.s.Fits(pos) {
							ok, g.dir, g.s.Player = true, d, pos
							break weeds
						}
					}
				}
				if !ok {
					t.Fatal("missing reachable weed fixture")
				}
			}
			before, err := json.Marshal(g.s)
			if err != nil {
				t.Fatal(err)
			}
			if err := g.stepRiver(riverInput{use: true}, 0, 0, false); err != nil {
				t.Fatal(err)
			}
			after, err := json.Marshal(g.s)
			if err != nil || string(before) != string(after) || g.swing != nil || len(g.effects) != 0 ||
				g.held != 0 || g.notice <= 0 || !strings.Contains(g.msg, "Túi đầy") ||
				g.s.Targets(g.tool, g.aim, g.dir, 0)[0].Status != r.BagFull {
				t.Fatalf("expected immediate rejection with no change: swing=%v effects=%v held=%d notice=%q err=%v",
					g.swing, len(g.effects), g.held, g.msg, err)
			}
		})
	}
}
