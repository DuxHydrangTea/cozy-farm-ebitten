package desktop

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"cozyfarm.local/golang/internal/actors"
	r "cozyfarm.local/golang/internal/world/river"
)

// The debug runner owns a fresh unsaved River. Reuse normal input/swing,
// reward, movement and dawn paths; only the starting time, stance and
// capacity-pressure setup are synthetic. No scene loads or writes a save.
func (g *riverGame) prepareSurfaceMiningQA(scene string) (bool, error) {
	switch scene {
	case "surface-mining-polish-reduced", "surface-mining-polish-rapid", "surface-mining-ready", "surface-mining-hit", "surface-mining-depleted", "surface-mining-full", "surface-mining-respawn":
	default:
		return false, nil
	}
	if g.path != "" {
		return true, fmt.Errorf("%s: requires an unsaved debug farm", scene)
	}
	if scene == "surface-mining-polish-reduced" {
		if g.ui == nil {
			g.ui = &Game{}
		}
		g.ui.reduced = true
		return true, g.runSurfaceMiningQA("surface-mining-polish-rapid")
	}
	return true, g.runSurfaceMiningQA(scene)
}

func (g *riverGame) runSurfaceMiningQA(scene string) error {
	s := g.s
	s.Minutes, s.Phase, s.Remaining = 720, 0, 200
	step := func(in riverInput) error { return g.stepRiver(in, 0, 0, false) }
	fail := func(why string) error { return fmt.Errorf("%s: %s", scene, why) }

	stone, ore := r.At(60, 88), r.At(64, 98)
	aimAt := func(p r.Cell, item r.FarmItem, remaining int) (r.SurfaceResource, error) {
		s.Player = p.Add(1, 0).Center()
		g.follow.reset(s.Player)
		g.dir, g.tool, g.moving = r.At(-1, 0), r.Clear, -1
		n, ok := s.SurfaceResourceAt(p)
		if remaining == 0 {
			remaining = n.Hits
		}
		if !s.Fits(s.Player) || !ok || n.Item != item || n.Remaining != remaining || s.SurfaceTarget(n) != r.Ready {
			return n, fail("authored site or approach is not ready")
		}
		if err := step(riverInput{}); err != nil {
			return n, err
		}
		if g.aim != p {
			return n, fail("did not aim at the authored site")
		}
		return n, nil
	}

	stand := func(p r.Cell, item r.FarmItem) (r.SurfaceResource, error) { return aimAt(p, item, 0) }

	hit := func(fillAfterQueue, holdImpact bool) error {
		if err := step(riverInput{use: true, down: true}); err != nil {
			return err
		}
		if g.swing != nil {
			return fail("held input queued a swing early")
		}
		if err := step(riverInput{}); err != nil {
			return err
		}
		if g.swing == nil || g.swing.action != actors.Mine || g.swing.mining.node.Anchor != g.aim {
			return fail("did not queue the genuine Mine swing")
		}
		if fillAfterQueue {
			s.Economy.Bag = map[r.FarmItem]int{r.RationItem: r.BagSlots * r.StackLimit}
		}
		ticks := 6 * poseTicks
		if holdImpact {
			ticks = poseTicks
		}
		for range ticks {
			if err := step(riverInput{}); err != nil {
				return err
			}
		}
		return nil
	}
	checkDepleted := func(n r.SurfaceResource, seq uint64) error {
		_, active := s.SurfaceResourceAt(n.Anchor)
		if active || !s.Fits(n.Anchor.Center()) || s.BagQty(n.Item) != n.Quantity || s.Economy.TransactionSeq != seq {
			return fail("depletion did not open the footprint and reward exactly once")
		}
		return nil
	}

	if scene == "surface-mining-polish-rapid" {
		// Prime both nearby authored sites before the final strikes.
		stone := r.At(65, 95)
		for _, target := range [...]struct {
			cell r.Cell
			item r.FarmItem
		}{{stone, r.StoneItem}, {ore, r.OreItem}} {
			n, err := stand(target.cell, target.item)
			if err != nil {
				return err
			}
			for range n.Hits - 1 {
				if err = hit(false, false); err != nil {
					return err
				}
			}
		}
		n, err := aimAt(stone, r.StoneItem, 1)
		if err != nil {
			return err
		}
		if err = hit(false, false); err != nil {
			return err
		}
		if err = checkDepleted(n, 1); err != nil {
			return err
		}
		// Run the real movement loop; never teleport between the two
		// committed pickups. Then target the ore with the live pointer.
		to := ore.Add(1, 0).Center()
		for i := 0; i < 35 && r.Locate(s.Player) != ore.Add(1, 0); i++ {
			d := to.Sub(s.Player)
			if err = g.stepRiver(riverInput{dx: math.Copysign(1, d.X), dy: math.Copysign(1, d.Y)}, 0, 0, true); err != nil {
				return err
			}
		}
		n, ok := s.SurfaceResourceAt(ore)
		if !ok || n.Remaining != 1 || s.SurfaceTarget(n) != r.Ready || r.Locate(s.Player) != ore.Add(1, 0) {
			return fail("could not run from south stone to south ore")
		}
		g.pointer = true
		aim := ore.Center()
		click := func(in riverInput) error {
			c := g.cameraPixels()
			return g.stepRiver(in, int(2*aim.X)-c.x, int(2*aim.Y)-c.y, false)
		}
		if err = click(riverInput{use: true, down: true}); err != nil {
			return err
		}
		if err = click(riverInput{}); err != nil {
			return err
		}
		for range poseTicks + 5 {
			if err = click(riverInput{}); err != nil {
				return err
			}
		}
		if err = checkDepleted(n, 2); err != nil {
			return err
		}
		if f := g.miningFeel; f.receipt[0].count != 2 || f.receipt[1].count != 2 || f.impact.id == "" {
			return fail("the rapid receipts or short pickup arc are missing")
		}
		return nil
	}

	if scene == "surface-mining-ready" || scene == "surface-mining-depleted" {
		n, err := stand(stone, r.StoneItem)
		if err != nil {
			return err
		}
		if scene == "surface-mining-ready" {
			g.debugCollision = true
			if s.Fits(n.Anchor.Center()) {
				return fail("ready stone has no ground collision")
			}
			return nil
		}
		for range n.Hits {
			if err := hit(false, false); err != nil {
				return err
			}
		}
		if err := checkDepleted(n, 1); err != nil {
			return err
		}
	}
	n, err := stand(ore, r.OreItem)
	if err != nil {
		return err
	}
	if scene == "surface-mining-hit" {
		if err := hit(false, true); err != nil {
			return err
		}
		after, ok := s.SurfaceResourceAt(ore)
		if !ok || after.Remaining != n.Hits-1 || s.BagQty(n.Item) != 0 ||
			s.Economy.TransactionSeq != 0 || len(g.effects) != 1 ||
			!strings.Contains(g.riverHUDText(false), fmt.Sprintf("Còn %d nhát", n.Hits-1)) {
			return fail("missing real first hit, damage notice or impact effect")
		}
		return nil
	}

	if scene == "surface-mining-full" {
		for range n.Hits - 1 {
			if err := hit(false, false); err != nil {
				return err
			}
		}
		last, ok := s.SurfaceResourceAt(ore)
		if !ok || last.Remaining != 1 {
			return fail("did not set up the final hit")
		}
		// Queue while capacity is available; fill it before the impact to
		// exercise the actual B0 commit guard, not just the preview guard.
		if err := hit(true, true); err != nil {
			return err
		}
		after, active := s.SurfaceResourceAt(ore)
		if !active || after != last || s.BagQty(n.Item) != 0 || s.Economy.TransactionSeq != 0 ||
			s.CanCarry(n.Item, n.Quantity) || !strings.Contains(g.riverHUDText(false), "Túi đầy") {
			return fail("blocked final hit paid, depleted, or did not show full-bag feedback")
		}
		return nil
	}

	for range n.Hits {
		if err := hit(false, false); err != nil {
			return err
		}
	}
	if scene == "surface-mining-depleted" {
		if err := checkDepleted(n, 2); err != nil {
			return err
		}
		g.openFarmPanel(farmShipping, -1)
		items := g.farmGridItems()
		stoneIndex, oreIndex := slices.Index(items, r.StoneItem), slices.Index(items, r.OreItem)
		if oreIndex < 0 || stoneIndex < 0 || oreIndex/8 != stoneIndex/8 {
			return fail("real Stone and Ore rewards do not share the visible All bag page")
		}
		g.selectShippingItem(items, oreIndex)
		return nil
	}
	if err := checkDepleted(n, 1); err != nil {
		return err
	}

	// Stand on the cleared site before it is due. Cross 06:00 through the
	// real clock with the footprint occupied; walking off must retry it.
	due := 0
	for _, d := range s.ResourceNodeDeltas {
		if d.ID == n.ID && d.Remaining == 0 {
			due = d.RespawnDay
		}
	}
	dawn := 360 + due*r.Day
	if due == 0 || dawn <= s.Minutes {
		return fail("mining did not schedule a future dawn")
	}
	s.Move(0, -r.Tile)
	if s.Player != ore.Center() {
		return fail("depleted site did not allow walking onto it")
	}
	s.Advance(dawn - 1 - s.Minutes)
	if _, active := s.SurfaceResourceAt(ore); active {
		return fail("node respawned before dawn")
	}
	s.Advance(1)
	if _, active := s.SurfaceResourceAt(ore); active || s.Minutes != dawn {
		return fail("occupied footprint should hold respawn at dawn")
	}
	s.Move(0, r.Tile)
	after, ok := s.SurfaceResourceAt(ore)
	if !ok || after.Remaining != n.Hits || s.Fits(ore.Center()) ||
		s.Player != ore.Add(1, 0).Center() || s.BagQty(n.Item) != n.Quantity || s.Economy.TransactionSeq != 1 {
		return fail("walking off did not restore the real node and collision without another reward")
	}
	g.follow.reset(s.Player)
	g.debugCollision = true
	g.notice = 0
	return step(riverInput{})
}
