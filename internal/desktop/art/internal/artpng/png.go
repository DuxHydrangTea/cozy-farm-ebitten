// Package artpng validates project-owned pixel-art PNGs without graphics-runtime dependencies.
package artpng

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/png"
)

const Cell = 16

// View exposes only read operations and rebases atlas cells to zero.
type view struct {
	source image.Image
	rect   image.Rectangle
}

func (v *view) ColorModel() color.Model { return v.source.ColorModel() }
func (v *view) Bounds() image.Rectangle { return image.Rect(0, 0, v.rect.Dx(), v.rect.Dy()) }
func (v *view) At(x, y int) color.Color {
	if !image.Pt(x, y).In(v.Bounds()) {
		return color.NRGBA{}
	}
	return v.source.At(x+v.rect.Min.X, y+v.rect.Min.Y)
}
func CellView(atlas image.Image, index int) image.Image {
	return &view{atlas, image.Rect(index*Cell, 0, (index+1)*Cell, Cell)}
}

// Decode checks the reviewed PNG hash, mode, dimensions, and binary alpha.
// Each cell needs at least one opaque pixel and a transparent 1px border.
func Decode(data []byte, count int, hash string) (image.Image, error) {
	if count < 1 || count > 5 {
		return nil, fmt.Errorf("invalid cell count: %d", count)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != hash {
		return nil, fmt.Errorf("PNG checksum mismatch: %s", got)
	}
	if len(data) < 33 || string(data[12:16]) != "IHDR" || data[24] != 8 || data[25] != 6 {
		return nil, fmt.Errorf("expected 8-bit RGBA PNG")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width != Cell*count || cfg.Height != Cell {
		return nil, fmt.Errorf("unexpected size %dx%d", cfg.Width, cfg.Height)
	}
	im, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	for n := 0; n < count; n++ {
		opaque := 0
		for y := 0; y < Cell; y++ {
			for x := 0; x < Cell; x++ {
				_, _, _, a := im.At(n*Cell+x, y).RGBA()
				if a != 0 && a != 65535 {
					return nil, fmt.Errorf("partial alpha: cell %d (%d,%d)", n, x, y)
				}
				if a == 65535 {
					if x == 0 || y == 0 || x == Cell-1 || y == Cell-1 {
						return nil, fmt.Errorf("opaque border: cell %d (%d,%d)", n, x, y)
					}
					opaque++
				}
			}
		}
		if opaque == 0 {
			return nil, fmt.Errorf("empty cell %d", n)
		}
	}
	return im, nil
}
