package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	"math"
	"strings"
)

// Synthetic QA owns only a fresh unsaved farm. The journal is reached through
// the normal bag transition and every selection uses the actual input gate.
func (g *riverGame) collectionQAOpen() error {
	if g.path != "" {
		return fmt.Errorf("collection QA must not access a profile")
	}
	if g.s.InTown() {
		g.townUI.bag = true
		g.townUI.fishingFocus = 3
		g.openTownCollectionPanel()
	} else {
		g.openRiverBag()
		g.invAction(invCollection)
	}
	if !g.collectionModal() {
		return fmt.Errorf("collection failed to open via bag")
	}
	g.journalUI.fixture = true
	g.stepCollectionInput(riverCollectionInput{focused: true}, nil)
	return nil
}
func (g *riverGame) collectionQAClick(id string) error {
	c, ok := collectionFind(g.collectionControls(g.collectionProject()), id)
	if !ok {
		return fmt.Errorf("collection QA target not actionable: %s", id)
	}
	x, y := c.b.x+c.b.w/2, c.b.y+c.b.h/2
	g.stepCollectionInput(riverCollectionInput{focused: true, x: x, y: y}, nil)
	g.stepCollectionInput(riverCollectionInput{focused: true, press: true, down: true, x: x, y: y}, nil)
	g.stepCollectionInput(riverCollectionInput{focused: true, release: true, x: x, y: y}, nil)
	return nil
}
func (g *riverGame) collectionQAConfirm(id string) error {
	if err := g.collectionQAClick(id); err != nil {
		return err
	}
	if g.journalUI.preview.action != id || g.journalUI.focus != "back" {
		return fmt.Errorf("collection preview missing or default confirm: %s", id)
	}
	if err := g.collectionQAClick("accept"); err != nil {
		return err
	}
	return nil
}
func (g *riverGame) collectionQAEnterTown(stance r.Cell) error {
	a := rc.Active().Town.Portal.FarmArrival
	if err := g.townQAWalk(r.At(a[0], a[1])); err != nil {
		return err
	}
	if !g.s.NearTravel() {
		return fmt.Errorf("collection QA gate unreachable")
	}
	in := riverInput{act: true}
	g.advanceRiverInputFrame(&in)
	if err := g.stepRiver(in, 0, 0, false); err != nil {
		return err
	}
	if !g.s.InTown() {
		return fmt.Errorf("collection QA real portal failed")
	}
	if err := g.townQAWalk(stance); err != nil {
		return err
	}
	g.follow.reset(g.s.Player)
	return nil
}
func (g *riverGame) collectionQAClock(minute int) {
	delta := (minute - g.s.Minutes%r.Day + r.Day) % r.Day
	g.s.Advance(delta)
}

// Fixtures use earned discoveries rather than setting milestone counters. The
// expanded processed catalog needs three distinct discoveries for its 25% tier.
func collectionQAProcessed(s *r.State, reward bool) error {
	s.Minutes = 360
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 3
	if !s.ProcessFarmBatch(1, 3) || s.Collection == nil {
		return fmt.Errorf("collection QA flour batch didn't record acquisition")
	}
	if !reward {
		return nil
	}
	s.Economy.Bag[r.MilkItem] = 1
	if !s.ProcessFarmBatch(2, 1) {
		return fmt.Errorf("collection QA cheese batch failed")
	}
	s.Economy.Bag[r.EggItem] = 2
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		return fmt.Errorf("collection QA couldn't enter town")
	}
	s.Player = r.At(16, 6).Center()
	if id, _ := s.GreetResident(0); id != r.KitchenChef {
		return fmt.Errorf("collection QA couldn't greet Chef")
	}
	s.Player = r.At(13, 24).Center()
	start, err := s.PreviewKitchenStart(r.CookingOmelette, []r.FarmItem{r.EggItem}, 1)
	if err != nil {
		return err
	}
	if _, err = s.CommitKitchen(start); err != nil {
		return err
	}
	job := s.KitchenJobs()[0]
	s.Advance(job.ReadyMinute - s.Minutes)
	claim, err := s.PreviewKitchenCollect(job.ID)
	if err != nil {
		return err
	}
	if _, err = s.CommitKitchen(claim); err != nil {
		return err
	}
	s.Player = r.TownExit().Center()
	if !s.TryTravel() {
		return fmt.Errorf("collection QA couldn't return to farm")
	}
	return nil
}

