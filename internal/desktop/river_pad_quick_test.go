package desktop

import (
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverPadQuickSlotsPreviewWithoutActing(t *testing.T) {
	for _, tc := range []struct {
		name string
		dpad riverPadDpad
		slot int
		item r.QuickItemID
		kind r.Kind
	}{
		{"left", riverPadLeft, 0, r.QuickConstruction(r.Fence), r.Fence},
		{"up", riverPadUp, 1, r.QuickConstruction(r.Bloom), r.Bloom},
		{"right", riverPadRight, 2, r.QuickMaterials, r.Fence},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := farmCheckGame()
			s := g.s
			s.Player, g.aim, g.dir = r.At(55, 91).Center(), r.At(-10, -10), r.At(0, 1)
			g.pointer, g.inspectMouse = true, true
			if !g.quickLinks().Assign(s, tc.slot, tc.item) {
				t.Fatal("could not bind fixture slot")
			}
			stock, coins, wood, objects := s.Stock, s.Coins, s.Wood, len(s.Objects)
			if err := g.stepRiver(riverInput{padDpad: tc.dpad, use: true, down: true, buy: true, craft: true}, 0, 0, false); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if g.inv.open {
					g.closeRiverInventory("")
				}
			})
			if s.Stock != stock || s.Coins != coins || s.Wood != wood || len(s.Objects) != objects || s.Index(g.aim) >= 0 || g.held != 0 {
				t.Fatal("pad quick-select also spent, placed, or armed a world tool on the same input")
			}
			if tc.item == r.QuickMaterials {
				if !g.inv.open || g.inv.selected != tc.item || g.build {
					t.Fatal("wrong material quick-slot action")
				}
				return
			}
			if !g.build || g.kind != tc.kind || g.preview.Kind != tc.kind || g.quickActive != 6+tc.slot ||
				g.problem != "" || g.aim != r.At(55, 92) || g.pointer || g.inspectMouse {
				t.Fatalf("wrong quick-item preview: kind=%v active=%d problem=%s", g.preview.Kind, g.quickActive, g.problem)
			}
			if err := g.stepRiver(riverInput{down: true}, 0, 0, false); err != nil {
				t.Fatal(err)
			}
			if s.Stock != stock || len(s.Objects) != objects {
				t.Fatal("holding A placed after quick selection")
			}
			if err := g.stepRiver(riverInput{use: true, down: true}, 0, 0, false); err != nil {
				t.Fatal(err)
			}
			if s.Stock[tc.kind] != stock[tc.kind]-1 || len(s.Objects) != objects+1 {
				t.Fatalf("a later explicit placement no longer works: %s", g.problem)
			}
		})
	}
}

func TestRiverPadQuickRespectsModesAndExplicitInput(t *testing.T) {
	for _, tc := range []struct {
		name   string
		setup  func(*riverGame, *riverInput)
		number int
	}{
		{"explicit tool", func(_ *riverGame, in *riverInput) { in.number = 2 }, 2},
		{"explicit slot", func(_ *riverGame, in *riverInput) { in.number = 8 }, 8},
		{"cancel", func(_ *riverGame, in *riverInput) { in.cancel = true }, 0},
		{"build toggle", func(_ *riverGame, in *riverInput) { in.build = true }, 0},
		{"interact", func(_ *riverGame, in *riverInput) { in.act = true }, 0},
		{"held tool", func(g *riverGame, _ *riverInput) { g.held = 3 }, 0},
		{"tool action", func(g *riverGame, _ *riverInput) { g.swing = &toolSwing{} }, 0},
		{"moving", func(g *riverGame, _ *riverInput) { g.moving = 0 }, 0},
		{"help", func(g *riverGame, _ *riverInput) { g.help = true }, 0},
		{"map", func(g *riverGame, _ *riverInput) { g.mapOpen = true }, 0},
		{"inventory", func(g *riverGame, _ *riverInput) { g.inv.open = true }, 0},
		{"crop picker", func(g *riverGame, _ *riverInput) { g.cropPicker = true }, 0},
		{"farm panel", func(g *riverGame, _ *riverInput) { g.farmPanel.open = true }, 0},
		{"safe exit", func(g *riverGame, _ *riverInput) { g.saveExit.open = true }, 0},
		{"ambiguous", func(_ *riverGame, in *riverInput) { in.padDpad |= riverPadUp }, 0},
		{"down", func(_ *riverGame, in *riverInput) { in.padDpad = riverPadDown }, 0},
		{"ordinary world", func(_ *riverGame, _ *riverInput) {}, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := riverGame{moving: -1}
			in := riverInput{padDpad: riverPadLeft, dx: .3, dy: -.2}
			tc.setup(&g, &in)
			g.routeRiverPadDpad(&in)
			if in.number != tc.number || in.buy || in.craft || in.remove || in.move || in.dx != .3 || in.dy != -.2 {
				t.Fatalf("D-pad leaked or overwrote explicit action, analog or slot: %+v", in)
			}
		})
	}
}

func TestRiverPadDpadRetainsAllConstructionCommands(t *testing.T) {
	g := riverGame{build: true, moving: -1}
	for _, tc := range []struct {
		dpad riverPadDpad
		want [4]bool
	}{
		{riverPadLeft, [4]bool{true, false, false, false}},
		{riverPadUp, [4]bool{false, true, false, false}},
		{riverPadRight, [4]bool{false, false, true, false}},
		{riverPadDown, [4]bool{false, false, false, true}},
	} {
		in := riverInput{padDpad: tc.dpad}
		g.routeRiverPadDpad(&in)
		if in.number != 0 || [4]bool{in.craft, in.move, in.buy, in.remove} != tc.want {
			t.Fatalf("build D-pad changed: %+v", in)
		}
	}
}

func TestRiverPadQuickEmptyOrDepletedSlotNeverActs(t *testing.T) {
	for _, name := range []string{"empty", "depleted"} {
		t.Run(name, func(t *testing.T) {
			g := farmCheckGame()
			s := g.s
			if name == "depleted" {
				if !g.quickLinks().Assign(s, 0, r.QuickConstruction(r.Fence)) {
					t.Fatal("bind")
				}
				s.Stock[r.Fence] = 0
			}
			fields, stock := len(s.Fields), s.Stock
			if err := g.stepRiver(riverInput{padDpad: riverPadLeft, use: true, down: true}, 0, 0, false); err != nil {
				t.Fatal(err)
			}
			if g.build || g.held != 0 || len(s.Fields) != fields || s.Stock != stock || g.msg == "" {
				t.Fatal("an unusable quick slot must report the reason without firing the tool")
			}
		})
	}
}
