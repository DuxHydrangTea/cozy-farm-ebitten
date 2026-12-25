package desktop

import (
	"fmt"
	"strings"

	r "cozyfarm.local/golang/internal/world/river"
)

// No-save fixture runs the actual gameplay and confirmation routes; only
// the stance, fixture seed and scripted button samples are predetermined.
func (g *riverGame) prepareRiverFishingQA(scene string) (bool, error) {
	if !strings.HasPrefix(scene, "fishing-") {
		return false, nil
	}
	if g.path != "" {
		return true, fmt.Errorf("%s: fishing QA requires a new unsaved state", scene)
	}
	switch scene {
	case "fishing-intro", "fishing-pond", "fishing-lake-pier", "fishing-river-bridge",
		"fishing-wait", "fishing-bite", "fishing-reel", "fishing-pending", "fishing-full", "fishing-claimed", "fishing-release", "fishing-assist":
	default:
		return true, fmt.Errorf("unknown fishing QA scene: %s", scene)
	}
	return true, g.runRiverFishingQA(scene)
}
func (g *riverGame) fishQAStance(spotID string) error {
	for _, spot := range r.FishingSpots() {
		if spot.ID != spotID {
			continue
		}
		if g.s.InTown() != (spot.Site == r.FishingTown) {
			if g.s.InTown() {
				g.s.Player = r.TownExit().Center()
			} else {
				g.s.Player = r.FarmTownGate().Center()
			}
			if !g.travelTown() {
				return fmt.Errorf("fishing QA: portal refused")
			}
		}
		g.s.Player = spot.Stance.Center()
		g.dir = r.At(-1, 0)
		g.aim = spot.Targets[0]
		g.follow.reset(g.s.Player)
		if got, ok := g.s.FishingSpotAt(r.FishNorth); !ok || got.ID != spot.ID {
			return fmt.Errorf("fishing QA: invalid stance %s", spotID)
		}
		return nil
	}
	return fmt.Errorf("unknown fishing spot: %s", spotID)
}
func (g *riverGame) fishQAStep(down bool) error {
	g.advanceRiverFrame()
	in := riverInput{fishRaw: riverFishingRawInput{Keyboard: down}}
	if g.s.InTown() {
		g.stepTown(in, false)
		return nil
	}
	return g.stepRiver(in, 0, 0, false)
}
func (g *riverGame) fishQAView() r.FishingView { v, _ := g.fishingStatus(); return v }
func (g *riverGame) fishQAUntil(tick int64) error {
	for int64(g.frame) < tick {
		if err := g.fishQAStep(false); err != nil {
			return err
		}
	}
	return nil
}
func (g *riverGame) runRiverFishingQA(scene string) error {
	s := g.s
	s.Minutes, s.Phase, s.Remaining = 720, 0, 200
	g.fishingSyncOwner()
	g.fishing.fixture = true
	if err := g.fishQAStance(r.FishingTownPond); err != nil {
		return err
	}
	g.fishingToggle()
	if g.fishing.panel != fishPanelIntro {
		return fmt.Errorf("fishing QA: intro not open")
	}
	if scene == "fishing-intro" {
		return nil
	}
	g.fishingPanelAction(fishChoiceClaim, false, false)
	if _, rod := g.fishingStatus(); !rod || !g.fishing.selected {
		return fmt.Errorf("fishing QA: intro failed")
	}
	spotID := r.FishingTownPond
	switch scene {
	case "fishing-lake-pier":
		spotID = r.FishingLakePier
	case "fishing-river-bridge":
		spotID = r.FishingRiverBridge
	}
	if spotID != r.FishingTownPond {
		if err := g.fishQAStance(spotID); err != nil {
			return err
		}
		g.fishingToggle()
	}
	if scene == "fishing-assist" {
		g.fishingCycleMode()
	}
	if err := g.fishQAStep(false); err != nil {
		return err
	}
	if err := g.fishQAStep(true); err != nil {
		return err
	}
	v := g.fishQAView()
	if v.Phase != r.FishingWaiting {
		return fmt.Errorf("fishing QA: cast failed at %s", spotID)
	}
	if scene == "fishing-pond" || scene == "fishing-lake-pier" || scene == "fishing-river-bridge" || scene == "fishing-wait" || scene == "fishing-assist" {
		return nil
	}
	if err := g.fishQAUntil(v.Deadline); err != nil {
		return err
	}
	v = g.fishQAView()
	if v.Phase != r.FishingBite {
		return fmt.Errorf("fishing QA: wait did not reach bite")
	}
	if scene == "fishing-bite" {
		return nil
	}
	if err := g.fishQAStep(true); err != nil {
		return err
	}
	v = g.fishQAView()
	if v.Phase != r.FishingReeling {
		return fmt.Errorf("fishing QA: hook failed")
	}
	if scene == "fishing-reel" {
		return nil
	}
	for i := 0; i < 2; i++ {
		v = g.fishQAView()
		if err := g.fishQAUntil(v.ReelTargetStart - 1); err != nil {
			return err
		}
		if err := g.fishQAStep(true); err != nil {
			return err
		}
		v = g.fishQAView()
		if i == 0 {
			if v.Phase != r.FishingReeling || v.ReelHits != 1 {
				return fmt.Errorf("fishing QA: reel miss")
			}
			if err := g.fishQAUntil(v.Deadline); err != nil {
				return err
			}
		}
	}
	v = g.fishQAView()
	if v.Pending == nil || g.fishing.panel != fishPanelCatch {
		return fmt.Errorf("fishing QA: pending did not open")
	}
	if scene == "fishing-pending" {
		return nil
	}
	if scene == "fishing-full" {
		s.Economy.Bag = map[r.FarmItem]int{r.RationItem: r.BagSlots * r.StackLimit}
	}
	choice := fishChoiceClaim
	if scene == "fishing-release" {
		choice = fishChoiceRelease
	}
	g.fishingPanelAction(choice, false, false)
	if g.fishing.panel != fishPanelConfirm {
		return fmt.Errorf("fishing QA: preview missing")
	}
	g.fishingPanelAction(fishChoiceClaim, false, false)
	v = g.fishQAView()
	switch scene {
	case "fishing-full":
		if v.Pending == nil || g.fishing.panel != fishPanelCatch || s.Economy.TransactionSeq != 0 {
			return fmt.Errorf("fishing QA: full bag lost catch")
		}
	case "fishing-claimed":
		if v.Pending != nil || s.Economy.TransactionSeq != 1 {
			return fmt.Errorf("fishing QA: claim failed")
		}
	case "fishing-release":
		if v.Pending != nil || s.Economy.TransactionSeq != 0 {
			return fmt.Errorf("fishing QA: release granted reward")
		}
	}
	return nil
}
