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
		"fishing-wait", "fishing-bite", "fishing-reel", "fishing-pending", "fishing-full", "fishing-claimed", "fishing-release", "fishing-assist",
		"fishing-town-cast-early", "fishing-town-cast-mid", "fishing-town-cast-late", "fishing-town-reel-mid",
		"fishing-farm-cast-early", "fishing-farm-cast-mid", "fishing-farm-cast-late", "fishing-farm-reel-mid",
		"fishing-town-cast-reduced", "fishing-farm-reel-reduced", "fishing-town-bite-reduced", "fishing-farm-bite-reduced", "fishing-farm-layout-f8":
	case "fishing-guide-approach", "fishing-guide-water-edge", "fishing-guide-ready", "fishing-guide-equipped",
		"fishing-guide-approach-reduced", "fishing-guide-water-edge-reduced", "fishing-guide-ready-reduced", "fishing-guide-equipped-reduced":
		return true, g.runRiverFishingGuideQA(scene)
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
	case "fishing-lake-pier", "fishing-farm-cast-early", "fishing-farm-cast-mid", "fishing-farm-cast-late", "fishing-farm-reel-mid", "fishing-farm-reel-reduced", "fishing-farm-bite-reduced", "fishing-farm-layout-f8":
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
	if strings.HasSuffix(scene, "-reduced") {
		if g.ui == nil {
			g.ui = &Game{}
		}
		g.ui.reduced = true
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
	// Stop only after real accepted authority ticks. Each age lands on the
	// actual nine-column cast or eight-column reel strip used in Draw.
	castAge := int64(-1)
	switch scene {
	case "fishing-town-cast-early", "fishing-farm-cast-early", "fishing-town-cast-reduced":
		castAge = 0
	case "fishing-town-cast-mid", "fishing-farm-cast-mid":
		castAge = 24
	case "fishing-town-cast-late", "fishing-farm-cast-late", "fishing-pond", "fishing-lake-pier", "fishing-river-bridge", "fishing-wait", "fishing-assist":
		castAge = 48
	}
	if castAge >= 0 {
		if err := g.fishQAUntil(v.Tick + castAge); err != nil {
			return err
		}
		v = g.fishQAView()
		if v.Phase != r.FishingWaiting || v.Tick-g.fishing.castTick != castAge {
			return fmt.Errorf("fishing QA: cast age %d not reached", castAge)
		}
		return nil
	}
	if err := g.fishQAUntil(v.Deadline); err != nil {
		return err
	}
	v = g.fishQAView()
	if v.Phase != r.FishingBite {
		return fmt.Errorf("fishing QA: wait did not reach bite")
	}
	if scene == "fishing-bite" || scene == "fishing-town-bite-reduced" || scene == "fishing-farm-bite-reduced" {
		return nil
	}
	if err := g.fishQAStep(true); err != nil {
		return err
	}
	v = g.fishQAView()
	if v.Phase != r.FishingReeling {
		return fmt.Errorf("fishing QA: hook failed")
	}
	if scene == "fishing-reel" || scene == "fishing-town-reel-mid" || scene == "fishing-farm-reel-mid" || scene == "fishing-farm-reel-reduced" || scene == "fishing-farm-layout-f8" {
		if err := g.fishQAUntil(v.Tick + 36); err != nil {
			return err
		}
		v = g.fishQAView()
		if v.Phase != r.FishingReeling || v.Tick-g.fishing.phaseTick != 36 || v.ReelRound != 1 {
			return fmt.Errorf("fishing QA: mid-reel age not reached")
		}
		if scene == "fishing-farm-layout-f8" {
			g.toggleRiverCollision()
			g.mapPin.hasPin, g.mapPin.pin = true, r.Locate(g.s.Player)
		}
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

// Start on the adjacent public street, never at the center of the fishing
// stance. Driving production movement produces the same off-center arrival
// and overshot shoreline that a regular player can reach.
func (g *riverGame) fishQAPublicPondRoad() error {
	if !g.s.InTown() {
		g.s.Player = r.FarmTownGate().Center()
		if !g.travelTown() {
			return fmt.Errorf("fishing QA: portal refused")
		}
	}
	road := r.At(35, 119).Center()
	if !g.s.Fits(road) {
		return fmt.Errorf("fishing QA: pond approach road blocked")
	}
	g.s.Player = road
	g.dir = r.At(-1, 0)
	g.follow.reset(road)
	return nil
}

func (g *riverGame) fishQAWalkTown(axis float64, ticks int) {
	for range ticks {
		g.advanceRiverFrame()
		g.stepTown(riverInput{dy: axis}, false)
	}
}

func (g *riverGame) runRiverFishingGuideQA(scene string) error {
	g.s.Minutes, g.s.Phase, g.s.Remaining = 720, 0, 200
	g.fishingSyncOwner()
	g.fishing.fixture = true
	if err := g.fishQAPublicPondRoad(); err != nil {
		return err
	}
	if strings.HasSuffix(scene, "-reduced") {
		scene = strings.TrimSuffix(scene, "-reduced")
		if g.ui == nil {
			g.ui = &Game{}
		}
		g.ui.reduced = true
	}
	switch scene {
	case "fishing-guide-approach":
	case "fishing-guide-water-edge":
		g.fishQAWalkTown(-1, 60)
		if r.Locate(g.s.Player) != r.At(31, 119) || g.s.FishingCanIntroduce(r.FishingInput{Facing: r.FishNorth}) {
			return fmt.Errorf("fishing QA: shoreline overshoot not reproduced")
		}
	case "fishing-guide-ready", "fishing-guide-equipped":
		g.fishQAWalkTown(-1, 24)
		g.fishQAWalkTown(0, 8)
		spot, ok := g.s.FishingSpotAt(r.FishNorth)
		if !ok || spot.ID != r.FishingTownPond || g.s.Player.Y-spot.Stance.Center().Y <= 7 ||
			!g.s.FishingCanIntroduce(r.FishingInput{Facing: r.FishNorth}) {
			return fmt.Errorf("fishing QA: approach did not yield an eligible off-center stance: %v", g.s.Player)
		}
		if scene == "fishing-guide-equipped" {
			g.fishingToggle()
			if g.fishing.panel != fishPanelIntro {
				return fmt.Errorf("fishing QA: cannot open intro after public approach")
			}
			g.fishingPanelAccept(fishChoiceClaim, false, riverFishingRawInput{})
			if _, rod := g.fishingStatus(); !rod || !g.fishing.selected {
				return fmt.Errorf("fishing QA: intro did not auto-equip")
			}
		}
	}
	spot, nearby := g.fishingGuideSpot(g.fishingStatus())
	if !nearby || spot.ID != r.FishingTownPond {
		return fmt.Errorf("fishing QA: pond guide missing")
	}
	return nil
}
