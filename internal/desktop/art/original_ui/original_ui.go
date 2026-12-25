// Package originalui provides approved original UI symbols. They are not gameplay IDs.
package originalui

import (
	"cozyfarm.local/golang/internal/desktop/art/internal/artpng"
	"embed"
	"fmt"
	"image"
	"sync"
)

//go:embed resident_order.png collection_journal.png affinity_gift.png kitchen_recipe.png market_stall.png milestone_reward.png
var assets embed.FS

var entries = [...]struct{ name, hash string }{
	{"resident_order", "49ae815e80651bbb75425fcc296d9abe5352d0e9f0b7cd52c61e3b89c6065714"},
	{"collection_journal", "8984243818e66f26d5ec4ec68f698d1448d8d8c76d5301e5282c53ef635f196f"},
	{"affinity_gift", "09f495a2c57bdc2bee44d86dd8d69837bde5724ec45aa30224c16207de6def7b"},
	{"kitchen_recipe", "c30ee17c4f24be746a934631a2f7d69b2992ed9538a015758011684b95824d57"},
	{"market_stall", "99cb97b735b5d99c81f456f447457cc8d36097f30df608affcb29efdbe936f6c"},
	{"milestone_reward", "160b7cc83a73a15a0c51c39ed30f14253354815acc220c4568233460d77a2956"},
}

// Names returns a fresh copy of the exact semantic keys.
func Names() []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.name
	}
	return out
}

type cache struct {
	icons map[string]image.Image
	err   error
}

var decoded = sync.OnceValue(func() cache {
	out := make(map[string]image.Image, len(entries))
	for _, e := range entries {
		b, err := assets.ReadFile(e.name + ".png")
		if err != nil {
			return cache{err: err}
		}
		im, err := artpng.Decode(b, 1, e.hash)
		if err != nil {
			return cache{err: fmt.Errorf("original UI %s: %w", e.name, err)}
		}
		out[e.name] = artpng.CellView(im, 0)
	}
	return cache{icons: out}
})

// Validate decodes and checks all embedded UI assets once.
func Validate() error { return decoded().err }

// Load returns a cached read-only 16x16 image for an exact key.
func Load(name string) (image.Image, error) {
	c := decoded()
	if c.err != nil {
		return nil, c.err
	}
	im, ok := c.icons[name]
	if !ok {
		return nil, fmt.Errorf("unknown original UI key %q", name)
	}
	return im, nil
}
