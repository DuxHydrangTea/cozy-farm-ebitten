package desktop

import (
	"bytes"
	_ "embed"
	"image"
	"image/png"
	"sync"

	e "github.com/hajimehoshi/ebiten/v2"
)

// Mộc & Lá: original code-generated sprite atlas. No licensed item/terrain
// artwork is embedded by this theme; actual items retain the game's own art.
//
//go:embed mocla/atlas.png
var mocLaPNG []byte

type mocLaSpec struct{ X, Y, W, H, Slice int }

var mocLaSpecs = map[string]mocLaSpec{
	"panel_paper":            {2, 2, 32, 32, 8},
	"panel_forest":           {38, 2, 32, 32, 8},
	"panel_tooltip":          {74, 2, 32, 32, 8},
	"panel_alert":            {110, 2, 32, 32, 8},
	"button_normal":          {146, 2, 28, 20, 5},
	"button_hover":           {182, 2, 28, 20, 5},
	"button_pressed":         {218, 2, 28, 20, 5},
	"button_focus":           {254, 2, 28, 20, 5},
	"button_secondary":       {290, 2, 28, 20, 5},
	"button_secondary_hover": {326, 2, 28, 20, 5},
	"button_disabled":        {2, 38, 28, 20, 5},
	"button_danger":          {38, 38, 28, 20, 5},
	"slot_normal":            {74, 38, 26, 26, 6},
	"slot_hover":             {110, 38, 26, 26, 6},
	"slot_selected":          {146, 38, 26, 26, 6},
	"slot_locked":            {182, 38, 26, 26, 6},
	"tab_idle":               {218, 38, 28, 18, 5},
	"tab_active":             {254, 38, 28, 18, 5},
	"tab_disabled":           {290, 38, 28, 18, 5},
	"input_idle":             {326, 38, 28, 16, 4},
	"input_focus":            {2, 74, 28, 16, 4},
	"input_error":            {38, 74, 28, 16, 4},
	"progress_track":         {74, 74, 24, 9, 4},
	"progress_fill_green":    {110, 74, 12, 5, 2},
	"progress_fill_blue":     {146, 74, 12, 5, 2},
	"progress_fill_gold":     {182, 74, 12, 5, 2},
	"progress_fill_red":      {218, 74, 12, 5, 2},
	"keycap":                 {254, 110, 16, 16, 4},
	"badge_info":             {290, 110, 20, 12, 4},
	"badge_good":             {326, 110, 20, 12, 4},
	"badge_warn":             {2, 146, 20, 12, 4},
	"badge_error":            {38, 146, 20, 12, 4},
}

var (
	mocLaOnce   sync.Once
	mocLaPieces map[string][9]*e.Image
	mocLaInk    = rgb{52, 69, 57, 255}
	mocLaCream  = rgb{247, 237, 207, 255}
	mocLaMuted  = rgb{113, 110, 85, 255}
	mocLaGold   = rgb{233, 182, 84, 255}
	mocLaError  = rgb{169, 74, 64, 255}
	mocLaBack   = rgb{38, 62, 52, 255}
)

func mocLaSourceRects(s mocLaSpec) [9]image.Rectangle {
	x := [4]int{s.X, s.X + s.Slice, s.X + s.W - s.Slice, s.X + s.W}
	y := [4]int{s.Y, s.Y + s.Slice, s.Y + s.H - s.Slice, s.Y + s.H}
	var out [9]image.Rectangle
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			out[i*3+j] = image.Rect(x[j], y[i], x[j+1], y[i+1])
		}
	}
	return out
}

// Logical coordinates stay in the existing 1280x720 layout. Integer
// corners and nearest-sampled rails are preserved regardless of size;
// small controls use the largest fitting integer corner scale.
func mocLaDestinationRects(s mocLaSpec, b box) [9]image.Rectangle {
	return mocLaDestinationRectsScale(s, b, 2)
}

func mocLaDestinationRectsScale(s mocLaSpec, b box, scale int) [9]image.Rectangle {
	if b.w <= s.Slice*4 || b.h <= s.Slice*4 {
		scale = 1
	}
	cx, cy := min(s.Slice*scale, b.w/2), min(s.Slice*scale, b.h/2)
	x := [4]int{b.x, b.x + cx, b.x + b.w - cx, b.x + b.w}
	y := [4]int{b.y, b.y + cy, b.y + b.h - cy, b.y + b.h}
	var out [9]image.Rectangle
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			out[i*3+j] = image.Rect(x[j], y[i], x[j+1], y[i+1])
		}
	}
	return out
}

func mocLaInit() {
	mocLaOnce.Do(func() {
		im, err := png.Decode(bytes.NewReader(mocLaPNG))
		if err != nil {
			panic("invalid embedded Mộc & Lá atlas: " + err.Error())
		}
		atlas := e.NewImageFromImage(im)
		mocLaPieces = make(map[string][9]*e.Image, len(mocLaSpecs))
		for name, s := range mocLaSpecs {
			var pieces [9]*e.Image
			for i, rect := range mocLaSourceRects(s) {
				pieces[i] = atlas.SubImage(rect).(*e.Image)
			}
			mocLaPieces[name] = pieces
		}
	})
}

// Fixed sprite geometry; no per-frame texture allocation or cache growth.
func mocLaDraw(dst *e.Image, name string, b box) { mocLaDrawScale(dst, name, b, 2) }

func mocLaDrawScale(dst *e.Image, name string, b box, scale int) {
	s, ok := mocLaSpecs[name]
	if !ok || b.w <= 0 || b.h <= 0 {
		return
	}
	mocLaInit()
	p := mocLaPieces[name]
	ds := mocLaDestinationRectsScale(s, b, scale)
	for i, r := range ds {
		if r.Empty() {
			continue
		}
		src := p[i]
		var op e.DrawImageOptions
		op.Filter = e.FilterNearest
		op.GeoM.Scale(float64(r.Dx())/float64(src.Bounds().Dx()), float64(r.Dy())/float64(src.Bounds().Dy()))
		op.GeoM.Translate(float64(r.Min.X), float64(r.Min.Y))
		dst.DrawImage(src, &op)
	}
}

// Active/selected and keyboard focus are distinct: selection changes the
// base color; focus adds a separate amber outline inside the hitbox.
func mocLaButton(dst *e.Image, b box, primary, enabled, focused, hover bool) rgb {
	name, fg := "button_secondary", mocLaInk
	if primary {
		name, fg = "button_normal", mocLaCream
	}
	if hover && enabled {
		if primary {
			name = "button_hover"
		} else {
			name = "button_secondary_hover"
		}
	}
	if !enabled {
		name, fg = "button_disabled", mocLaInk
	}
	if focused && enabled && primary {
		name = "button_focus"
	}
	scale := 2
	if b.h <= 44 {
		scale = 1
	}
	mocLaDrawScale(dst, name, b, scale)
	if focused && enabled && !primary {
		border(dst, float64(b.x+3), float64(b.y+3), float64(b.w-7), float64(b.h-9), 2, mocLaGold)
	}
	return fg
}

// Align visible Noto text inside the painted face, above the shadow rail.
func mocLaLabelY(b box, size float64) float64 {
	return float64(b.y) + max(2., (float64(b.h)-size*1.3)/2-2)
}
