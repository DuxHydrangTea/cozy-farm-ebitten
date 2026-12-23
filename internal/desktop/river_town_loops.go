package desktop

import (
	c "cozyfarm.local/golang/content/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"os"
)

type townAnimatedArt struct {
	spec   c.TownLoop
	frames []townNativeFrame
}

func (g *riverGame) loadTownLoops(root *os.Root, t *c.TownSpec) error {
	g.townLoops = nil
	for _, p := range t.Art {
		a := p.Loop
		if a == nil {
			continue
		}
		if g.townLoops == nil {
			g.townLoops = map[string]townAnimatedArt{}
		}
		if g.townFrames == nil {
			g.townFrames = map[string]townNativeFrame{}
		}
		v := townAnimatedArt{spec: *a, frames: make([]townNativeFrame, a.Frames)}
		for i := range v.frames {
			im := townSourceRegion(root, a.Asset, a.Frame(i))
			if im == nil {
				return fmt.Errorf("town.art.%s.loop: could not read native frame %d", p.ID, i)
			}
			v.frames[i] = townNativeFrame{e.NewImageFromImage(im), image.Pt(a.DrawOffset[0], a.DrawOffset[1])}
			g.townFrames[fmt.Sprintf("#loop:%s:%d", p.ID, i)] = v.frames[i]
		}
		g.townLoops[p.ID] = v
	}
	return nil
}
