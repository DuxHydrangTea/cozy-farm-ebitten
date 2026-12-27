package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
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
