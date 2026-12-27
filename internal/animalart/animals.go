// Package animalart draws optional, locally installed livestock art.
// Callers keep movement, interactions, shadows, and care markers independent.
package animalart

import (
	"image"
	"math"
	"os"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/localart"
	"github.com/hajimehoshi/ebiten/v2"
)

const rows, columns = 9, 8

type spec struct {
	path                     string
	w, h, size, footX, footY int
	walkRow, walkCount       int
	vertical, sideRight      bool
}

// Exact sheets and rows from farm_chicken_sprite.odin,
// farm_livestock_sprite.odin, and farm_bee_sprite.odin.
var specs = [farm.Bee + 1]spec{
	farm.Chicken: {"Animals/Chicken/Chicken_01.png", 256, 512, 32, 16, 24, 1, 6, false, false},
	farm.Duck:    {"Animals/Duck/Duck_01.png", 256, 640, 32, 16, 24, 1, 6, false, false},
	farm.Cow:     {"Animals/Cow/Cow_01.png", 256, 480, 32, 16, 27, 3, 8, true, false},
	farm.Sheep:   {"Animals/Sheep/Sheep_01.png", 256, 480, 32, 16, 24, 3, 8, true, false},
	farm.Bee:     {"Animals/Bee/Bee_Flying_Animation.png", 64, 32, 16, 8, 8, 0, 4, false, true},
}

type frame struct{ row, col int }

func (f frame) rect(size int) image.Rectangle {
	return image.Rect(f.col*size, f.row*size, (f.col+1)*size, (f.row+1)*size)
}

func supported(species int) bool { return species >= farm.Chicken && species <= farm.Bee }

// selectFrame mirrors the existing visual states; it does not infer animation
// state from care progress or turn an idle animal into a moving one.
func selectFrame(species int, elapsed float64, index int, daylight bool, shelter float64) (frame, bool) {
	t := float32(elapsed) // Odin reevaluates the visual clock as f32.
	moving := daylight && t > 0 && t < 1e7 && index >= 0
	if species == farm.Bee {
		if moving {
			return frame{0, (int(t*8) + index%4) % 4}, false
		}
		return frame{}, false
	}
	s := specs[species]
	wet := species == farm.Duck && float32(shelter) < .55
	if !moving {
		if wet {
			return frame{7, 0}, false
		}
		return frame{}, false
	}
	row, count := s.walkRow, s.walkCount
	if wet {
		row, count = 8, 4
	}
	// Reduce before integer conversion so even an arbitrary supplied index
	// cannot overflow an int or select a negative frame.
	steps := math.Trunc(float64(t*5 + float32(index)*.65))
	col := int(math.Mod(steps, float64(count)))
	return frame{row, col}, math.Cos(float64(t*.48+float32(index)*2.39996)) > 0
}

func framesFor(species int) []frame {
	s := specs[species]
	list := make([]frame, 0, s.walkCount+6)
	if species != farm.Bee {
		list = append(list, frame{})
	}
	for i := 0; i < s.walkCount; i++ {
		list = append(list, frame{s.walkRow, i})
	}
	if species == farm.Duck {
		list = append(list, frame{7, 0}, frame{8, 0}, frame{8, 1}, frame{8, 2}, frame{8, 3})
	}
	if s.vertical {
		list = append(list, frame{1, 0}, frame{2, 0})
		for _, row := range []int{4, 5} {
			for col := range s.walkCount {
				list = append(list, frame{row, col})
			}
		}
	}
	return list
}

func readSpecies(root *os.Root, species int) image.Image {
	s := specs[species]
	im := localart.ReadPNG(root, s.path, s.w, s.h)
	if im == nil {
		return nil
	}
	// Correct-size blank/partial substitutes are also invalid. No transition
	// may make an accepted animal vanish when its sheet is present.
	for _, f := range framesFor(species) {
		rect := f.rect(s.size)
		visible := false
		for y := rect.Min.Y; y < rect.Max.Y && !visible; y++ {
			for x := rect.Min.X; x < rect.Max.X; x++ {
				_, _, _, alpha := im.At(x, y).RGBA()
				if alpha > 0 {
					visible = true
					break
				}
			}
		}
		if !visible {
			return nil
		}
	}
	return im
}

type Art struct {
	atlas [len(specs)]*ebiten.Image
	view  [len(specs)][rows][columns]*ebiten.Image
}

// Load decodes each known sheet once and caches only the authored views.
// Missing/corrupt sheets are naturally independent of the other species.
func Load(root string) (*Art, int) {
	a := new(Art)
	if root == "" {
		return a, 0
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return a, 0
	}
	defer r.Close()
	count := 0
	for species := farm.Chicken; species <= farm.Bee; species++ {
		if im := readSpecies(r, species); im != nil {
			p := ebiten.NewImageFromImage(im)
			a.atlas[species] = p
			for _, f := range framesFor(species) {
				a.view[species][f.row][f.col] = p.SubImage(f.rect(specs[species].size)).(*ebiten.Image)
			}
			for _, f := range verifiedLivestockExtraFrames(im, species) {
				a.view[species][f.row][f.col] = p.SubImage(f.rect(specs[species].size)).(*ebiten.Image)
			}
			count++
		}
	}
	return a, count
}

func (a *Art) Close() {
	if a == nil {
		return
	}
	for _, p := range a.atlas {
		if p != nil {
			p.Deallocate()
		}
	}
	*a = Art{}
}

// Draw uses the mapped contact point (flight center for bees). It draws only
// the animal, not its shadow or readiness/hunger marker. False means the
// caller should draw its procedural representation.
func (a *Art) Draw(dst *ebiten.Image, species int, x, y, zoom, elapsed float64, index int, daylight bool, shelter float64, highContrast bool) bool {
	if a == nil || dst == nil || highContrast || !supported(species) || a.atlas[species] == nil ||
		!(zoom > 0 && zoom <= 16) || math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
		return false
	}
	f, flip := selectFrame(species, elapsed, index, daylight, shelter)
	return a.drawFrame(dst, species, x, y, zoom, f, flip)
}

// DrawMotion uses the caller's real ground displacement/last heading.
// Animation time selects only the step frame; it never turns an animal.
func (a *Art) DrawMotion(dst *ebiten.Image, species int, x, y, zoom, elapsed float64, index int, m Motion, shelter float64, highContrast bool) bool {
	if a == nil || dst == nil || highContrast || !supported(species) || a.atlas[species] == nil ||
		!(zoom > 0 && zoom <= 16) || math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
		return false
	}
	f, flip := selectMotionFrame(species, elapsed, index, m, shelter)
	return a.drawFrame(dst, species, x, y, zoom, f, flip)
}
func (a *Art) drawFrame(dst *ebiten.Image, species int, x, y, zoom float64, f frame, flip bool) bool {
	p := a.view[species][f.row][f.col]
	if p == nil {
		return false
	}
	s := specs[species]
	var op ebiten.DrawImageOptions
	op.Filter = ebiten.FilterNearest
	op.GeoM.Translate(-float64(s.footX), -float64(s.footY))
	if flip {
		op.GeoM.Scale(-1, 1)
	}
	op.GeoM.Scale(zoom, zoom)
	op.GeoM.Translate(x, y)
	dst.DrawImage(p, &op)
	return true
}
