package desktop

import (
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverHotbarStowsAndDoesNotUsePreviousTool(t *testing.T) {
	for _, mode := range []string{"keyboard repeat", "mouse repeat", "empty quick slot", "gamepad repeat", "depleted primary seed", "depleted linked seed", "construction repeat"} {
		t.Run(mode, func(t *testing.T) {
			s := r.New()
			q := r.At(59, 94)
			s.Player = q.Add(0, -1).Center()
			g := &riverGame{s: s, tool: r.Pour, moving: -1, dir: r.At(0, 1), aim: q}
			tap := func(in riverInput) {
				t.Helper()
				if err := g.stepRiver(in, 0, 0, false); err != nil {
					t.Fatal(err)
				}
			}
			before := s.Fields[q.ID()]
			can, slots := s.Can, s.Hotbar
			switch mode {
			case "keyboard repeat":
				tap(riverInput{number: 3, use: true, down: true})
			case "mouse repeat":
				var in riverInput
				for _, c := range g.controlsHUD() {
					if c.id == 3 {
						g.routeMouse(&in, c.b.x+10, c.b.y+10, true, true, false)
						g.routeMouse(&in, c.b.x+10, c.b.y+10, false, false, true)
						break
					}
				}
				if in.number != 3 || in.use {
					t.Fatalf("mouse leaked or ignored slot: %+v", in)
				}
				tap(in)
			case "empty quick slot":
				tap(riverInput{number: 8})
			case "gamepad repeat":
				if !s.BuySeeds(r.CropTomato, 1) || s.SeedSlot(r.CropTomato) != 6 {
					t.Fatal("seed fixture")
				}
				slots = s.Hotbar
				tap(riverInput{padDpad: riverPadLeft})
				if g.activeRiverHotbarSlot() != 6 || s.SelectedCrop != r.CropTomato {
					t.Fatal("D-pad did not select exact slot")
				}
				tap(riverInput{padDpad: riverPadLeft})
			case "depleted primary seed":
				s.Economy.Bag[r.SeedItem(s.PrimarySeed())] = 0
				tap(riverInput{number: 2})
			case "depleted linked seed":
				if !s.BuySeeds(r.CropTomato, 1) || s.SeedSlot(r.CropTomato) != 6 {
					t.Fatal("seed fixture")
				}
				s.Economy.Bag[r.SeedItem(r.CropTomato)] = 0
				slots = s.Hotbar
				tap(riverInput{number: 6})
			case "construction repeat":
				if !g.quickLinks().Assign(s, 0, r.QuickConstruction(r.Fence)) {
					t.Fatal("fence fixture")
				}
				slots = s.Hotbar
				tap(riverInput{number: 6})
				if !g.build || g.activeRiverHotbarSlot() != 6 {
					t.Fatal("fence not previewed")
				}
				tap(riverInput{number: 6})
			}
			if g.tool != riverBareHand || g.activeRiverHotbarSlot() != 0 || g.build {
				t.Fatalf("expected bare hand, tool=%d slot=%d building=%v", g.tool, g.activeRiverHotbarSlot(), g.build)
			}
			tap(riverInput{})
			tap(riverInput{use: true, down: true})
			for range 8 * poseTicks {
				tap(riverInput{})
			}
			if s.Fields[q.ID()] != before || s.Can != can || s.Hotbar != slots || g.held != 0 || g.swing != nil {
				t.Fatal("empty hand affected a plot, stock, or tool animation")
			}
			tap(riverInput{number: 3})
			if g.tool != r.Pour || g.activeRiverHotbarSlot() != 3 {
				t.Fatal("same slot cannot be re-equipped after stowing")
			}
		})
	}
}

func TestRiverHotbarCanCycleFromBareHand(t *testing.T) {
	for _, c := range []struct {
		delta int
		tool  r.Tool
	}{{1, r.Hoe}, {-1, r.Clear}} {
		g := &riverGame{s: r.New(), tool: riverBareHand, moving: -1}
		if err := g.stepRiver(riverInput{cycle: c.delta}, 0, 0, false); err != nil {
			t.Fatal(err)
		}
		if g.tool != c.tool {
			t.Fatalf("cycle %d equipped %d", c.delta, g.tool)
		}
	}
}

func TestRiverHotbarStowsLastSeedOnlyAfterSuccessfulSwing(t *testing.T) {
	s := r.New()
	q := r.At(59, 94)
	s.Player = q.Add(0, -1).Center()
	g := &riverGame{s: s, moving: -1, tool: riverBareHand, dir: r.At(0, 1), aim: q}
	seed := r.SeedItem(r.CropTomato)
	if !s.BuySeeds(r.CropTomato, 1) || !g.selectRiverHotbar(6) {
		t.Fatal("cannot equip tomato")
	}
	g.stepRiver(riverInput{use: true, down: true}, 0, 0, false)
	g.stepRiver(riverInput{}, 0, 0, false)
	if g.swing == nil {
		t.Fatal("sow never started")
	}
	for range seedLanding {
		g.stepRiver(riverInput{}, 0, 0, false)
	}
	if !s.Fields[q.ID()].Planted || s.Fields[q.ID()].Crop != r.CropTomato || s.BagQty(seed) != 0 ||
		g.swing == nil || g.activeRiverHotbarSlot() != 6 {
		t.Fatal("sow did not consume the exact seed and keep its animation")
	}
	for range 8 * poseTicks {
		g.stepRiver(riverInput{}, 0, 0, false)
	}
	if g.swing != nil || g.tool != riverBareHand || g.activeRiverHotbarSlot() != 0 || s.Hotbar[0] != r.QuickSeed(r.CropTomato) {
		t.Fatal("depleted sowing slot stayed equipped or lost its link")
	}
}

func TestRiverHotbarStowsMovedLinkWithoutConsumingStock(t *testing.T) {
	s := r.New()
	g := &riverGame{s: s, moving: -1, tool: riverBareHand}
	seed := r.SeedItem(r.CropTomato)
	if !s.BuySeeds(r.CropTomato, 1) || !g.selectRiverHotbar(6) {
		t.Fatal("cannot equip tomato")
	}
	g.openRiverBag()
	g.testInvDrag(invQuick, invQuick+1)
	g.closeRiverInventory("")
	if g.tool != riverBareHand || g.activeRiverHotbarSlot() != 0 || s.SeedSlot(r.CropTomato) != 7 || s.BagQty(seed) != 1 {
		t.Fatal("moved link did not stow or preserve stock")
	}
	if !g.selectRiverHotbar(7) || g.activeRiverHotbarSlot() != 7 || s.SelectedCrop != r.CropTomato {
		t.Fatal("new link does not re-equip")
	}
	g.s = r.New()
	g.quickLinks()
	if g.tool != riverBareHand || g.activeRiverHotbarSlot() != 0 {
		t.Fatal("active slot leaked between farm states")
	}
}

func TestRiverHotbarStowsLastConstructionOnlyAfterPlacement(t *testing.T) {
	s := r.New()
	q := r.At(55, 92)
	s.Player = r.At(55, 91).Center()
	s.Stock[r.Fence] = 1
	g := &riverGame{s: s, moving: -1, tool: riverBareHand, dir: r.At(0, 1), aim: q}
	if !g.quickLinks().Assign(s, 0, r.QuickConstruction(r.Fence)) || !g.selectRiverHotbar(6) {
		t.Fatal("cannot select the fence")
	}
	if err := g.stepRiver(riverInput{use: true}, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	i := s.Index(q)
	if i < 0 || s.Objects[i].Kind != r.Fence || s.Stock[r.Fence] != 0 {
		t.Fatalf("last fence did not place: %s", g.problem)
	}
	if g.build || g.tool != riverBareHand || g.activeRiverHotbarSlot() != 0 || s.Hotbar[0] != r.QuickConstruction(r.Fence) {
		t.Fatal("depleted construction stock stayed equipped or lost its link")
	}
}

// The dedicated rod is not one of the numbered hotbar slots. Stowing via F
// preserves the previous selection; a numbered edge from a focused rod must
// equip that selected slot, not accidentally toggle the remembered tool off.
func TestRiverHotbarRodSwitchAndStow(t *testing.T) {
	for _, slot := range []int{3, 8} {
		t.Run(map[int]string{3: "previous tool", 8: "empty slot"}[slot], func(t *testing.T) {
			g := farmCheckGame()
			if err := g.prepareRiverFarmQAScene("fishing-lake-pier"); err != nil {
				t.Fatal(err)
			}
			g.tool = r.Pour
			g.quickActive = 0
			g.fishingToggle() // F stows only the dedicated rod.
			if g.fishing.selected || g.activeRiverHotbarSlot() != 3 {
				t.Fatal("F stow did not preserve previous tool")
			}
			g.fishingToggle()
			if !g.fishing.selected || g.activeRiverHotbarSlot() != 0 {
				t.Fatal("numbered slot is visually active while rod is equipped")
			}
			before, _ := g.s.FishingSnapshot()
			water, hotbar, txn := g.s.Can, g.s.Hotbar, g.s.Economy.TransactionSeq
			if err := g.stepRiver(riverInput{number: slot, use: true, down: true}, 0, 0, false); err != nil {
				t.Fatal(err)
			}
			after, _ := g.s.FishingSnapshot()
			want := slot
			if slot == 8 {
				want = 0
			}
			if g.fishing.selected || g.activeRiverHotbarSlot() != want || g.held != 0 || g.swing != nil ||
				g.s.Can != water || g.s.Hotbar != hotbar || g.s.Economy.TransactionSeq != txn ||
				g.fishQAView().Phase != r.FishingIdle || before.Progress.CastSerial != after.Progress.CastSerial {
				t.Fatalf("switch selected wrong tool or leaked world action: fishing=%v slot=%d want=%d held=%d swing=%v water=%d/%d hotbar=%v/%v txn=%d/%d phase=%v/%v", g.fishing.selected, g.activeRiverHotbarSlot(), want, g.held, g.swing, g.s.Can, water, g.s.Hotbar, hotbar, g.s.Economy.TransactionSeq, txn, g.fishQAView().Phase, r.FishingIdle)
			}
		})
	}
}

func TestRiverBareHandReticleAndInteriorReturn(t *testing.T) {
	g := farmCheckGame()
	g.tool, g.quickActive = r.Pour, 0
	g.emptyRiverHand()
	if len(g.riverToolReticleTargets()) != 0 {
		t.Fatal("bare hand exposes previous world-tool reticle")
	}
	if !g.s.BuySeeds(r.CropTomato, 1) || !g.selectRiverHotbar(6) {
		t.Fatal("could not equip linked seed")
	}
	// Room transition must not silently turn a linked seed into the primary.
	slots := g.s.Hotbar
	g.resetInteriorUI()
	if g.activeRiverHotbarSlot() != 0 || g.tool != riverBareHand || g.s.Hotbar != slots {
		t.Fatal("interior UI kept a stale seed selection or changed bindings")
	}
}
