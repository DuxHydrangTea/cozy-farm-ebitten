package desktop

import (
	c "cozyfarm.local/golang/content/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"os"
)

// Local town overrides are deliberately not inserted into the farmer's global
// sprite table. A replaced asset in an external pack always keeps its own frame.
type townNativeFrame struct {
	img    *e.Image
	offset image.Point
}

func (g *riverGame) loadTownFrames(root *os.Root, frames []c.TownFrame) error {
	for _, p := range g.townFrames {
		p.img.Deallocate()
	}
	g.townFrames = nil
	for _, f := range frames {
		if g.artSourcePaths[f.Sprite] != f.IfAsset || g.art[f.Sprite] == nil {
			continue
		}
		im := townSourceRegion(root, f.IfAsset, f.Source)
		if im == nil {
			return fmt.Errorf("town frame %q: invalid source rectangle or unreadable matching sprite %q", f.Sprite, f.IfAsset)
		}
		if g.townFrames == nil {
			g.townFrames = make(map[string]townNativeFrame)
		}
		g.wind.rememberTown(f.Sprite, im)
		g.townFrames[f.Sprite] = townNativeFrame{img: e.NewImageFromImage(im), offset: image.Pt(f.DrawOffset[0], f.DrawOffset[1])}
	}
	return nil
}

// Load the original, complete native crop only into town's texture collection.
func (g *riverGame) loadTownLocalArt(root *os.Root, profiles []c.TownArt) error {
	for _, p := range profiles {
		// Optional cosmetic loops own their entire visual lifetime; never
		// load a static copy that could appear after a failed/hidden loop.
		if p.Loop != nil && p.Loop.OptionalCosmetic {
			continue
		}
		im := townSourceRegion(root, p.Asset, p.Source)
		if im == nil {
			return fmt.Errorf("town.art.%s: invalid native crop or unreadable PNG %q", p.ID, p.Asset)
		}
		if g.townFrames == nil {
			g.townFrames = make(map[string]townNativeFrame)
		}
		g.wind.rememberTown(p.ID, im)
		if townBrushFlower(p.ID) {
			g.rememberBrush(p.ID, im, im.Bounds())
		}
		g.townFrames[p.ID] = townNativeFrame{img: e.NewImageFromImage(im), offset: image.Pt(p.DrawOffset[0], p.DrawOffset[1])}
	}
	return nil
}
func (g *riverGame) townFrame(id string) (*e.Image, image.Point) {
	if loop, ok := g.townLoops[id]; ok {
		if g.s != nil && !loop.spec.Visible(g.s.Minutes) {
			return nil, image.Point{}
		}
		quiet := loop.spec.OptionalCosmetic && g.townOptionalAmbientQuiet()
		tick := g.frame
		if loop.spec.OptionalCosmetic {
			tick = g.mmoCosmeticLoopTick(tick)
		}
		f := loop.frames[loop.spec.VisualIndex(tick, quiet)]
		return f.img, f.offset
	}
	if f, ok := g.townFrames[id]; ok {
		return f.img, f.offset
	}
	return g.art[id], image.Point{}
}
