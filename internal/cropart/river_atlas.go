package cropart

import (
	"image"
	"math"
	"os"

	"cozyfarm.local/golang/internal/localart"
	"cozyfarm.local/golang/internal/world/river"
	"github.com/hajimehoshi/ebiten/v2"
)

// The second sheet duplicates the last eight complete rows of the first, including
// seed/prod icons. The large grape bower is a variant of the single-plot trellis.
const (
	riverFieldSheet = iota
	riverCopySheet
	riverBerrySheet
	riverSaplingSheet
	riverAppleSheet
	riverCherrySheet
	riverPeachSheet
	riverPearSheet
	riverFruitSheet
)

var riverSheets = [...]sheetSpec{
	{"Crops/Crops.png", 112, 704},
	{"Crops/Crops_2.png", 112, 256},
	{"Crops/Berries.png", 64, 64},
	{"Crops/Fruit_Tree_Stages.png", 96, 64},
	{"Crops/Apple_Tree.png", 32, 64},
	{"Crops/Cherry_Tree.png", 32, 64},
	{"Crops/Peach_Tree.png", 32, 64},
	{"Crops/Pear_Tree.png", 32, 64},
	{"Crops/Fruit_Trees_Fruit_Objects.png", 80, 16},
}

// Indexed by verified 32-pixel atlas row, not by a save ID.
var riverFieldRows = [...]river.Crop{
	river.CropWheat, river.CropTomato, river.CropCarrot, river.CropEggplant,
	river.CropCorn, river.CropPumpkin, river.CropWhiteCarrot, river.CropCabbage,
	river.CropCucumber, river.CropChili, river.CropRedPepper, river.CropYellowPepper,
	river.CropGreenPepper, river.CropWatermelon, river.CropSunflower, river.CropGarlic,
	river.CropPotato, river.CropStrawberry, river.CropBeetroot, river.CropBrownOnion,
	river.CropLeek, river.CropGrape,
}

var riverOrchard = [...]struct {
	kind          river.Crop
	sheet, fruitX int
}{
	{river.CropApple, riverAppleSheet, 16},
	{river.CropCherry, riverCherrySheet, 64},
	{river.CropPeach, riverPeachSheet, 48},
	{river.CropPear, riverPearSheet, 32},
}

type riverSprite struct {
	sheet int
	rect  image.Rectangle
}

type riverSpec struct {
	kind          river.Crop
	growth        [4]riverSprite
	seed, produce riverSprite
	pivotY        int
}

func riverSpecies() []riverSpec {
	var list []riverSpec
	for row, kind := range riverFieldRows {
		y := row * 32
		pivotY := 29
		// Keep the source-verified anchor for an existing Riverside crop.
		if kind == river.CropPumpkin {
			pivotY = 30
		} else if kind == river.CropSunflower || kind == river.CropStrawberry {
			pivotY = 28
		}
		s := riverSpec{kind: kind, pivotY: pivotY,
			seed:    riverSprite{riverFieldSheet, image.Rect(16, y+16, 32, y+32)},
			produce: riverSprite{riverFieldSheet, image.Rect(96, y+16, 112, y+32)},
		}
		for j := range s.growth {
			x := 32 + j*16
			s.growth[j] = riverSprite{riverFieldSheet, image.Rect(x, y, x+16, y+32)}
		}
		list = append(list, s)
	}
	// Kenmi's original two berry bushes are separate from the later farmland strawberry.
	for _, bush := range []struct {
		kind river.Crop
		x    int
	}{{river.CropRedBerry, 0}, {river.CropPurpleBerry, 32}} {
		x := bush.x
		berry := riverSpec{kind: bush.kind, pivotY: 14,
			seed:    riverSprite{riverBerrySheet, image.Rect(x, 48, x+16, 64)},
			produce: riverSprite{riverBerrySheet, image.Rect(x+16, 0, x+32, 16)},
		}
		// Most grown at the top; smallest at the bottom.
		for j := range berry.growth {
			y := (3 - j) * 16
			berry.growth[j] = riverSprite{riverBerrySheet, image.Rect(x, y, x+16, y+16)}
		}
		list = append(list, berry)
	}
	for _, tree := range riverOrchard {
		s := riverSpec{kind: tree.kind, pivotY: 48,
			seed:    riverSprite{riverSaplingSheet, image.Rect(8, 32, 24, 48)},
			produce: riverSprite{riverFruitSheet, image.Rect(tree.fruitX, 0, tree.fruitX+16, 16)},
		}
		for j := 0; j < 3; j++ {
			s.growth[j] = riverSprite{riverSaplingSheet, image.Rect(j*32, 0, (j+1)*32, 64)}
		}
		s.growth[3] = riverSprite{tree.sheet, image.Rect(0, 0, 32, 64)}
		list = append(list, s)
	}
	return list
}

