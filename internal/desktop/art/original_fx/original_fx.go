// Package originalfx provides original cosmetic effect frame art only.
// It does not start effects, update game state or control time.
package originalfx

import (
	"cozyfarm.local/golang/internal/desktop/art/internal/artpng"
	"embed"
	"fmt"
	"image"
	"sync"
)

//go:embed hoe_crumbs_strip.png hoe_crumbs_reduced.png forge_sparks_strip.png forge_sparks_reduced.png cooking_steam_strip.png discovery_twinkle_strip.png discovery_twinkle_reduced.png
var assets embed.FS

const ReferenceTickHz = 60

// Spec is a value copy of the reviewed preview metadata, not gameplay timing.
type Spec struct {
	Name                                 string
	Frames, TicksPerFrame, DurationTicks int
	Anchor                               image.Point
	Loop                                 bool
}

var entries = [...]struct {
	spec                   Spec
	stripHash, reducedHash string
}{
	{Spec{Name: "hoe_crumbs", Frames: 5, TicksPerFrame: 6, DurationTicks: 30, Anchor: image.Pt(8, 13), Loop: false}, "d0f57403070237ee36e2d0da1295b87e5dd43019c7deeb35e03352f4eead41a1", "bdfd15f8ba6510c50e32adf059c55b8056bffb6855a014e69f17bcd2162fb4d4"},
	{Spec{Name: "forge_sparks", Frames: 5, TicksPerFrame: 6, DurationTicks: 30, Anchor: image.Pt(8, 12), Loop: false}, "71556354af0be4589b32caa76760f4329a0264c299204d371c97d122fa34e08e", "887b9450c9257b3c7238a93570c8fb5811badf84a4fffdb65996b4b0d864eea3"},
	{Spec{Name: "cooking_steam", Frames: 5, TicksPerFrame: 9, DurationTicks: 45, Anchor: image.Pt(8, 14), Loop: true}, "dedb5f1a13985c6983b0501c91a2d645a188ea90a1c5281254cef2f0d2f04468", ""},
	{Spec{Name: "discovery_twinkle", Frames: 5, TicksPerFrame: 6, DurationTicks: 30, Anchor: image.Pt(8, 8), Loop: false}, "b9ea21014a6daf967d883ce2be4d6d1ca45c24fb97ed3e97e58615f91d5bcdef", "85b2c5fe04efd89c9cf33367da44f1ac8d4b3fcafe7593fbb66e2f99a41fe799"},
}

// Effect contains cached read-only 16x16 frame views over a single decoded strip.
type Effect struct {
	spec    Spec
	frames  []image.Image
	reduced image.Image
}

func (e Effect) Spec() Spec { return e.spec }
func (e Effect) Frame(index int) (image.Image, error) {
	if index < 0 || index >= len(e.frames) {
		return nil, fmt.Errorf("invalid %s frame %d", e.spec.Name, index)
	}
	return e.frames[index], nil
}

// Reduced returns the exact approved static cue; never advances or requires a clock.
func (e Effect) Reduced() image.Image { return e.reduced }

func Names() []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.spec.Name
	}
	return out
}

type cache struct {
	effects map[string]Effect
	err     error
}

var decoded = sync.OnceValue(func() cache {
	out := make(map[string]Effect, len(entries))
	for _, e := range entries {
		s := e.spec
		if s.Frames != 5 || s.TicksPerFrame <= 0 || s.DurationTicks != s.Frames*s.TicksPerFrame ||
			!s.Anchor.In(image.Rect(0, 0, artpng.Cell, artpng.Cell)) || (s.Loop && s.TicksPerFrame != 9) ||
			(!s.Loop && s.TicksPerFrame != 6) {
			return cache{err: fmt.Errorf("invalid original FX metadata: %s", s.Name)}
		}
		b, err := assets.ReadFile(s.Name + "_strip.png")
		if err != nil {
			return cache{err: err}
		}
		strip, err := artpng.Decode(b, s.Frames, e.stripHash)
		if err != nil {
			return cache{err: fmt.Errorf("original FX %s: %w", s.Name, err)}
		}
		frames := make([]image.Image, s.Frames)
		for i := range frames {
			frames[i] = artpng.CellView(strip, i)
		}
		static := frames[0] // cooking steam Reduced Motion exactly equals the first frame.
		if e.reducedHash != "" {
			b, err = assets.ReadFile(s.Name + "_reduced.png")
			if err != nil {
				return cache{err: err}
			}
			im, err := artpng.Decode(b, 1, e.reducedHash)
			if err != nil {
				return cache{err: fmt.Errorf("original FX static %s: %w", s.Name, err)}
			}
			static = artpng.CellView(im, 0)
		}
		out[s.Name] = Effect{spec: s, frames: frames, reduced: static}
	}
	return cache{effects: out}
})

func Validate() error { return decoded().err }
func Load(name string) (Effect, error) {
	c := decoded()
	if c.err != nil {
		return Effect{}, c.err
	}
	fx, ok := c.effects[name]
	if !ok {
		return Effect{}, fmt.Errorf("unknown original FX key %q", name)
	}
	return fx, nil
}
