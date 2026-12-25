package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/actors"
	r "cozyfarm.local/golang/internal/world/river"
)

func (g *riverGame) prepareForgeQA(scene string) (bool, error) {
	switch scene {
	case "forge-polish-reduced", "forge-polish-rapid", "forge-shop", "forge-review", "forge-bought", "forge-hoe-preview", "forge-hoe-impact", "forge-axe-hit":
	default:
		return false, nil
	}
	if g.path != "" {
		return true, fmt.Errorf("%s requires an unsaved River", scene)
	}
	if scene == "forge-polish-reduced" {
		if g.ui == nil {
			g.ui = &Game{}
		}
		g.ui.reduced = true
		scene = "forge-polish-rapid"
	}
	return true, g.runForgeQA(scene)
}

func (g *riverGame) runForgeQA(scene string) error {
	s := g.s
	s.Coins, s.Wood = 250, 25
	s.Economy.Bag[r.OreItem] = 8
	if err := g.prepareTownQA("town-square"); err != nil {
		return err
	}
	id, front, err := townQACounter("blacksmith")
	if err != nil {
		return err
	}
	if err = g.townQAWalk(front); err != nil {
		return err
	}
	s.Minutes, s.Phase, s.Remaining = 720, 0, 200
	if s.NearbyVenue() != id || !s.AtForge() {
		return fmt.Errorf("forge front unreachable")
	}
	g.stepTown(riverInput{act: true}, false)
	if g.forge.owner != s {
		return fmt.Errorf("interacting at the forge didn't open workshop")
	}
	if scene == "forge-shop" {
		return nil
	}
	hoe := scene == "forge-hoe-preview" || scene == "forge-hoe-impact"
	if hoe {
		g.forgeMove(1)
	}
	g.forgeActivate()
	if g.forge.ticket == nil || g.forge.confirm {
		return fmt.Errorf("review didn't start with safe focus")
	}
	if scene == "forge-review" {
		return nil
	}
	g.forgeMove(1)
	if !g.forgeActivate() || s.Economy.TransactionSeq != 1 || s.Coins != 130 || s.Wood != 15 || s.BagQty(r.OreItem) != 4 {
		return fmt.Errorf("upgrade wasn't purchased atomically")
	}
	if scene == "forge-polish-rapid" {
		for range 10 {
			g.forge.advanceReceipts()
		}
		g.forgeMove(1)
		g.forgeReview()
		g.forgeMove(1)
		if !g.forgeActivate() || !g.forge.receipts[0].visible() || !g.forge.receipts[1].visible() ||
			s.Coins != 10 || s.Wood != 5 || s.BagQty(r.OreItem) != 0 || s.Economy.TransactionSeq != 2 {
			return fmt.Errorf("rapid forge purchases did not each update their card and actual debits")
		}
		return nil
	}
	if scene == "forge-bought" {
		return nil
	}
	g.forgeBack()
	if err = g.townQAWalk(r.TownExit()); err != nil {
		return err
	}
	g.stepTown(riverInput{act: true}, false)
	if s.InTown() {
		return fmt.Errorf("forge QA could not return to farm")
	}
	if !hoe {
		q, err := g.prepareWoodWalk()
		if err != nil {
			return err
		}
		g.pointer = false
		s.Player = q.Add(1, 0).Center()
		g.follow.reset(s.Player)
		if err = g.forgeQASwing(actors.Chop); err != nil {
			return err
		}
		i := s.Index(q)
		if i < 0 || s.Objects[i].ChopDamage != 1 || s.TreeStrikesRemaining(s.Objects[i]) != 1 || len(s.WoodDrops) != 0 {
			return fmt.Errorf("tier-1 first strike did not leave one hit")
		}
		return nil
	}
	if !g.stageForgeHoePair() {
		return fmt.Errorf("no playable near-yard hoe strip")
	}
	if scene == "forge-hoe-preview" {
		return nil
	}
	if err = g.forgeQASwing(actors.Till); err != nil {
		return err
	}
	for _, p := range []r.Cell{g.aim, g.aim.Add(g.dir.Row, g.dir.Col)} {
		if plot, ok := s.Fields[p.ID()]; !ok || plot.Bare {
			return fmt.Errorf("hoe swing didn't till %v", p)
		}
	}
	return nil
}

func (g *riverGame) stageForgeHoePair() bool {
	s := g.s
	// QA only: choose a currently clear pair in the starter yard, using the
	// same reach/footprint tests as the live preview rather than painting soil.
	for row := 56; row < 64; row++ {
		for col := 87; col < 106; col++ {
			p, facing := r.At(row, col), r.At(-1, 0)
			s.Player = p.Add(1, 0).Center()
			targets := s.EquippedHoeTargets(p, facing)
			if s.Fits(s.Player) && len(targets) == 2 && targets[0].Status == r.Ready && targets[1].Status == r.Ready {
				g.follow.reset(s.Player)
				g.dir, g.aim, g.tool, g.moving = facing, p, r.Hoe, -1
				g.pointer = false
				return true
			}
		}
	}
	return false
}

func (g *riverGame) forgeQASwing(want actors.Action) error {
	step := func(in riverInput) error { return g.stepRiver(in, 0, 0, false) }
	if err := step(riverInput{use: true, down: true}); err != nil {
		return err
	}
	if g.swing != nil {
		return fmt.Errorf("held input queued tool swing")
	}
	if err := step(riverInput{}); err != nil {
		return err
	}
	if g.swing == nil || g.swing.action != want || g.swing.upgrade.farm != g.s {
		return fmt.Errorf("upgrade swing didn't lock on release")
	}
	for range poseTicks {
		if err := step(riverInput{}); err != nil {
			return err
		}
	}
	return nil
}
