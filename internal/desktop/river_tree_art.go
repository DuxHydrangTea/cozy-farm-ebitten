package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// riverTreeVisual is a read-only projection. Coordinates are integer native
// world pixels, relative to the upright cropped image, not the atlas cell.
// Root/ground sorting and growth are owned by the simulation, not artwork.
type riverTreeVisual struct {
	key            string
	pivotX, pivotY int
	pin            int // source-relative first fully stationary row for impact bend
}

func (v riverTreeVisual) origin(anchor world.Vec, ox, oy int) (int, int) {
	return int(anchor.X) - ox - v.pivotX, int(anchor.Y) - oy - v.pivotY
}

type riverTreeStageArt struct {
	species string
	stage   int // 0 small, 1 medium, 2 mature; desktop maps the domain projection
	path    string
	source  [4]int // x,y,width,height; upright middle frame only
	visual  riverTreeVisual
}

// Exact existing licensed sheet geometry. Small/Medium use the upright cell,
// not the stump or disconnected crown. Mature keys intentionally match the
// existing farm object renderer; perimeter treeart is not touched.
var riverTreeStageArtTable = [...]riverTreeStageArt{
	{"tree.oak", 0, "Trees/Small_Oak_Tree.png", [4]int{42, 32, 12, 20}, riverTreeVisual{"forestry.oak.small", 6, 16, 12}},
	{"tree.oak", 1, "Trees/Medium_Oak_Tree.png", [4]int{37, 3, 23, 34}, riverTreeVisual{"forestry.oak.mid", 11, 29, 25}},
	{"tree.oak", 2, "Trees/Big_Oak_Tree.png", [4]int{75, 9, 41, 63}, riverTreeVisual{"oak", 21, 55, 49}},
	{"tree.birch", 0, "Trees/Small_Birch_Tree.png", [4]int{41, 31, 14, 22}, riverTreeVisual{"forestry.birch.small", 7, 17, 13}},
	{"tree.birch", 1, "Trees/Medium_Birch_Tree.png", [4]int{40, 0, 15, 37}, riverTreeVisual{"forestry.birch.mid", 8, 32, 28}},
	{"tree.birch", 2, "Trees/Big_Birch_Tree.png", [4]int{33, 1, 30, 69}, riverTreeVisual{"birch", 16, 63, 57}},
	{"tree.spruce", 0, "Trees/Small_Spruce_Tree.png", [4]int{42, 33, 12, 19}, riverTreeVisual{"forestry.spruce.small", 6, 15, 11}},
	{"tree.spruce", 1, "Trees/Medium_Spruce_Tree.png", [4]int{40, 0, 17, 37}, riverTreeVisual{"forestry.spruce.mid", 8, 32, 28}},
	{"tree.spruce", 2, "Trees/Big_Spruce_tree.png", [4]int{78, 3, 36, 69}, riverTreeVisual{"spruce", 19, 61, 55}},
}

// Keys are additional content sprite registrations; mature keys are already
// present. Return a fresh slice so callers cannot mutate the fixed table.
func riverTreeStageSpriteSpecs() []rc.SpriteSpec {
	out := make([]rc.SpriteSpec, 0, 6)
	for _, a := range riverTreeStageArtTable {
		if a.stage < 2 {
			out = append(out, rc.SpriteSpec{ID: a.visual.key, Path: a.path, Source: a.source})
		}
	}
	return out
}

func riverTreeStageVisual(typeID string, stage int) (riverTreeVisual, bool) {
	for _, a := range riverTreeStageArtTable {
		if a.species == typeID && a.stage == stage {
			return a.visual, true
		}
	}
	return riverTreeVisual{}, false
}

// Preserve the existing resolved natural/mature positioning, including custom
// content crops. This is equivalent to riverObjectWithLamp's old math.
// Use this for mature planted trees as well; they share the canonical key.
func riverTreeLegacyVisual(o r.Object, w, h int) riverTreeVisual {
	tr := o.TreeGround()
	sp := r.ObjectSpecFor(o.Kind)
	x := w/2 - sp.DrawShift[0] - tr.DrawDX
	y := h - r.Tile/2 - sp.DrawShift[1] - tr.DrawDY
	return riverTreeVisual{tr.Key, x, y, max(1, y-6)}
}

// One stage projection drives live sprites, ghost placement, clipping and
// impact snapshots. Absolute dawn thresholds also work for unplaced ghosts.
func (g *riverGame) treeVisualFor(o r.Object) (riverTreeVisual, *e.Image) {
	if o.PlantedTree != nil && g.s != nil {
		stage := r.TreeYoung
		day := g.s.NextDawnDay() - 1
		if day >= o.PlantedTree.MatureDawn {
			stage = r.TreeMature
		} else if day >= o.PlantedTree.MidDawn {
			stage = r.TreeMid
		}
		if stage != r.TreeMature {
			if visual, ok := riverTreeStageVisual(o.TypeID, int(stage-r.TreeYoung)); ok {
				return visual, g.art[visual.key]
			}
		}
	}
	key := o.TreeGround().Key
	im := g.art[key]
	if im == nil {
		return riverTreeVisual{}, nil
	}
	return riverTreeLegacyVisual(o, im.Bounds().Dx(), im.Bounds().Dy()), im
}
func (g *riverGame) treeFXSnapshot(o r.Object) riverTreeFXSnapshot {
	visual, im := g.treeVisualFor(o)
	if im == nil {
		return riverTreeFXSnapshot{}
	}
	x, y := visual.origin(o.Anchor(), 0, 0)
	return riverTreeFXSnapshotFor(o, plantedSwingID(o), visual.key, o.LeafSprite(), x, y, groundY(o), 0, visual.pin)
}
func (g *riverGame) treeImpactSnapshot() riverTreeFXSnapshot {
	if g.s == nil || g.tool != r.Clear || !g.aim.Valid() {
		return riverTreeFXSnapshot{}
	}
	i := g.s.Index(g.aim)
	if i < 0 || !g.s.Objects[i].IsTree() {
		return riverTreeFXSnapshot{}
	}
	return g.treeFXSnapshot(g.s.Objects[i])
}
func (g *riverGame) treeReduced() bool { return g.ui != nil && g.ui.reduced }
func (g *riverGame) settleTreeFX(focused bool) {
	if !focused || g.s == nil || g.s.InTown() || g.s.InInterior() || g.treeReduced() || g.fishingOtherModal() || g.saveExit.open || g.treeFX.owner != nil && g.treeFX.owner != g.s {
		g.treeFX.settle()
	}
}
func (g *riverGame) finishTreeImpact(before riverTreeFXSnapshot, start, result int) {
	if !before.valid {
		return
	}
	var after *riverTreeFXSnapshot
	if index := g.s.Index(before.ref.foot); index >= 0 {
		obj := g.s.Objects[index]
		// A replacement is never interpreted as final removal. A surviving
		// object must be the same exact reference and have increased damage.
		if !obj.IsTree() {
			return
		}
		snap := g.treeFXSnapshot(obj)
		if snap.ref != before.ref || snap.damage <= before.damage {
			return
		}
		after = &snap
	}
	if g.treeFX.impact(g.s, before, after, result, g.dir.Col < 0, g.treeReduced()) {
		g.effects = riverTreeFXDropCaptured(g.effects, start, before)
	}
}
