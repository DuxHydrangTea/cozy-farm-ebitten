package desktop

import (
	"cozyfarm.local/golang/internal/actors"
	r "cozyfarm.local/golang/internal/world/river"
)

type riverUpgradeSwing struct {
	farm     *r.State
	aim, dir r.Cell
	tool     r.Tool
	tree     r.Object
	ready    uint8
}

func (g *riverGame) toolTargets(level int) []r.Target {
	if g.tool == r.Hoe && g.s.ToolUpgrades.Hoe == 1 {
		targets := g.s.EquippedHoeTargets(g.aim, g.dir)
		if a := g.swing; a != nil && a.upgrade.farm == g.s && a.upgrade.tool == r.Hoe &&
			a.upgrade.aim == g.aim && a.upgrade.dir == g.dir {
			// Freshly cleared cells that were blocked on release are not part of
			// this swing. An originally ready cell still must be ready at impact.
			for i := range targets {
				if a.upgrade.ready&(1<<i) == 0 {
					targets[i].Status = r.Invalid
				}
			}
		}
		return targets
	}
	return g.s.Targets(g.tool, g.aim, g.dir, level)
}

func (g *riverGame) lockRiverUpgradeSwing(action actors.Action) riverUpgradeSwing {
	a := riverUpgradeSwing{farm: g.s, aim: g.aim, dir: g.dir, tool: g.tool}
	if g.tool == r.Hoe && g.s.ToolUpgrades.Hoe == 1 {
		for i, t := range g.s.EquippedHoeTargets(g.aim, g.dir) {
			if t.Status == r.Ready {
				a.ready |= 1 << i
			}
		}
		return a
	}
	if action == actors.Chop {
		if i := g.s.Index(g.aim); i >= 0 && (g.s.ToolUpgrades.Axe == 1 || g.s.Objects[i].PlantedTree != nil) {
			a.tree = g.s.Objects[i]
			return a
		}
	}
	return riverUpgradeSwing{}
}

func (g *riverGame) impactRiverUpgrade(a riverUpgradeSwing) {
	if a.farm != g.s || g.s.InTown() || a.tool != g.tool || a.aim != g.aim || a.dir != g.dir {
		g.say("Mục tiêu đã đổi. Hãy nhắm lại.")
		return
	}
	if a.tool == r.Clear {
		i := g.s.Index(a.aim)
		if i < 0 || !sameRiverUpgradeTree(a.tree, g.s.Objects[i]) {
			g.say("Cây đã đổi. Hãy nhắm lại.")
			return
		}
	}
	g.applyTool(0)
}

func sameRiverUpgradeTree(a, b r.Object) bool {
	return plantedSwingID(a) == plantedSwingID(b) && a.IsTree() && b.IsTree() && a.Kind == b.Kind && a.Foot == b.Foot &&
		a.SubRow == b.SubRow && a.SubCol == b.SubCol && a.TypeID == b.TypeID &&
		a.ChopDamage == b.ChopDamage
}

func (g *riverGame) useRiverTool(level int) int {
	if g.tool != r.Hoe || g.s.ToolUpgrades.Hoe == 0 {
		return g.s.Use(g.tool, g.aim, g.dir, level)
	}
	n := 0
	for _, t := range g.toolTargets(level) {
		if t.Status == r.Ready {
			n += g.s.Use(r.Hoe, t.Cell, g.dir, 0)
		}
	}
	return n
}

func plantedSwingID(o r.Object) uint64 {
	if o.PlantedTree != nil {
		return o.PlantedTree.ID
	}
	return 0
}