func (g *riverGame) prepareCollectionQA(scene string) (bool, error) {
	if !strings.HasPrefix(scene, "collection-") {
		return false, nil
	}
	if g.path != "" {
		return true, fmt.Errorf("collection QA needs no-save fixture")
	}
	if strings.HasSuffix(scene, "-reduced") {
		g.ui.reduced = true
		scene = strings.TrimSuffix(scene, "-reduced")
	}
	s := g.s
	switch scene {
	case "collection-empty", "collection-owned":
		if scene == "collection-owned" {
			s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 2
		}
		if err := g.collectionQAOpen(); err != nil {
			return true, err
		}
		if s.Collection != nil {
			return true, fmt.Errorf("book opening invented history")
		}
		if scene == "collection-owned" { // Wheat is near the end of alphabetically stable crop IDs.
			v := g.collectionProject()
			for i, entry := range v.group.Entries {
				if entry.ID == "crop.wheat" {
					g.journalUI.page = i / collectionPageSize
					g.journalUI.selected = entry.ID
					break
				}
			}
			g.collectionSync()
		}
		return true, nil
	case "collection-partial", "collection-claimed", "collection-wallet-full", "collection-confirm":
		if err := collectionQAProcessed(s, scene != "collection-partial"); err != nil {
			return true, err
		}
		if scene == "collection-wallet-full" {
			s.Coins = math.MaxInt
		}
		if err := g.collectionQAOpen(); err != nil {
			return true, err
		}
		if err := g.collectionQAClick("group:processed"); err != nil {
			return true, err
		}
		g.collectionFocus("entry:food.flour")
		if scene == "collection-confirm" {
			return true, g.collectionQAClick("claim:processed:25")
		}
		if scene == "collection-claimed" || scene == "collection-wallet-full" {
			before := s.Coins
			if err := g.collectionQAConfirm("claim:processed:25"); err != nil {
				return true, err
			}
			m := s.Collection.Milestones["processed:25"].Claimed
			if scene == "collection-claimed" {
				if !m || s.Coins != before+10 {
					return true, fmt.Errorf("claim did not pay exact reward")
				}
			} else if m || s.Coins != before || g.journalUI.message == "" {
				return true, fmt.Errorf("wallet cap did not preserve pending")
			}
		}
		return true, nil
	}
	if !strings.HasPrefix(scene, "collection-nature-") {
		return true, fmt.Errorf("unknown collection QA scene %s", scene)
	}
	if !g.collectionNatureReady {
		return true, fmt.Errorf("collection nature QA requires all four audited local crops and distinct butterfly frames")
	}
	name := strings.TrimPrefix(scene, "collection-nature-")
	stance, fixture := r.At(19, 10), "garden-butterfly"
	switch name {
	case "blue":
		stance, fixture = r.At(19, 28), "central-cluster-b"
	case "pink":
		stance, fixture = r.At(20, 18), "central-cluster-a"
	case "too-far":
		stance = r.At(32, 24)
	case "blocked-sweep":
		stance = r.At(18, 10)
	}
	if err := g.collectionQAEnterTown(stance); err != nil {
		return true, err
	}
	minute := 637
	switch name {
	case "0659":
		minute = 419
	case "0700":
		minute = 420
	case "1759":
		minute = 1079
	case "1800":
		minute = 1080
	}
	if name == "blocked-sweep" {
		// Continuous verified movement to the real planter-side probe; the
		// anchor is within reach distance but the swept path is obstructed.
		for _, target := range []world.Vec{{X: 168, Y: 292}, {X: 176, Y: 292}} {
			for tick := 0; tick < 50; tick++ {
				d := target.Sub(s.Player)
				if math.Hypot(d.X, d.Y) < .02 {
					break
				}
				s.Move(max(-1., min(1., d.X)), max(-1., min(1., d.Y)))
			}
		}
		if math.Hypot(s.Player.X-176, s.Player.Y-292) > .05 || !s.Fits(s.Player) {
			return true, fmt.Errorf("blocked-sweep stance unreachable: %v", s.Player)
		}
		g.follow.reset(s.Player)
	}
	g.collectionQAClock(minute)
	if name == "rain" {
		found := false
		for range 12 * r.Day {
			if s.Minutes%r.Day >= 420 && s.Minutes%r.Day < 1080 && s.Rain() > 0 {
				found = true
				break
			}
			s.Advance(1)
		}
		if !found {
			return true, fmt.Errorf("no natural rain in observation hours")
		}
	}
	if err := g.collectionQAOpen(); err != nil {
		return true, err
	}
	if err := g.collectionQAClick("group:nature"); err != nil {
		return true, err
	}
	obs := g.collectionProject().obs
	has := func(id string) bool {
		for _, o := range obs {
			if o.ID == id {
				return true
			}
		}
		return false
	}
	switch name {
	case "0659", "1800":
		if len(obs) != 1 || !has("meadow-gold") || has("garden-butterfly") {
			return true, fmt.Errorf("butterfly outside hours: %+v", obs)
		}
	case "too-far", "blocked-sweep":
		if len(obs) != 0 {
			return true, fmt.Errorf("unsafe observation offers: %+v", obs)
		}
	case "pair":
		if len(obs) != 2 || !has("meadow-gold") || !has("garden-butterfly") {
			return true, fmt.Errorf("pair not independently offered: %+v", obs)
		}
		if err := g.collectionQAConfirm("observe:meadow-gold"); err != nil {
			return true, err
		}
		if err := g.collectionQAConfirm("observe:garden-butterfly"); err != nil {
			return true, err
		}
		if s.Collection == nil || s.Collection.Discoveries["nature.flower-purple"].Quantity != 1 || s.Collection.Discoveries["nature.butterfly"].Quantity != 1 {
			return true, fmt.Errorf("pair incorrectly merged/replayed")
		}
	case "blue", "pink", "0700", "1759", "rain", "repeat":
		if !has(fixture) {
			return true, fmt.Errorf("fixture missing at actual feet/hour: %+v", obs)
		}
		if err := g.collectionQAConfirm("observe:" + fixture); err != nil {
			return true, err
		}
		if s.Collection == nil || s.Collection.Cursor != 1 {
			return true, fmt.Errorf("first observation failed")
		}
		if _, ok := collectionFind(g.collectionControls(g.collectionProject()), "observe:"+fixture); ok {
			return true, fmt.Errorf("same-day repeat still actionable")
		}
	default:
		return true, fmt.Errorf("unknown collection nature QA scene %s", name)
	}
	fmt.Printf("PASS: collection %s actual walked feet=(%.2f,%.2f) minute=%d options=%d reduced=%t\n", name, s.Player.X, s.Player.Y, s.Minutes, len(obs), g.ui.reduced)
	return true, nil
}
