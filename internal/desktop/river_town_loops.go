package desktop

import (
	c "cozyfarm.local/golang/content/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"log"
	"os"
)

type townAnimatedArt struct {
	spec   c.TownLoop
	frames []townNativeFrame
}

// Validate every cosmetic frame before uploading any texture. A transparent
// or incomplete optional look is omitted atomically, with no static stand-in.
func townOptionalLoopImages(root *os.Root, p c.TownArt) ([]*image.NRGBA, error) {
	a := p.Loop
	if a == nil || !a.OptionalCosmetic || a.Frames < 2 || a.Frames > 24 {
		return nil, fmt.Errorf("town.art.%s: not an optional cosmetic loop", p.ID)
	}
	out := make([]*image.NRGBA, a.Frames)
	for i := range out {
		out[i] = townSourceRegion(root, a.Asset, a.Frame(i))
		if !collectionCropVisible(out[i]) {
			return nil, fmt.Errorf("town.art.%s.loop: unreadable or empty cosmetic frame %d", p.ID, i)
		}
	}
	return out, nil
}

// CheckTownOptionalLoopArtwork is the strict author-only check for optional
// loops. Launch tolerates a missing cosmetic crop; required loops remain strict.
func CheckTownOptionalLoopArtwork(root *os.Root, p c.TownArt) error {
	_, err := townOptionalLoopImages(root, p)
	return err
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
		var optional []*image.NRGBA
		if a.OptionalCosmetic {
			var err error
			optional, err = townOptionalLoopImages(root, p)
			if err != nil {
				log.Printf("%v; decorative loop omitted", err)
				continue
			}
		}
		v := townAnimatedArt{spec: *a, frames: make([]townNativeFrame, a.Frames)}
		for i := range v.frames {
			var im *image.NRGBA
			if optional != nil {
				im = optional[i]
			} else {
				im = townSourceRegion(root, a.Asset, a.Frame(i))
			}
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
