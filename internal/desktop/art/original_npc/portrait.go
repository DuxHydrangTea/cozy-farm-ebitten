// Package originalnpc exposes reviewed project-owned original portraits.
// The caller may omit portraits if the exact verified asset set cannot load.
package originalnpc

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"slices"
	"sync"
)

//go:embed portraits/*.png
var art embed.FS

const PortraitSize = 64

var residents = []string{"lien", "hai", "thao", "hoa", "nam", "binh", "son", "tu"}
var expressions = []string{"neutral", "smile", "thoughtful"}

// readOnly avoids exposing the cached pixel buffers through Set or SubImage.
type readOnly struct{ source image.Image }

func (v *readOnly) ColorModel() color.Model { return v.source.ColorModel() }
func (v *readOnly) Bounds() image.Rectangle { return v.source.Bounds() }
func (v *readOnly) At(x, y int) color.Color { return v.source.At(x, y) }

type portraitCache struct {
	images map[string]image.Image
	err    error
}

var decoded = sync.OnceValue(func() portraitCache {
	files, err := art.ReadDir("portraits")
	if err != nil {
		return portraitCache{err: err}
	}
	if len(files) != len(residents)*len(expressions) || len(expectedPortraitSHA) != len(files) {
		return portraitCache{err: fmt.Errorf("original NPC: exact 24 portrait PNGs required")}
	}
	out := make(map[string]image.Image, len(files))
	for _, id := range residents {
		for _, expr := range expressions {
			name := id + "_" + expr + ".png"
			hash, ok := expectedPortraitSHA[name]
			if !ok {
				return portraitCache{err: fmt.Errorf("original NPC: missing expected checksum for %s", name)}
			}
			b, err := art.ReadFile("portraits/" + name)
			if err != nil {
				return portraitCache{err: err}
			}
			im, err := decodePortraitPNG(b, hash)
			if err != nil {
				return portraitCache{err: fmt.Errorf("original NPC %s: %w", name, err)}
			}
			out[id+"/"+expr] = im
		}
	}
	return portraitCache{images: out}
})

// Validate checks the entire portrait set once before returning it to callers.
func Validate() error { return decoded().err }

// Load returns the cached exact-key image or nil. If any embedded image is
// missing/corrupt, no mismatched-resolution or unverified fallback is returned.
// Existing name and role text remains the renderer's fallback.
func Load(id, expression string) image.Image {
	if !slices.Contains(residents, id) || !slices.Contains(expressions, expression) {
		return nil
	}
	c := decoded()
	if c.err != nil {
		return nil
	}
	return c.images[id+"/"+expression]
}
func decodePortraitPNG(b []byte, hash string) (image.Image, error) {
	if fmt.Sprintf("%x", sha256.Sum256(b)) != hash {
		return nil, fmt.Errorf("portrait SHA256 mismatch")
	}
	if len(b) < 33 || string(b[12:16]) != "IHDR" || b[24] != 8 || b[25] != 6 {
		return nil, fmt.Errorf("expected 8-bit RGBA PNG")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if cfg.Width != PortraitSize || cfg.Height != PortraitSize {
		return nil, fmt.Errorf("expected %dx%d portrait; got %dx%d", PortraitSize, PortraitSize, cfg.Width, cfg.Height)
	}
	im, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	opaque := 0
	for y := 0; y < PortraitSize; y++ {
		for x := 0; x < PortraitSize; x++ {
			_, _, _, a := im.At(x, y).RGBA()
			if a != 0 && a != 65535 {
				return nil, fmt.Errorf("partial alpha at %d,%d", x, y)
			}
			if a == 65535 {
				if x == 0 || y == 0 || x == PortraitSize-1 || y == PortraitSize-1 {
					return nil, fmt.Errorf("opaque border at %d,%d", x, y)
				}
				opaque++
			}
		}
	}
	if opaque == 0 {
		return nil, fmt.Errorf("empty portrait")
	}
	return &readOnly{im}, nil
}
