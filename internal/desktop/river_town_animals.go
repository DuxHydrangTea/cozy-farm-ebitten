package desktop

import (
	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/localart"
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"log"
	"math"
	"os"
	"sort"
	"strings"
)

// Shared atlas views contain only artist-provided animation frames. Required
// sheets fail closed; optional looks may be absent, never painted substitutes.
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

// Decode each unique sheet once, even when multiple looks/clips share it.
// Validate the entire look before creating any GPU textures. Optional failure
// leaves a nil slot at its authored index; required looks remain fail-closed.
type yardSheetKey struct {
	asset string
	sheet [2]int
}

func yardLookSources(l c.YardLook, get func(yardSheetKey) image.Image) (map[string]yardSheetKey, error) {
	base := yardSheetKey{l.Asset, l.Sheet}
	if get(base) == nil {
		return nil, fmt.Errorf("cannot load matching atlas %q", base.asset)
	}
	sources := make(map[string]yardSheetKey, len(l.Clips))
	keys := make([]string, 0, len(l.Clips))
	for key := range l.Clips {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		clip := l.Clips[key]
		asset, sheet := l.ClipSource(clip)
		source := yardSheetKey{asset, sheet}
		im := get(source)
		if im == nil {
			return nil, fmt.Errorf("cannot load matching atlas %q", asset)
		}
		for i := 0; i < clip.Count; i++ {
			if !yardNativeFrame(im, l.Size, clip.Row, i) {
				return nil, fmt.Errorf("empty frame %s:%s[%d]", l.ID, key, i)
			}
		}
		sources[key] = source
	}
	return sources, nil
}

// yardSheetReader is local to one validation or loading pass. A failed
// optional atlas cannot mask a required look that references the same path.
func yardSheetReader(root *os.Root) (map[yardSheetKey]image.Image, func(yardSheetKey) image.Image) {
	decoded := map[yardSheetKey]image.Image{}
	get := func(k yardSheetKey) image.Image {
		if im, ok := decoded[k]; ok {
			return im
		}
		im := localart.ReadPNG(root, k.asset, k.sheet[0], k.sheet[1])
		decoded[k] = im
		return im
	}
	return decoded, get
}

// CheckTownYardArtwork uses the same complete CPU validation as the runtime.
// It never allocates GPU images or accesses a save. Launch must verify all
// required art, including overridden clips, before opening a save; optional
// art is left to the renderer's atomic fallback. Author checks stay strict.
func CheckTownYardArtwork(root *os.Root, d *c.TownAnimals, includeOptional bool) error {
	if d == nil {
		return nil
	}
	_, get := yardSheetReader(root)
	for _, l := range d.Looks {
		if l.Optional && !includeOptional {
			continue
		}
		if _, err := yardLookSources(l, get); err != nil {
			return fmt.Errorf("town.animal.%s: %w", l.ID, err)
		}
	}
	return nil
}

func (g *riverGame) loadYardAnimals(root *os.Root, d *c.TownAnimals) error {
	g.townYards = nil
	if g.townFrames == nil {
		g.townFrames = map[string]townNativeFrame{}
	}
	// Own each GPU atlas once, preserving the existing town-frame disposal path.
	for key, v := range g.townFrames {
		if strings.HasPrefix(key, "#animal:") {
			v.img.Deallocate()
			delete(g.townFrames, key)
		}
	}
	if d == nil {
		return nil
	}
	decoded, get := yardSheetReader(root)
	uploaded := map[yardSheetKey]*e.Image{}
	g.townYards = make([]yardView, len(d.Looks))
	for idx, l := range d.Looks {
		sources, err := yardLookSources(l, get)
		if err != nil {
			if !l.Optional {
				return fmt.Errorf("town-animals: %s: %w", l.ID, err)
			}
			log.Printf("town-animals: optional look %s skipped: %v", l.ID, err)
			continue
		}
		views := yardView{}
		for key, source := range sources {
			atlas := uploaded[source]
			if atlas == nil {
				atlas = e.NewImageFromImage(decoded[source])
				uploaded[source] = atlas
				g.townFrames[fmt.Sprintf("#animal:%d", len(uploaded))] = townNativeFrame{img: atlas}
			}
			clip := l.Clips[key]
			frames := make([]*e.Image, clip.Count)
			for i := range frames {
				frames[i] = cutRiver(atlas, i*l.Size, clip.Row*l.Size, l.Size, l.Size)
			}
			views[key] = frames
		}
		g.townYards[idx] = views
	}
	return nil
}
func townYardLayers(layers []townLayer, f r.YardFrame) []townLayer {
	if f.Count == 0 {
		return layers
	}
	for i, p := range f.Poses[:f.Count] {
		if p.WaterStatic {
			continue
		}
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

// V1 quiet mode is exclusive to new optional fauna. Legacy wind, fixture
// loops, NPC/yard movement, journal timing and gameplay cues keep their old
// behavior. The current authored pose is projected without changing state.
func (g *riverGame) townOptionalAmbientQuiet() bool {
	return g.townOptionalAmbientQuietAtFocus(e.IsFocused())
}
func (g *riverGame) townOptionalAmbientQuietAtFocus(focused bool) bool {
	return (g.ui != nil && g.ui.reduced) || g.debugCollision || g.townModalOpen() || !focused
}

// A reduced-motion stationary actor rests in the authored idle frame. Optional
// walking land actors retain position/facing and freeze the current clip.
func yardVisualPose(p r.YardPose, l c.YardLook, quiet bool) r.YardPose {
	if quiet && l.Optional {
		if p.WaterStatic || p.LandStatic {
			p.Clip = "idle"
		}
		p.Column = 0
	}
	return p
}
func (g *riverGame) drawWaterYards(dst *e.Image, f r.YardFrame, ox, oy int) {
	for _, p := range f.Poses[:f.Count] {
		if p.WaterStatic {
			g.drawYardAnimal(dst, p, ox, oy)
		}
	}
}
func yardDrawBounds(p r.YardPose, l c.YardLook, ox, oy int) image.Rectangle {
	x, y := int(math.Round(p.X))-ox, int(math.Round(p.Y))-oy
	left := x - l.Pivot[0]
	if p.Flip {
		left = x + l.Pivot[0] - l.Size
	}
	return image.Rect(left, y-l.Pivot[1], left+l.Size, y-l.Pivot[1]+l.Size)
}
func (g *riverGame) drawYardAnimal(dst *e.Image, p r.YardPose, ox, oy int) {
	animals := c.Active().TownAnimals
	if animals == nil || p.Look < 0 || p.Look >= len(animals.Looks) || p.Look >= len(g.townYards) {
		return
	}
	l := animals.Looks[p.Look]
	if l.Optional {
		p = yardVisualPose(p, l, g.townOptionalAmbientQuiet())
	}
	frames := g.townYards[p.Look][p.Clip]
	if p.Column < 0 || p.Column >= len(frames) || frames[p.Column] == nil {
		return
	}
	frame := frames[p.Column]
	// Account for the mirrored pivot before culling, and use half-open native bounds.
	x, y := int(math.Round(p.X))-ox, int(math.Round(p.Y))-oy
	if !yardDrawBounds(p, l, ox, oy).Overlaps(dst.Bounds()) {
		return
	}
	var op e.DrawImageOptions
	op.Filter = e.FilterNearest
	op.GeoM.Translate(-float64(l.Pivot[0]), -float64(l.Pivot[1]))
	if p.Flip {
		op.GeoM.Scale(-1, 1)
	}
	op.GeoM.Translate(float64(x), float64(y))
	dst.DrawImage(frame, &op)
}
