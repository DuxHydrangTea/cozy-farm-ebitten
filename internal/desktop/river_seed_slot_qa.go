package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
)

// Native, disposable proof: town sale -> separate hotbar links -> actual world inputs.
// No player profile, stock invention or ad-hoc drawing in the capture.
func (g *riverGame) prepareSeedSlotProof(bag bool) error {
	s := g.s
	if err := g.qaTownSeedTrip(r.CropTomato, 5); err != nil {
		return err
	}
	if s.SeedSlot(r.CropWheat) != 2 || s.SeedSlot(r.CropTomato) != 6 || s.BagQty(r.SeedItem(r.CropTomato)) != 5 || s.Coins != 85 {
		return fmt.Errorf("seed proof: wrong stack after merchant")
	}
	g.guideOpen = false
	g.emptyRiverHand()
	for i, c := range []r.Crop{r.CropWheat, r.CropTomato} {
		q, dir := r.At(59, 94+i), r.At(0, 1)
		s.Player = q.Add(0, -1).Center()
		g.dir, g.aim, g.pointer = dir, q, false
		choose := riverInput{number: 2}
		if i == 1 {
			choose = riverInput{padDpad: riverPadLeft}
		}
		step := func(in riverInput) error { return g.stepRiver(in, 0, 0, false) }
		if err := step(choose); err != nil {
			return err
		}
		before := s.BagQty(r.SeedItem(c))
		if s.SelectedCrop != c || g.tool != r.Sow {
			return fmt.Errorf("seed proof: chose wrong species %v", c)
		}
		if err := step(riverInput{use: true, down: true}); err != nil {
			return err
		}
		for range 5 {
			if err := step(riverInput{down: true}); err != nil {
				return err
			}
		}
		for range 8 * poseTicks {
			if err := step(riverInput{}); err != nil {
				return err
			}
		}
		f := s.Fields[q.ID()]
		if !f.Planted || f.Crop != c || s.BagQty(r.SeedItem(c)) != before-1 {
			return fmt.Errorf("seed proof: world input did not plant %v at %v: field=%+v, bag=%d, aim=%v", c, q, f, s.BagQty(r.SeedItem(c)), g.aim)
		}
	}
	if s.BagQty(r.SeedItem(r.CropWheat)) != 11 || s.BagQty(r.SeedItem(r.CropTomato)) != 4 {
		return fmt.Errorf("seed proof: counts not conserved")
	}
	// Stage only the preview, using the same growth and watering rules. Both
	// crops are now recognizable and the avatar/inspection card do not cover them.
	for _, q := range []r.Cell{r.At(59, 94), r.At(59, 95)} {
		if err := qaGrow(s, q, .72); err != nil {
			return err
		}
	}
	s.Player = r.At(60, 93).Center()
	g.dir = r.At(1, 0)
	g.aim = r.At(61, 93)
	g.pointer = false
	g.follow.reset(s.Player)
	g.notice = 0
	if bag {
		g.openCropPicker()
	}
	return nil
}

// Own all 28 on one fresh state, with a construction link preserved.
// Click the real Next control and a card beyond the old 20-cell visibility cap.
func (g *riverGame) prepareSeedPageProof() error {
	s := g.s
	s.Coins = 1000
	if !s.Hotbar.Assign(s, 0, r.QuickConstruction(r.Fence)) {
		return fmt.Errorf("missing fence")
	}
	for _, c := range r.Crops() {
		if c == r.CropWheat {
			continue
		}
		if !s.BuySeeds(c, 1) {
			return fmt.Errorf("could not fill bag %s", c.Name())
		}
	}
	g.openCropPicker()
	if !g.cropPickerClick(seedPageNext.x+1, seedPageNext.y+1) {
		return fmt.Errorf("page control not hit")
	}
	first, end := g.seedPageBounds()
	if first != 20 || end != 28 {
		return fmt.Errorf("wrong page bounds %d..%d", first, end)
	}
	g.cropTarget = 2
	b := riverCropBox(int(r.CropPear))
	if !g.cropPickerClick(b.x+2, b.y+2) || g.cropPicker || g.s.PrimarySeed() != r.CropPear || g.s.Hotbar[0] != r.QuickConstruction(r.Fence) {
		return fmt.Errorf("page item selection failed or evicted fence")
	}
	g.openCropPicker()
	return nil
}
