package desktop

import (
	"fmt"
	"strings"

	r "cozyfarm.local/golang/internal/world/river"
)

func (g *riverGame) affinityQAOpen() error {
	if g.path != "" {
		return fmt.Errorf("affinity QA must use synthetic farm")
	}
	g.townUI.bag = true
	g.townUI.fishingFocus = 4
	if !g.openTownAffinity() {
		return fmt.Errorf("diary failed to open from bag")
	}
	g.stepAffinityInput(riverCollectionInput{focused: true})
	return nil
}
func (g *riverGame) affinityQAClick(id int) error {
	for _, b := range g.affinityButtons() {
		if b.id == id && b.enabled {
			x, y := b.b.x+b.b.w/2, b.b.y+b.b.h/2
			g.stepAffinityInput(riverCollectionInput{focused: true, x: x, y: y})
			g.stepAffinityInput(riverCollectionInput{focused: true, x: x, y: y, press: true, down: true})
			g.stepAffinityInput(riverCollectionInput{focused: true, x: x, y: y, release: true})
			return nil
		}
	}
	return fmt.Errorf("affinity button %d not available", id)
}
func (g *riverGame) affinityQAMeet(id string) error {
	if id == "lien" || id == "hai" {
		service := "seed_shop"
		if id == "hai" {
			service = "produce_market"
		}
		_, at, err := townQACounter(service)
		if err != nil {
			return err
		}
		if err = g.townQAWalk(at); err != nil {
			return err
		}
		g.stepTown(riverInput{act: true}, false)
		if !g.townTrade.open || !g.s.ResidentMet(id) {
			return fmt.Errorf("counter failed %s", id)
		}
		g.townTradeBack()
		return nil
	}
	for retries := 0; retries < 6; retries++ {
		pos, ok := g.s.AffinityResidentPosition(id, g.affinityTick())
		if !ok {
			return fmt.Errorf("resident %s unavailable", id)
		}
		cell := r.Locate(pos)
		for _, d := range [][2]int{{1, 0}, {0, 1}, {-1, 0}, {0, -1}, {0, 0}} {
			// Only the regular walk/inertia and live greeting handler is used.
			if err := g.townQAWalk(cell.Add(d[0], d[1])); err != nil {
				continue
			}
			if g.s.NearbyResidentGreeting(g.affinityTick()) != id {
				continue
			}
			g.stepTown(riverInput{act: true}, false)
			if g.s.ResidentMet(id) {
				return nil
			}
		}
	}
	return fmt.Errorf("no normal greeting route to %s", id)
}
func (g *riverGame) prepareAffinityQA(scene string) (bool, error) {
	if !strings.HasPrefix(scene, "affinity-") {
		return false, nil
	}
	switch scene {
	case "affinity-empty", "affinity-talk", "affinity-diary", "affinity-gift-list", "affinity-preview", "affinity-receipt", "affinity-story", "affinity-story-long", "affinity-remote":
	default:
		return true, fmt.Errorf("unknown affinity scene %s", scene)
	}
	g.s.Minutes = 360
	g.s.Economy.Bag[r.ProduceItem(r.CropCarrot)] = 8
	g.s.Economy.Bag[r.EggItem] = 4
	g.s.Economy.Bag[r.ProduceItem(r.CropCabbage)] = 5
	g.s.Player = r.FarmTownGate().Center()
	if !g.travelTown() {
		return true, fmt.Errorf("town entry")
	}
	if scene == "affinity-empty" {
		return true, g.affinityQAOpen()
	}
	if scene == "affinity-talk" {
		return true, g.affinityQAMeet("hoa")
	}
	if err := g.affinityQAMeet("lien"); err != nil {
		return true, err
	}
	if scene == "affinity-remote" {
		if err := g.townQAWalk(r.TownExit()); err != nil {
			return true, err
		}
		return true, g.affinityQAOpen()
	}
	if err := g.affinityQAOpen(); err != nil {
		return true, err
	}
	if scene == "affinity-diary" {
		return true, nil
	}
	if scene == "affinity-story-long" {
		// Opt-in disposable layout witness only; the separate earned mốc25
		// journey below is still the gameplay progression test.
		rec := g.s.Economy.Affinity.Residents["lien"]
		rec.Score = 100
		g.s.Economy.Affinity.Residents["lien"] = rec
		return true, g.affinityQAClick(affStory + 3)
	}
	if err := g.affinityQAClick(affGift); err != nil {
		return true, err
	}
	if scene == "affinity-gift-list" {
		return true, nil
	}
	chooseCarrot := func() error {
		for i, item := range g.affinityGiftItems() {
			if item == r.ProduceItem(r.CropCarrot) && i < affinityGiftPageSize {
				return g.affinityQAClick(affItem + i)
			}
		}
		return fmt.Errorf("carrot gift not available in first page")
	}
	if err := chooseCarrot(); err != nil {
		return true, err
	}
	if scene == "affinity-preview" {
		return true, nil
	}
	if err := g.affinityQAClick(affConfirm); err != nil {
		return true, err
	}
	if scene == "affinity-receipt" {
		return true, nil
	}
	// Story sample reaches 25 via four real daily talk/liked-gift pairs,
	// then one genuine next-day talk. Never patch a score or mark unseen.
	for i := 0; i < 4; i++ {
		g.closeAffinity(false)
		g.s.Advance(r.Day)
		if err := g.affinityQAMeet("lien"); err != nil {
			return true, err
		}
		if err := g.affinityQAOpen(); err != nil {
			return true, err
		}
		if i == 3 {
			break
		}
		if err := g.affinityQAClick(affGift); err != nil {
			return true, err
		}
		if err := chooseCarrot(); err != nil {
			return true, err
		}
		if err := g.affinityQAClick(affConfirm); err != nil {
			return true, err
		}
	}
	if v := g.s.ResidentAffinity("lien", g.affinityTick()); v.Score != 25 || v.Stories[0].Seen {
		return true, fmt.Errorf("wrong story fixture %+v", v)
	}
	return true, g.affinityQAClick(affStory)
}
