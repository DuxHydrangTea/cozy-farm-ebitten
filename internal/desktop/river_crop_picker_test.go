package desktop

import (
	"slices"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverSeedPickerFromAnyNormalTool(t *testing.T) {
	for _, tool := range []r.Tool{r.Hoe, r.Sow, r.Pour, r.Reap, r.Clear} {
		s := r.New()
		g := &riverGame{s: s, tool: tool, moving: -1}
		if g.tryOpenCropPicker(false) || !g.tryOpenCropPicker(true) || !g.cropPicker || g.tool != tool {
			t.Fatalf("picker did not open from %v or changed tool", tool)
		}
		g.closeCropPicker()
		if g.cropPicker || g.tool != tool || s.SelectedCrop != r.CropWheat || s.Coins != 100 {
			t.Fatalf("closing picker changed gameplay state for %v", tool)
		}
	}
}

func TestRiverSeedPickerPreservesOtherControlModes(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*riverGame)
	}{
		{"held", func(g *riverGame) { g.held = 1 }},
		{"swing", func(g *riverGame) { g.swing = &toolSwing{} }},
		{"building", func(g *riverGame) { g.build = true }},
		{"moving", func(g *riverGame) { g.moving = 0 }},
		{"map", func(g *riverGame) { g.mapOpen = true }},
		{"farm", func(g *riverGame) { g.farmPanel.open = true }},
		{"inventory", func(g *riverGame) { g.inv.open = true }},
		{"help", func(g *riverGame) { g.help = true }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := &riverGame{s: r.New(), tool: r.Hoe, moving: -1}
			tc.setup(g)
			if g.tryOpenCropPicker(true) || g.cropPicker || g.tool != r.Hoe {
				t.Fatal("picker interrupted another action or modal")
			}
		})
	}
}

func TestRiverSeedPickerOwnedAndOutOfStock(t *testing.T) {
	s := r.New()
	g := &riverGame{s: s, tool: r.Hoe, moving: -1}
	crops := r.Crops()
	tomato, apple := slices.Index(crops, r.CropTomato), slices.Index(crops, r.CropApple)
	if !s.BuySeeds(r.CropTomato, 2) || tomato < 0 || apple < 8 {
		t.Fatal("could not stage seed menu fixture")
	}
	coins := s.Coins
	if !g.tryOpenCropPicker(true) {
		t.Fatal("picker closed")
	}
	g.confirmRiverCrop(tomato)
	if g.cropPicker || g.farmPanel.open || g.tool != r.Sow || s.SelectedCrop != r.CropTomato ||
		s.Coins != coins || s.BagQty(r.SeedItem(r.CropTomato)) != 2 {
		t.Fatal("owned seed did not arm Sow safely")
	}
	g.tool = r.Reap
	if !g.tryOpenCropPicker(true) {
		t.Fatal("picker did not reopen")
	}
	g.confirmRiverCrop(apple)
	p := g.farmPanel
	if g.cropPicker || !p.open || p.mode != farmShop || p.pick != r.CropApple || p.page != apple/8 || p.focus != fCell+apple%8 ||
		g.tool != r.Reap || s.SelectedCrop != r.CropTomato || s.Coins != coins || s.BagQty(r.SeedItem(r.CropApple)) != 0 {
		t.Fatalf("out-of-stock deep link changed tool, crop or payment: %+v", p)
	}
	farmClick(t, g, fAct)
	if !g.mapOpen || g.townUI.want == nil || *g.townUI.want != r.CropApple || s.Coins != coins || s.BagQty(r.SeedItem(r.CropApple)) != 0 {
		t.Fatal("guide spent remotely or lost requested seed")
	}
	if err := g.qaTownSeedTrip(r.CropApple, 1); err != nil {
		t.Fatal(err)
	}
	if s.BagQty(r.SeedItem(r.CropApple)) != 1 || s.Coins != coins-r.SeedPrice(r.CropApple) {
		t.Fatal("explicit purchase did not target focused crop")
	}
}

func TestRiverSeedButtonOpensFromHarvest(t *testing.T) {
	g := &riverGame{s: r.New(), tool: r.Reap, moving: -1}
	var seed riverControl
	for _, b := range g.controlsHUD() {
		if b.id == rhCrop {
			seed = b
			break
		}
	}
	if seed.id != rhCrop || seed.label != "Hạt giống" {
		t.Fatal("seed control hidden from mouse users while holding harvest")
	}
	x, y := seed.b.x+seed.b.w/2, seed.b.y+seed.b.h/2
	var in riverInput
	if over, cmd := g.routeMouse(&in, x, y, true, true, false); !over || cmd != 0 || in.use {
		t.Fatal("press leaked into a world action")
	}
	if over, cmd := g.routeMouse(&in, x, y, false, false, true); !over || !g.tryOpenCropPicker(cmd == rhCrop) || in.use {
		t.Fatal("release did not open the seed picker")
	}
	if g.tool != r.Reap || !g.cropPicker {
		t.Fatal("mouse open changed the active tool")
	}
}