type riverFrames struct {
	canopy        [4]int
	growth        [4]*ebiten.Image
	seed, produce *ebiten.Image
	pivotY        int
}

// RiverArt owns its textures; it falls back per crop and per icon.
type RiverArt struct {
	textures [len(riverSheets)]*ebiten.Image
	frames   map[river.Crop]riverFrames
}

func riverFrameBounds(decoded [len(riverSheets)]image.Image, sprite riverSprite) (riverSprite, bool) {
	im := decoded[sprite.sheet]
	if sprite.sheet == riverFieldSheet && (im == nil || !riverNonempty(im, sprite.rect)) && sprite.rect.Min.Y >= 14*32 {
		sprite.sheet = riverCopySheet
		sprite.rect = sprite.rect.Sub(image.Pt(0, 14*32))
		im = decoded[sprite.sheet]
	}
	return sprite, im != nil && riverNonempty(im, sprite.rect)
}

func riverNonempty(im image.Image, rect image.Rectangle) bool {
	if rect.Empty() || !rect.In(im.Bounds()) {
		return false
	}
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			_, _, _, a := im.At(x, y).RGBA()
			if a != 0 {
				return true
			}
		}
	}
	return false
}

// LoadRiver reports the number of species with all growth frames present. It
// opens only fixed files below root and does not require any optional icon.
func LoadRiver(root string) (*RiverArt, int) {
	a := &RiverArt{frames: make(map[river.Crop]riverFrames)}
	if root == "" {
		return a, 0
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return a, 0
	}
	defer dir.Close()
	var decoded [len(riverSheets)]image.Image
	for i, spec := range riverSheets {
		decoded[i] = localart.ReadPNG(dir, spec.name, spec.w, spec.h)
		if decoded[i] != nil {
			a.textures[i] = ebiten.NewImageFromImage(decoded[i])
		}
	}
	texture := func(sprite riverSprite) *ebiten.Image {
		sprite, ok := riverFrameBounds(decoded, sprite)
		if !ok {
			return nil
		}
		return a.textures[sprite.sheet].SubImage(sprite.rect).(*ebiten.Image)
	}
	n := 0
	for _, spec := range riverSpecies() {
		f := riverFrames{pivotY: spec.pivotY, seed: texture(spec.seed), produce: texture(spec.produce)}
		complete := true
		for j, s := range spec.growth {
			f.growth[j] = texture(s)
			if spr, ok := riverFrameBounds(decoded, s); ok {
				// Measure the actual opaque tip, not the transparent padding in the atlas.
				top := spr.rect.Max.Y
				for y := spr.rect.Min.Y; y < top; y++ {
					for x := spr.rect.Min.X; x < spr.rect.Max.X; x++ {
						_, _, _, a := decoded[spr.sheet].At(x, y).RGBA()
						if a >= 0x1000 {
							top = y
							break
						}
					}
				}
				f.canopy[j] = max(1, f.pivotY-(top-spr.rect.Min.Y))
			}
			complete = complete && f.growth[j] != nil
		}
		if complete {
			n++
		}
		a.frames[spec.kind] = f
	}
	return a, n
}

func (a *RiverArt) Available(kind river.Crop) bool {
	if a == nil {
		return false
	}
	for _, frame := range a.frames[kind].growth {
		if frame == nil {
			return false
		}
	}
	return true
}

func (a *RiverArt) Close() {
	if a == nil {
		return
	}
	for _, texture := range a.textures {
		if texture != nil {
			texture.Deallocate()
		}
	}
	*a = RiverArt{}
}

