package desktop

import (
	c "cozyfarm.local/golang/content/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"os"
)

// Only the artist-authored frame for each connectivity mask is uploaded. The
// common townFrames pool owns its lifetime; indexing the pool by profile+mask
// on load avoids formatting asset strings in the per-frame draw loop.
func (g *riverGame) loadTownBoundaryFrames(root *os.Root, t *c.TownSpec) error {
	g.townBoundaryImages = nil
	if len(t.BoundaryProfiles) == 0 {
		return nil
	}
	if g.townFrames == nil {
		g.townFrames = make(map[string]townNativeFrame)
	}
	g.townBoundaryImages = make(map[string][16]*e.Image, len(t.BoundaryProfiles))
	for _, p := range t.BoundaryProfiles {
		var set [16]*e.Image
		for _, f := range p.Frames {
			if f.Mask < 0 || f.Mask >= len(set) {
				return fmt.Errorf("town boundary %s: invalid mask %d", p.ID, f.Mask)
			}
			im := townSourceRegion(root, p.Asset, f.Source)
			if im == nil {
				return fmt.Errorf("town boundary %s, mask %d: unreadable native frame in %s", p.ID, f.Mask, p.Asset)
			}
			gpu := e.NewImageFromImage(im)
			set[f.Mask] = gpu
			g.townFrames[fmt.Sprintf("#boundary:%s:%d", p.ID, f.Mask)] = townNativeFrame{img: gpu}
		}
		g.townBoundaryImages[p.ID] = set
	}
	return nil
}
func townStaticLayers(t *c.TownSpec, spare int) []townLayer {
	a := make([]townLayer, 0, len(t.Fixtures)+t.BoundaryCount()+spare+1)
	for i, v := range t.Fixtures {
		a = append(a, townLayer{y: t.SortedGroundY(v), index: i})
	}
	for i := 0; i < t.BoundaryCount(); i++ {
		v := t.BoundaryTileAt(i)
		a = append(a, townLayer{y: v.Cell[0]*16 + 8 + v.SortY, index: i, boundary: true})
	}
	if t.Rows > 0 && t.Cols > 0 {
		a = append(a, townLayer{y: t.Portal.TownCell[0]*16 + 8 + townSignOffsetY, sign: true})
	}
	return a
}
func (g *riverGame) drawTownBoundary(dst *e.Image, t *c.TownSpec, i, ox, oy int) {
	v := t.BoundaryTileAt(i)
	im := g.townBoundaryImages[v.Profile][v.Mask]
	if im == nil {
		return
	}
	bottom := v.Cell[0]*16 + 16 + v.DrawOffset[1]
	blitRiver(dst, im, v.Cell[1]*16+8+v.DrawOffset[0]-im.Bounds().Dx()/2-ox, bottom-im.Bounds().Dy()-oy, 1)
}
