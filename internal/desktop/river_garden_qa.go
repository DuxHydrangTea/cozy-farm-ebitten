package desktop

import (
	"fmt"
	"strings"

	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
)

func (g *riverGame) gardenQAClick(id int) error {
	for _, b := range g.gardenButtons() {
		if b.id == id && b.enabled {
			x, y := b.b.x+b.b.w/2, b.b.y+b.b.h/2
			g.stepGardenInput(riverCollectionInput{focused: true, x: x, y: y})
			g.stepGardenInput(riverCollectionInput{focused: true, press: true, down: true, x: x, y: y})
			g.stepGardenInput(riverCollectionInput{focused: true, release: true, x: x, y: y})
			return nil
		}
	}
	return fmt.Errorf("garden control %d unavailable", id)
}
func (g *riverGame) gardenQABoard() error {
	for _, f := range rc.Active().Town.Fixtures {
		if f.ID == r.GardenBoardID && f.Service == "talk" && f.Approach != nil {
			if err := g.townQAWalk(r.At(f.Approach[0], f.Approach[1])); err != nil {
				return err
			}
			if g.s.NearbyVenue() != r.GardenBoardID {
				return fmt.Errorf("not at actual garden board")
			}
			g.stepTown(riverInput{act: true}, false)
			if !g.gardenModal() {
				return fmt.Errorf("board failed to open on E/X")
			}
			g.stepGardenInput(riverCollectionInput{focused: true})
			return nil
		}
	}
	return fmt.Errorf("authored garden board missing")
}
func (g *riverGame) gardenQADonate(i int, maxQty bool) error {
	if err := g.gardenQAClick(gardenLine + i); err != nil {
		return err
	}
	if maxQty {
		for _, b := range g.gardenButtons() {
			if b.id == gardenMax && b.enabled {
				if err := g.gardenQAClick(gardenMax); err != nil {
					return err
				}
				break
			}
		}
	}
	if err := g.gardenQAClick(gardenPreview); err != nil {
		return err
	}
	return g.gardenQAClick(gardenConfirm)
}
func (g *riverGame) prepareGardenQA(scene string) (bool, error) {
	if !strings.HasPrefix(scene, "garden-") {
		return false, nil
	}
	switch scene {
	case "garden-funding", "garden-preview", "garden-partial", "garden-construction", "garden-completed", "garden-claim-preview", "garden-claimed", "garden-full", "garden-map", "garden-inauguration":
	default:
		return true, fmt.Errorf("unknown garden scene %s", scene)
	}
	if g.path != "" {
		return true, fmt.Errorf("garden QA requires disposable farm")
	}
	s := g.s
	s.Wood = 30
	s.Coins = 200
	s.Economy.Bag[r.StoneItem] = 10
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 8
	s.Minutes = 360
	s.Player = r.FarmTownGate().Center()
	if !g.travelTown() {
		return true, fmt.Errorf("town entry")
	}
	if err := g.gardenQABoard(); err != nil {
		return true, err
	}
	if scene == "garden-funding" {
		return true, nil
	}
	if scene == "garden-map" {
		g.closeGardenBoard()
		g.mapOpen = true
		return true, nil
	}
	if scene == "garden-preview" {
		if err := g.gardenQAClick(gardenPlus); err != nil {
			return true, err
		}
		return true, g.gardenQAClick(gardenPreview)
	}
	if scene == "garden-partial" {
		return true, g.gardenQADonate(0, false)
	}
	for i := 0; i < 4; i++ {
		if err := g.gardenQADonate(i, true); err != nil {
			return true, err
		}
	}
	if s.CommunityGardenView().Phase != r.GardenConstruction {
		return true, fmt.Errorf("funding did not complete")
	}
	if scene == "garden-construction" {
		return true, nil
	}
	// Only the actual state clock reaches the completion time. No edit to phase.
	g.closeGardenBoard()
	s.Advance(s.CommunityGardenView().ReadyMinute - s.Minutes)
	if s.CommunityGardenView().Phase != r.GardenCompleted {
		return true, fmt.Errorf("dawn construction failed")
	}
	if scene == "garden-inauguration" {
		g.notice = 0
		// Qa capture of the actual world after deliberate live observation.
		g.observeGardenInauguration()
		if s.CommunityGardenView().InaugurationPending {
			return true, fmt.Errorf("garden not in visible authored camera")
		}
		return true, nil
	}
	if err := g.gardenQABoard(); err != nil {
		return true, err
	}
	if scene == "garden-completed" {
		return true, nil
	}
	if scene == "garden-full" {
		s.Economy.Bag = map[r.FarmItem]int{r.StoneItem: r.BagSlots * r.StackLimit}
		return true, nil
	}
	if err := g.gardenQAClick(gardenClaim); err != nil {
		return true, err
	}
	if scene == "garden-claim-preview" {
		return true, nil
	}
	return true, g.gardenQAClick(gardenConfirm)
}