func riverGrowthFrame(growth float64, ready bool) (n int, stemX, stemY float64) {
	switch {
	case ready:
		return 3, 1, 1
	case growth >= .75:
		return 2, 1, 1
	case growth >= .50:
		return 1, 1, 1
	case growth >= .25:
		return 0, 1, 1
	default:
		// One extra step for freshly planted plots uses the same genuine sprout,
		// growing from the soil anchor; the asset vendor supplied four sprites.
		p := min(1, max(0, growth)*4)
		return 0, .68 + .32*p, .54 + .46*p
	}
}

func (a *RiverArt) DrawPose(dst *ebiten.Image, kind river.Crop, growth float64, ready bool, x, y, zoom, height, lean float64) bool {
	return a.DrawCanopyPose(dst, kind, growth, ready, x, y, zoom, height, lean, 0, 0)
}

// DrawCanopyPose only displaces upper bands of woody orchard art. The original
// lower trunk and planting pivot, source rectangle and ordinary pose stay fixed.
func (a *RiverArt) DrawCanopyPose(dst *ebiten.Image, kind river.Crop, growth float64, ready bool, x, y, zoom, height, lean, tip float64, still int) bool {
	if a == nil || dst == nil || !(zoom > 0 && zoom <= 16) || !riverFinite(x) || !riverFinite(y) || !riverFinite(height) || !riverFinite(lean) || !riverFinite(growth) || !riverFinite(tip) {
		return false
	}
	n, stemX, stemY := riverGrowthFrame(growth, ready)
	f := a.frames[kind]
	frame := f.growth[n]
	if frame == nil {
		return false
	}
	if height <= 0 {
		return true
	}
	var op ebiten.DrawImageOptions
	op.Filter = ebiten.FilterNearest
	op.GeoM.Translate(-float64(frame.Bounds().Dx())/2, -float64(f.pivotY))
	op.GeoM.Skew(lean, 0)
	op.GeoM.Scale(zoom*stemX, zoom*height*stemY)
	op.GeoM.Translate(x, y+4*zoom)
	if math.Abs(tip) < .5 {
		dst.DrawImage(frame, &op)
		return true
	}
	top, pin := f.pivotY-f.canopy[n], f.pivotY-max(1, f.canopy[n]*still/100)
	offset := func(i int) int {
		v := max(0., min(1., float64(pin-i)/float64(max(1, pin-top))))
		return int(math.Round(v * tip))
	}
	b := frame.Bounds()
	for i := 0; i < b.Dy(); {
		d := offset(i)
		end := i + 1
		for end < b.Dy() && offset(end) == d {
			end++
		}
		part := frame.SubImage(image.Rect(b.Min.X, b.Min.Y+i, b.Max.X, b.Min.Y+end)).(*ebiten.Image)
		band := op
		band.GeoM.Reset()
		band.GeoM.Translate(float64(d), float64(i))
		band.GeoM.Concat(op.GeoM)
		dst.DrawImage(part, &band)
		i = end
	}
	return true
}

// BrushLean bends this frame about its usual planted pivot. Tip is the desired
// native horizontal travel; transparent margins do not dilute short sprouts.
func (a *RiverArt) BrushLean(kind river.Crop, growth, tip float64) float64 {
	if a == nil || tip == 0 {
		return 0
	}
	n, stemX, _ := riverGrowthFrame(growth, growth >= 1)
	h := a.frames[kind].canopy[n]
	if h < 1 {
		return 0
	}
	return -math.Atan(tip / (float64(h) * stemX))
}
func riverFinite(x float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0)
}

// DrawIcon centers a seed packet / sapling or produce sprite on an interface slot.
func (a *RiverArt) DrawIcon(dst *ebiten.Image, kind river.Crop, seed bool, x, y, zoom float64) bool {
	if a == nil || dst == nil || !(zoom > 0 && zoom <= 16) || !riverFinite(x) || !riverFinite(y) {
		return false
	}
	f := a.frames[kind]
	frame := f.produce
	if seed {
		frame = f.seed
	}
	if frame == nil {
		return false
	}
	var op ebiten.DrawImageOptions
	op.Filter = ebiten.FilterNearest
	op.GeoM.Translate(-float64(frame.Bounds().Dx())/2, -float64(frame.Bounds().Dy())/2)
	op.GeoM.Scale(zoom, zoom)
	op.GeoM.Translate(x, y)
	dst.DrawImage(frame, &op)
	return true
}
