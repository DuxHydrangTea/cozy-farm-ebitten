package landground

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"

	"cozyfarm.local/golang/internal/localart"
	"cozyfarm.local/golang/internal/world"
)

type Art struct {
	edge                       [4]image.Image
	shore, steps, accents, jet image.Image
}
type Roles struct {
	Seasonal                        [4]bool
	Pavement, Basin, Jet, PathMarks bool
}

func Load(root string) *Art {
	a := new(Art)
	if root == "" {
		return a
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return a
	}
	defer r.Close()
	path := localart.ReadPNG(r, "Tiles/Grass/Path_Middle.png", 16, 16)
	if path != nil {
		for i := range a.edge {
			atlas := localart.ReadPNG(r, fmt.Sprintf("Tiles/Grass/Grass_Tiles_%d.png", i+1), 256, 160)
			grass := localart.ReadPNG(r, fmt.Sprintf("Tiles/Grass/Grass_%d_Middle.png", i+1), 16, 16)
			if ok := matches(atlas, grass, path); ok {
				a.edge[i] = withKey(atlas, pixel(grass, 0, 0))
			}
		}
		accents := localart.ReadPNG(r, "Tiles/Grass/Path_Decoration.png", 48, 16)
		if validMarks(accents, path) {
			a.accents = accents
		}
	}
	a.steps = localart.ReadPNG(r, "Tiles/Pavement_Tiles.png", 144, 128)
	basin := localart.ReadPNG(r, "Tiles/Water/Water_Stone_Tile_1.png", 48, 80)
	if basin != nil {
		a.shore = withKey(basin, color.NRGBA{R: 62, G: 137, B: 72, A: 255})
	}
	a.jet = localart.ReadPNG(r, "Outdoor decoration/Outdoor_Decor_Animations/Other_Animations/Fountain_Anim.png", 256, 48)
	return a
}
func (a *Art) Roles() (r Roles) {
	if a == nil {
		return
	}
	for i, p := range a.edge {
		r.Seasonal[i] = p != nil
	}
	r.Pavement, r.Basin, r.Jet, r.PathMarks = a.steps != nil, a.shore != nil, a.jet != nil, a.accents != nil
	return
}
func pixel(im image.Image, x, y int) color.NRGBA {
	return color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA)
}
func matches(atlas, grass, path image.Image) bool {
	if atlas == nil || grass == nil || path == nil {
		return false
	}
	turf, trail := pixel(grass, 0, 0), pixel(path, 0, 0)
	if turf.A != 255 || trail.A != 255 || turf == trail {
		return false
	}
	// Fail closed on sheets with the right dimensions but different contents.
	// The checked center must match the separate shipped Path_Middle identically.
	for y := 0; y < Tile; y++ {
		for x := 0; x < Tile; x++ {
			if pixel(atlas, Tile+x, 6*Tile+y) != pixel(path, x, y) {
				return false
			}
		}
	}
	// Check the known opaque exterior and the native side/corner interior using
	// exact color positions, not fuzzy similarity or undocumented raw indices.
	return pixel(atlas, 0, 5*Tile) == turf && pixel(atlas, 3*Tile-1, 8*Tile-1) == turf &&
		pixel(atlas, Tile+8, 5*Tile+15) == trail && pixel(atlas, Tile+8, 7*Tile) == trail &&
		pixel(atlas, 0, 8*Tile) == trail && pixel(atlas, 2*Tile-1, 9*Tile) == trail
}
func validMarks(atlas, path image.Image) bool {
	if atlas == nil || path == nil {
		return false
	}
	bg := pixel(path, 0, 0)
	for i := 0; i < 3; i++ {
		same := 0
		for y := 0; y < Tile; y++ {
			for x := 0; x < Tile; x++ {
				p := pixel(atlas, i*Tile+x, y)
				if p.A != 255 {
					return false
				}
				if p == bg {
					same++
				}
			}
		}
		if same < 170 || same > 245 {
			return false
		}
	}
	return true
}
func withKey(src image.Image, key color.NRGBA) *image.NRGBA {
	dst := image.NewNRGBA(src.Bounds())
	for y := dst.Bounds().Min.Y; y < dst.Bounds().Max.Y; y++ {
		for x := dst.Bounds().Min.X; x < dst.Bounds().Max.X; x++ {
			p := pixel(src, x, y)
			if p != key {
				dst.SetNRGBA(x, y, p)
			}
		}
	}
	return dst
}
func hash(c, r int) uint32 {
	n := uint32(c)*0x9e3779b9 ^ uint32(r)*0x85ebca6b
	n ^= n >> 15
	n *= 0x7feb352d
	return n ^ (n >> 16)
}

