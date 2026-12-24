package desktop

import (
	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/localart"
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"math"
	"os"
	"sort"
)

// Shared atlas views contain only artist-provided animation frames. A bad
// authored sheet is an error, not a missing animal or painted substitute.
type yardView map[string][]*e.Image

func yardNativeFrame(im image.Image, size, row, col int) bool {
	box := image.Rect(col*size, row*size, (col+1)*size, (row+1)*size)
	if !box.In(im.Bounds()) {
		return false
	}
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			_, _, _, a := im.At(x, y).RGBA()
			if a != 0 {
				return true
			}
		}
	}
	return false
}
func (g *riverGame) loadYardAnimals(root *os.Root, d *c.TownAnimals) error {
	g.townYards = nil
	if d == nil {
		return nil
	}
	if g.townFrames == nil {
		g.townFrames = map[string]townNativeFrame{}
	}
	for _, l := range d.Looks {
		im := localart.ReadPNG(root, l.Asset, l.Sheet[0], l.Sheet[1])
		if im == nil {
			return fmt.Errorf("town-animals: cannot load matching atlas %q", l.Asset)
		}
		atlas := e.NewImageFromImage(im)
		g.townFrames["#animal:"+l.ID] = townNativeFrame{img: atlas}
		views := yardView{}
		for key, clip := range l.Clips {
			frames := make([]*e.Image, clip.Count)
			for i := range frames {
				if !yardNativeFrame(im, l.Size, clip.Row, i) {
					return fmt.Errorf("town-animals: empty frame %s:%s[%d]", l.ID, key, i)
				}
				frames[i] = cutRiver(atlas, i*l.Size, clip.Row*l.Size, l.Size, l.Size)
			}
			views[key] = frames
		}
		g.townYards = append(g.townYards, views)
	}
	return nil
}
func townYardLayers(layers []townLayer, f r.YardFrame) []townLayer {
	if f.Count == 0 {
		return layers
	}
	for i, p := range f.Poses[:f.Count] {
		layers = append(layers, townLayer{y: int(math.Round(p.Y)), index: i, yard: true})
	}
	// At equal depth let the player's legs, not a chicken, win the overlap.
	sort.SliceStable(layers, func(i, j int) bool {
		a, b := layers[i], layers[j]
		if a.y != b.y {
			return a.y < b.y
		}
		rank := func(l townLayer) int {
			if l.player {
				return 2
			}
			if l.yard {
				return 1
			}
			return 0
		}
		return rank(a) < rank(b)
	})
	return layers
}
func (g *riverGame) drawYardAnimal(dst *e.Image, p r.YardPose, ox, oy int) {
	l := c.Active().TownAnimals.Looks[p.Look]
	frame := g.townYards[p.Look][p.Clip][p.Column]
	var op e.DrawImageOptions
	op.Filter = e.FilterNearest
	op.GeoM.Translate(-float64(l.Pivot[0]), -float64(l.Pivot[1]))
	if p.Flip {
		op.GeoM.Scale(-1, 1)
	}
	op.GeoM.Translate(math.Round(p.X)-float64(ox), math.Round(p.Y)-float64(oy))
	dst.DrawImage(frame, &op)
}
