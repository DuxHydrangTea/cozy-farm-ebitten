package actors

import (
	"image"
	"image/draw"
	"image/png"
	"io"
	"os"

	"github.com/hajimehoshi/ebiten/v2"
)

// FishingSprites holds a separate six-row strip. Existing six-column clips,
// walking/tool poses and layers are not edited. Only known local sheet files
// are read; required clothing must contain visible art in every used frame.
type FishingSprites struct {
	composite *ebiten.Image
	frames    [6][9]*ebiten.Image
}

const rodPath = "Player/Tools/Fishing_Rod/Wooden_Fishing_Rod.png"

func readFishingSheet(root *os.Root, name string, w, h int) image.Image {
	f, err := root.Open(name)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxFile {
		return nil
	}
	cfg, err := png.DecodeConfig(io.LimitReader(f, maxFile))
	if err != nil || cfg.Width != w || cfg.Height != h {
		return nil
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	im, err := png.Decode(io.LimitReader(f, maxFile))
	if err != nil || im.Bounds() != image.Rect(0, 0, w, h) {
		return nil
	}
	return im
}
func fishingFrameRect(row, col int) image.Rectangle {
	return image.Rect(col*cell, row*cell, (col+1)*cell, (row+1)*cell)
}
func fishingFrameVisible(im image.Image, r image.Rectangle) bool {
	if im == nil || !r.In(im.Bounds()) {
		return false
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if _, _, _, a := im.At(x, y).RGBA(); a != 0 {
				return true
			}
		}
	}
	return false
}
func fishingStripValid(im image.Image, offset int) bool {
	for row := 0; row < 6; row++ {
		n := 9
		if row >= 3 {
			n = 8
		}
		for col := 0; col < n; col++ {
			if !fishingFrameVisible(im, fishingFrameRect(row+offset, col)) {
				return false
			}
		}
	}
	return true
}
func loadFishingCPU(rootPath string) *image.RGBA {
	if rootPath == "" {
		return nil
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil
	}
	defer root.Close()
	body := readFishingSheet(root, player.name, pw, ph)
	rod := readFishingSheet(root, rodPath, pw, 6*cell)
	if !fishingStripValid(body, 44) || !fishingStripValid(rod, 0) {
		return nil
	}
	layers := make([]image.Image, len(clothes))
	for i, name := range clothes {
		im := readFishingSheet(root, name, pw, ph)
		if !fishingStripValid(im, 44) {
			// Do not use naked base frames or an incorrect layer when the
			// owner's clothing sheet has no authored fishing rows.
			if i == 0 || i == 2 {
				return nil
			}
			continue
		}
		layers[i] = im
	}
	out := image.NewRGBA(image.Rect(0, 0, pw, 6*cell))
	for row := 0; row < 6; row++ {
		n := 9
		if row >= 3 {
			n = 8
		}
		for col := 0; col < n; col++ {
			dst := fishingFrameRect(row, col)
			src := fishingFrameRect(row+44, col).Min
			// Back-facing rod is behind clothing, faces and hair; other
			// directions place equipment between torso and hand overlays.
			if row%3 == 2 {
				draw.Draw(out, dst, rod, dst.Min, draw.Src)
				draw.Draw(out, dst, body, src, draw.Over)
			} else {
				draw.Draw(out, dst, body, src, draw.Src)
			}
			for i, im := range layers {
				if im != nil {
					draw.Draw(out, dst, im, src, draw.Over)
				}
				if i == 2 && row%3 != 2 {
					draw.Draw(out, dst, rod, dst.Min, draw.Over)
				}
			}
		}
	}
	return out
}
func LoadFishing(rootPath string) *FishingSprites {
	src := loadFishingCPU(rootPath)
	if src == nil {
		return nil
	}
	s := &FishingSprites{composite: ebiten.NewImageFromImage(src)}
	for row := 0; row < 6; row++ {
		n := 9
		if row >= 3 {
			n = 8
		}
		for col := 0; col < n; col++ {
			s.frames[row][col] = s.composite.SubImage(fishingFrameRect(row, col)).(*ebiten.Image)
		}
	}
	return s
}
func (s *FishingSprites) Draw(dst *ebiten.Image, x, y float64, facing int, reel bool, frame int) bool {
	if s == nil || s.composite == nil || dst == nil {
		return false
	}
	p := playerFrame(facing, false, 0)
	row := p.row
	n := 9
	if reel {
		row += 3
		n = 8
	}
	frame = max(0, min(n-1, frame))
	im := s.frames[row][frame]
	if im == nil {
		return false
	}
	var op ebiten.DrawImageOptions
	op.Filter = ebiten.FilterNearest
	op.GeoM.Translate(-32, -41)
	if p.mirror {
		op.GeoM.Scale(-1, 1)
	}
	op.GeoM.Translate(x, y)
	dst.DrawImage(im, &op)
	return true
}