// Keep adjacent dirt tiles from repeating the same footprint-like marks.
func roadMark(x, y int) bool {
	v := hash(x, y)
	return v%100 < 19 && hash(x-1, y)%100 >= 19 && hash(x, y-1)%100 >= 19
}

// Roads are a transparent cached backdrop separate from the lawn, so grass
// beneath an authored shoulder still receives the existing cloud shading.
func (a *Art) Roads(area world.Area, season int) *image.NRGBA {
	if a == nil || season < 0 || season >= len(a.edge) || a.edge[season] == nil || area != world.Farm && area != world.Town {
		return nil
	}
	out := image.NewNRGBA(viewport)
	g := roadGrid(area)
	sheet := a.edge[season]
	for y := range g {
		for x := range g[y] {
			if !g.road(x, y) {
				continue
			}
			target := tileRect(x, y)
			if tile, ok := g.corner(x, y); ok {
				draw.Draw(out, target, sheet, tile, draw.Src)
				continue
			}
			if g.center(x, y) {
				v := hash(x, y)
				if a.accents != nil && roadMark(x, y) {
					draw.Draw(out, target, a.accents, image.Pt(int((v>>10)%3)*Tile, 0), draw.Src)
				} else {
					draw.Draw(out, target, sheet, image.Pt(Tile, 6*Tile), draw.Src)
				}
				continue
			}
			for qy := 0; qy < 2; qy++ {
				for qx := 0; qx < 2; qx++ {
					off := target.Min.Add(image.Pt(qx*Half, qy*Half))
					d := image.Rectangle{Min: off, Max: off.Add(image.Pt(Half, Half))}
					draw.Draw(out, d, sheet, g.quarter(x, y, qx, qy).Min, draw.Src)
				}
			}
		}
	}
	if a.steps != nil {
		b := []Box{FarmGatePave()}
		if area == world.Town {
			boxes := PlazaApron()
			b = append([]Box{TownLanePave(), FountainPave(), FountainPaveLink()}, boxes[:]...)
		}
		for _, box := range b {
			for _, s := range Pavement(box) {
				draw.Draw(out, s.Dst, a.steps, s.Src.Min, draw.Over)
			}
		}
	}
	return out
}
func (a *Art) Fountain() *image.NRGBA {
	if a == nil || a.shore == nil {
		return nil
	}
	out := image.NewNRGBA(image.Rect(0, 0, BasinSide, BasinSide))
	for _, s := range Basin(image.Point{}) {
		draw.Draw(out, s.Dst, a.shore, s.Src.Min, draw.Over)
	}
	return out
}

const (
	JetFrames = 8
	JetWidth  = 16
	JetHeight = 22
	JetLift   = 19
)

func JetFrame(elapsed float64, reduced bool) int {
	if reduced || !(elapsed > 0 && elapsed < 1e7) || math.IsNaN(elapsed) {
		return 0
	}
	return int(elapsed*6) % JetFrames
}
func (a *Art) JetFrames() (out [JetFrames]*image.NRGBA) {
	if a == nil || a.jet == nil {
		return
	}
	for i := range out {
		x := i * 32
		dst := image.NewNRGBA(image.Rect(0, 0, JetWidth, JetHeight))
		// Same offsets as Odin Fountain_Anim sourced parts after bottom anchoring:
		// crown y=-19..-10, stem y=-10..-1, foot y=-1..+3.
		draw.Draw(dst, image.Rect(0, 0, 16, 9), a.jet, image.Pt(x+8, 10), draw.Over)
		draw.Draw(dst, image.Rect(6, 9, 10, 18), a.jet, image.Pt(x+14, 19), draw.Over)
		draw.Draw(dst, image.Rect(4, 18, 12, 22), a.jet, image.Pt(x+12, 28), draw.Over)
		out[i] = dst
	}
	return
}
