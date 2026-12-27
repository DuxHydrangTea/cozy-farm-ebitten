// Package originalfood exposes approved project-owned food art. It does not
// register inventory IDs or recipes and has no graphical-runtime dependency.
package originalfood

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"slices"
	"sync"
)

//go:embed *.png
var assets embed.FS

var names = [...]string{"bread_loaf", "salad_bowl", "cooked_fish_dish", "fruit_tart", "flour_sack", "honey_jar"}

// Names returns a new list of the six approved art keys, not game item IDs.
func Names() []string { return slices.Clone(names[:]) }

// readOnly prevents callers from mutating the shared cached pixel buffers.
type readOnly struct{ image.Image }

type cache struct {
	images map[string]image.Image
	err    error
}

var decoded = sync.OnceValue(func() cache {
	imgs, err := decodeAll(assets)
	return cache{imgs, err}
})

// Validate verifies all embedded assets. Call during content/art validation.
func Validate() error { return decoded().err }

// Load returns a cached, read-only decoded PNG for the exact approved key.
// A desktop renderer can create its own Ebiten image once from this result,
// then cache and draw it with nearest-neighbor sampling.
func Load(name string) (image.Image, error) {
	if !slices.Contains(names[:], name) {
		return nil, fmt.Errorf("original food: unknown art key %q", name)
	}
	c := decoded()
	if c.err != nil {
		return nil, c.err
	}
	return c.images[name], nil
}

func decodeAll(source interface {
	ReadDir(string) ([]fs.DirEntry, error)
	ReadFile(string) ([]byte, error)
}) (map[string]image.Image, error) {
	files, err := source.ReadDir(".")
	if err != nil {
		return nil, err
	}
	if len(files) != len(names) {
		return nil, fmt.Errorf("original food: expected %d embedded PNGs, got %d", len(names), len(files))
	}
	imgs := make(map[string]image.Image, len(names))
	for _, name := range names {
		b, err := source.ReadFile(name + ".png")
		if err != nil {
			return nil, err
		}
		// PNG IHDR is mandatory and precedes all other chunks. Color type 6
		// means RGBA, bit depth 8. Avoid accepting indexed/transcoded assets.
		if len(b) < 33 || string(b[12:16]) != "IHDR" || b[24] != 8 || b[25] != 6 {
			return nil, fmt.Errorf("original food %s: expected 8-bit RGBA PNG", name)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(b))
		if err != nil {
			return nil, fmt.Errorf("original food %s: %w", name, err)
		}
		if cfg.Width != 16 || cfg.Height != 16 {
			return nil, fmt.Errorf("original food %s: expected 16x16, got %dx%d", name, cfg.Width, cfg.Height)
		}
		im, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			return nil, fmt.Errorf("original food %s: %w", name, err)
		}
		opaque := 0
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				_, _, _, a := im.At(x, y).RGBA()
				if a != 0 && a != 65535 {
					return nil, fmt.Errorf("original food %s: partial alpha at %d,%d", name, x, y)
				}
				if a == 65535 {
					if x == 0 || y == 0 || x == 15 || y == 15 {
						return nil, fmt.Errorf("original food %s: opaque edge", name)
					}
					opaque++
				}
			}
		}
		if opaque == 0 {
			return nil, fmt.Errorf("original food %s: empty", name)
		}
		imgs[name] = readOnly{im}
	}
	return imgs, nil
}
