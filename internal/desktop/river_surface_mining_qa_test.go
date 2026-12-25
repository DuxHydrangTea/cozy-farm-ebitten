package desktop

import (
	"reflect"
	"testing"

	"cozyfarm.local/golang/internal/actors"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestSurfaceMiningNativeQAScenes(t *testing.T) {
	for _, scene := range []struct {
		key                   string
		f8, bag, impact       bool
		stone, ore, remaining int
		seq                   uint64
		target                r.Cell
	}{
		{"ready", true, false, false, 0, 0, 2, 0, r.At(60, 88)},
		{"hit", false, false, true, 0, 0, 2, 0, r.At(64, 98)},
		{"depleted", false, true, false, 2, 2, 0, 2, r.At(64, 98)},
		{"full", false, false, true, 0, 0, 1, 0, r.At(64, 98)},
		{"respawn", true, false, false, 0, 2, 3, 1, r.At(64, 98)},
	} {
		t.Run(scene.key, func(t *testing.T) {
			makeScene := func() *riverGame {
				t.Helper()
				g := &riverGame{s: r.New(), moving: -1}
				if err := g.prepareRiverFarmQAScene("surface-mining-" + scene.key); err != nil {
					t.Fatal(err)
				}
				return g
			}
			g, again := makeScene(), makeScene()
			n, _ := g.s.SurfaceResourceAt(scene.target)
			impact := g.swing != nil && g.swing.action == actors.Mine && g.swing.tick == poseTicks
			if g.path != "" || g.aim != scene.target || g.debugCollision != scene.f8 ||
				g.farmPanel.open != scene.bag || impact != scene.impact ||
				g.s.BagQty(r.StoneItem) != scene.stone || g.s.BagQty(r.OreItem) != scene.ore ||
				n.Remaining != scene.remaining || g.s.Economy.TransactionSeq != scene.seq {
				t.Fatalf("incorrect QA frame: aim=%v node=%+v visor=%v bag=%v impact=%v",
					g.aim, n, g.debugCollision, g.farmPanel.open, impact)
			}
			if !reflect.DeepEqual(g.s, again.s) || !reflect.DeepEqual(g.effects, again.effects) ||
				g.riverHUDText(false) != again.riverHUDText(false) {
				t.Fatal("QA frame is not deterministic on a fresh unsaved farm")
			}
			if err := g.s.Validate(); err != nil {
				t.Fatal("invalid synthetic farm state:", err)
			}
		})
	}
}

func TestSurfaceMiningNativeQARequiresUnsavedFarm(t *testing.T) {
	g := &riverGame{path: "qa-must-not-open-this.json"}
	if matched, err := g.prepareSurfaceMiningQA("farm-other-scene"); matched || err != nil {
		t.Fatal("mining fixture intercepted an unrelated scene")
	}
	if matched, err := g.prepareSurfaceMiningQA("surface-mining-ready"); !matched || err == nil {
		t.Fatal("mining fixture must not run on a save-enabled game")
	}
}
