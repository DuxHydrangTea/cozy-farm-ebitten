package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func TestSeedSlotsActualMerchantToTwoIndependentWorldUses(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareSeedSlotProof(false); err != nil {
		t.Fatal(err)
	}
	wheat, tomato := r.SeedItem(r.CropWheat), r.SeedItem(r.CropTomato)
	// A mouse release against a different item in the same screen rectangle
	// must not equip it, nor use the world behind the hotbar.
	var in riverInput
	x, y := 500, 650
	over, _ := g.routeMouse(&in, x, y, true, true, false)
	if !over || in.use {
		t.Fatal("hotbar mouse click leaked")
	}
	g.s.Hotbar[0] = r.QuickConstruction(r.Fence)
	g.routeMouse(&in, x, y, false, false, true)
	if in.number != 0 || in.use {
		t.Fatal("stale pointer acquired replacement")
	}
	g.s.Hotbar[0] = r.QuickSeed(r.CropTomato)
	in = riverInput{}
	g.routeMouse(&in, x, y, true, true, false)
	g.routeMouse(&in, x, y, false, false, true)
	if in.number != 6 {
		t.Fatal("fresh click failed")
	}
	if err := g.stepRiver(in, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if g.s.SelectedCrop != r.CropTomato || g.s.BagQty(wheat) != 11 || g.s.BagQty(tomato) != 4 {
		t.Fatal("select spent seeds")
	}
	g.s.Economy.Bag[tomato] = 0
	if g.selectRiverHotbar(6) || g.s.SelectedCrop != r.CropTomato || g.s.Hotbar[0].Quantity(g.s) != 0 {
		t.Fatal("empty slot did not retain species")
	}
	if g.s.Use(r.Sow, r.At(60, 96), r.At(0, 1), 0) != 0 || g.s.BagQty(wheat) != 11 {
		t.Fatal("empty tomato stole wheat")
	}
}
func TestInventorySeedsAccessibleWithoutLosingContext(t *testing.T) {
	g := farmCheckGame()
	g.openRiverBag()
	g.invAction(invSeeds)
	if g.inv.open || !g.cropPicker {
		t.Fatal("bag shortcut did not open seed inventory")
	}
	if !g.s.BuySeeds(r.CropCarrot, 3) {
		t.Fatal("buy")
	}
	g.cropTarget = 8
	g.confirmRiverCrop(int(r.CropCarrot))
	if g.cropPicker || g.s.SeedSlot(r.CropCarrot) != 8 || g.tool != r.Sow || g.s.SelectedCrop != r.CropCarrot || g.s.Hotbar[0] != r.QuickEmpty {
		t.Fatal("could not explicitly move seed")
	}
}

func TestSeedPageEveryOwnedSpeciesAndStableID(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareSeedPageProof(); err != nil {
		t.Fatal(err)
	}
	s := g.s
	if !g.cropPicker || g.cropFocus != int(r.CropPear) {
		t.Fatal("wrong reopen page focus")
	}
	first, end := g.seedPageBounds()
	if first != 20 || end != 28 {
		t.Fatal(first, end)
	}
	// Out-of-range Next and disabled Back never choose a hidden crop.
	g.cropPickerClick(seedPageNext.x+4, seedPageNext.y+4)
	if g.cropFocus != int(r.CropPear) || !g.cropPicker {
		t.Fatal("disabled Next moved or confirmed focus")
	}
	g.cropPickerClick(seedPagePrev.x+4, seedPagePrev.y+4)
	first, end = g.seedPageBounds()
	if first != 0 || end != 20 {
		t.Fatal(first, end)
	}
	// Confirming a card on a changed page refers to the rendered species,
	// not the prior absolute focus or a generic sowing mode.
	g.cropTarget = 8
	g.cropPickerClick(seedPageNext.x+4, seedPageNext.y+4)
	b := riverCropBox(int(r.CropRedBerry))
	g.cropPickerClick(b.x+4, b.y+4)
	if g.cropPicker || s.SeedSlot(r.CropRedBerry) != 8 || s.SelectedCrop != r.CropRedBerry || s.Hotbar[0] != r.QuickConstruction(r.Fence) {
		t.Fatal("wrong item bound")
	}
	for _, c := range r.Crops() {
		want := 1
		if c == r.CropWheat {
			want = 12
		}
		if s.BagQty(r.SeedItem(c)) != want {
			t.Fatalf("lost stock %s", c.Name())
		}
	}
	q := r.At(59, 94)
	s.Player = q.Add(0, -1).Center()
	g.dir = r.At(0, 1)
	g.pointer = false
	g.aim = q
	if err := g.stepRiver(riverInput{number: 8}, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if s.Use(r.Sow, q, g.dir, 0) != 1 || s.BagQty(r.SeedItem(r.CropRedBerry)) != 0 || s.Fields[q.ID()].Crop != r.CropRedBerry {
		t.Fatal("wrong consumed seed")
	}
	// Replenishing after depletion is not an equip/fallback or relocation.
	if !s.BuySeeds(r.CropRedBerry, 2) || s.SeedSlot(r.CropRedBerry) != 8 || s.BagQty(r.SeedItem(r.CropRedBerry)) != 2 || s.BagQty(r.SeedItem(r.CropPear)) != 1 {
		t.Fatal("restock lost identity")
	}
}
