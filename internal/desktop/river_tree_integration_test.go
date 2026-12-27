package desktop

import (
	"bytes"
	"encoding/json"
	"testing"

	"cozyfarm.local/golang/internal/actors"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func treeIntegrationPlace(t *testing.T, g *riverGame, at r.Cell) r.TreeView {
	t.Helper()
	req := r.TreeActionRequest{Action: r.TreePlace, Species: "tree.oak", ToCell: at}
	tk, err := g.s.BeginTreeAction(req)
	if err != nil {
		q, _ := g.s.QuoteTreeAction(req)
		t.Fatal(q, err)
	}
	result, err := g.s.CommitTreeAction(tk)
	if err != nil {
		t.Fatal(err)
	}
	return result.Tree
}
func TestTreeIntegratedBothAxeTiersLockAndActualImpact(t *testing.T) {
	for _, tier := range []int{0, 1} {
		t.Run(string(rune('0'+tier)), func(t *testing.T) {
			g := farmCheckGame()
			s := g.s
			s.Forestry = &r.ForestryState{Stock: map[string]int{"tree.oak": 2}}
			s.Version = r.ForestrySaveVersion
			s.ToolUpgrades.Axe = uint8(tier)
			// Geometry uses real typed placement; tiny in-memory art is sufficient
			// for projection/impact tests and never stands in for owner visuals.
			g.art = map[string]*e.Image{"forestry.oak.small": e.NewImage(12, 20), "oak": e.NewImage(41, 63)}
			defer func() {
				for _, im := range g.art {
					im.Deallocate()
				}
			}()
			var at r.Cell
			found := false
			for row := 70; row <= 93 && !found; row++ {
				for col := 108; col <= 136; col++ {
					p := r.At(row, col)
					if !s.Fits(p.Add(1, 0).Center()) {
						continue
					}
					if _, err := s.QuoteTreeAction(r.TreeActionRequest{Action: r.TreePlace, Species: "tree.oak", ToCell: p}); err == nil {
						at = p
						found = true
						break
					}
				}
			}
			if !found {
				t.Fatal("legal site")
			}
			old := treeIntegrationPlace(t, g, at)
			g.tool, g.aim, g.dir = r.Clear, at, r.At(-1, 0)
			s.Player = at.Add(1, 0).Center()
			swing := g.lockRiverUpgradeSwing(actors.Chop)
			if swing.farm != s {
				t.Fatal("both tiers must bind planted target")
			}
			req := r.TreeActionRequest{Action: r.TreeReturn, TreeID: old.ID, FromCell: at}
			ticket, err := s.BeginTreeAction(req)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.CommitTreeAction(ticket); err != nil {
				t.Fatal(err)
			}
			replacement := treeIntegrationPlace(t, g, at)
			if replacement.ID == old.ID {
				t.Fatal("identity reused")
			}
			before, _ := json.Marshal(s)
			g.impactRiverUpgrade(swing)
			after, _ := json.Marshal(s)
			if !bytes.Equal(before, after) || g.treeFX.n != 0 {
				t.Fatal("stale hit changed replacement or generated FX")
			}
			// Valid immature final hit yields no wood and one exact stage ghost,
			// with no duplicate old field effect.
			g.impactRiverUpgrade(g.lockRiverUpgradeSwing(actors.Chop))
			if s.Index(at) >= 0 || g.treeFX.n != 1 || !g.treeFX.hits[0].fallen || g.treeFX.hits[0].before.art != "forestry.oak.small" || len(g.effects) != 0 || len(s.WoodDrops) != 0 {
				t.Fatal("immature impact mismatch")
			}
			// Mature surviving strike consumes damage and shakes the same root.
			tree := treeIntegrationPlace(t, g, at)
			s.Advance(tree.MatureDawn*r.Day + 360 - s.Minutes)
			g.treeFX.settle()
			g.effects = nil
			g.impactRiverUpgrade(g.lockRiverUpgradeSwing(actors.Chop))
			i := s.Index(at)
			if i < 0 || s.Objects[i].ChopDamage != 1 || g.treeFX.n != 1 || g.treeFX.hits[0].fallen || len(g.effects) != 0 {
				t.Fatal("mature survivor mismatch")
			}
			snap := g.treeFXSnapshot(s.Objects[i])
			if g.treeFX.tip(s, snap, false, false) == 0 || g.treeFX.tip(s, snap, true, false) != 0 || g.treeFX.tip(s, snap, false, true) != 0 {
				t.Fatal("live/export/reduced motion mismatch")
			}
		})
	}
}
