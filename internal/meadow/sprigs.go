package meadow

import (
	"cozyfarm.local/golang/internal/localart"
	"image"
	"image/draw"
	"os"
)

// Verified vendor strips are eight independent 16px cells, not a whole sprite
// squeezed into a tile. Pick a static authored pose: there is no effect on
// simulation, input, immersion settings or deterministic photo comparisons.
var sprigFiles = []string{"Grass_1_Anim.png", "Grass_2_Anim.png", "Grass_3_Anim.png", "Flower_Grass_1_Anim.png", "Flower_Grass_4_Anim.png", "Flower_Grass_9_Anim.png"}

const grassDir = "Outdoor decoration/Outdoor_Decor_Animations/Grass_Animations/"

func readSprigs(path string) (out [6][3]*image.NRGBA) {
	if path == "" {
		return
	}
	root, e := os.OpenRoot(path)
	if e != nil {
		return
	}
	defer root.Close()
	for k, name := range sprigFiles {
		im := localart.ReadPNG(root, grassDir+name, 128, 16)
		if im == nil {
			continue
		}
		for i, pose := range []int{0, 2, 5} {
			frame := image.NewNRGBA(image.Rect(0, 0, 16, 16))
			draw.Draw(frame, frame.Bounds(), im, image.Pt(pose*16, 0), draw.Src)
			visible := 0
			for j := 3; j < len(frame.Pix); j += 4 {
				if frame.Pix[j] > 0 {
					visible++
				}
			}
			if visible >= 4 && visible < 120 {
				out[k][i] = frame
			}
		}
	}
	return
}

// Keep blue/yellow flowers in organic spring/summer colonies, away from remote
// winter recoloring. Plain tufts and a minority of shaded marks keep open grass
// quiet while removing the repeated footprint appearance of an all-dark layer.
func sprigAt(t Stamp, area, season int) (k, frame, dx, dy int) {
	x, y := t.X/16, t.Y/16
	h := hash(x, y, 19+area*7)
	pct := int(h % 100)
	if pct < 23 {
		return -1, 0, 0, 0
	}
	k = int(hash(x, y, 47) % 3)
	if season < 2 && pct > 82 && hash(x/5, y/4, 29+area)%4 != 0 {
		k = 3 + int(hash(x/5, y/4, area+103)%3)
	}
	frame = int(hash(x, y, 31) % 3)
	dx = int(hash(x, y, 41)%5) - 2
	dy = int(hash(x, y, 43)%5) - 2
	return
}
