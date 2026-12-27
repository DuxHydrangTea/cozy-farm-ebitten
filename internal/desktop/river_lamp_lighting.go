package desktop

import (
	"image"
	"image/color"

	c "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// The original 16x48 lamp frame's only emissive pixels are the two
// opaque 2x5 panes. Verify this contract once while loading the CPU atlas,
// rather than reading GPU pixels during Draw. A replacement atlas with
// different glass geometry safely uses the ordinary day sprite.
var riverLampPanes = [...]image.Rectangle{
	image.Rect(6, 13, 8, 18),
	image.Rect(9, 13, 11, 18),
}

func riverLampFramesValid(sheet image.Image) bool {
	if sheet == nil || !image.Rect(0, 0, 48, 48).In(sheet.Bounds()) {
		return false
	}
	for y := 0; y < 48; y++ {
		for x := 0; x < 16; x++ {
			v := image.Pt(x, y)
			glass := v.In(riverLampPanes[0]) || v.In(riverLampPanes[1])
			a := color.NRGBAModel.Convert(sheet.At(x, y)).(color.NRGBA)
			b := color.NRGBAModel.Convert(sheet.At(x+16, y)).(color.NRGBA)
			d := color.NRGBAModel.Convert(sheet.At(x+32, y)).(color.NRGBA)
			if glass {
				if a.A != 255 || b.A != 255 || d.A != 255 {
					return false
				}
			} else if a != b || a != d {
				return false
			}
		}
	}
	return true
}

// riverLampLighting is local to one scene draw, including the farm JPEG.
// No persistent light state, clock changes, per-frame texture allocation,
// full-screen lightmap, shader readback, or changes to the depth queue.
type riverLampLighting struct {
	screen *e.Image
	scene  e.DrawImageOptions
	night  float32
	dim    float32
}

func riverLampHaloColor(maxAlpha, power float32) rgb {
	a := maxAlpha * power
	// rgb implements premultiplied color.RGBA. Keep every channel <= alpha.
	return rgb{uint8(a), uint8(.75 * a), uint8(.28 * a), uint8(a)}
}

func riverLampIntensity(night float32) float32 {
	return max(0, min(1, (night-.18)/.82))
}

// Draw the small stepped halo behind the verified sprite on its normal
// depth layer. For the two opaque glass strips only, remove those pixels
// from the current untinted view and place their emissive color on the
// destination. Full opacity makes this exactly equivalent to compositing
// the glass at the lamp's depth; any later sprite, player or opaque roof
// paints over it normally. The rest of the frame retains scene tint.
func (l riverLampLighting) draw(view, sprite *e.Image, x, y int, alpha float32, emissive bool) {
	if sprite == nil {
		return
	}
	visible := image.Rect(x-8, y+3, x+24, y+28).Overlaps(view.Bounds())
	power := riverLampIntensity(l.night)
	if !emissive || l.screen == nil || !visible || power <= 0 || alpha != 1 || sprite.Bounds().Size() != image.Pt(16, 48) {
		blitRiver(view, sprite, x, y, alpha)
		return
	}
	// Static native-pixel halo. No flicker; Reduced Motion uses the same
	// art. Its limited radius does not illuminate an entire neighbouring
	// building and later depth layers still occlude it.
	dot(view, float64(x+8), float64(y+15), 10, riverLampHaloColor(35, power))
	dot(view, float64(x+8), float64(y+15), 6, riverLampHaloColor(56, power))
	blitRiver(view, sprite, x, y, 1)
	red, green, blue := riverSceneTint(l.night, l.dim)
	// Lift the pane toward its authored emissive RGB, while retaining a
	// little weather ambience. Keep alpha 1; otherwise clearing the pane
	// would incorrectly reveal the previous destination instead of terrain.
	lift := .55 + .40*power
	for _, pane := range riverLampPanes {
		target := pane.Add(image.Pt(x, y)).Intersect(view.Bounds())
		if target.Empty() {
			continue
		}
		local := target.Sub(image.Pt(x, y))
		pixels := cutRiver(sprite, local.Min.X, local.Min.Y, local.Dx(), local.Dy())
		view.SubImage(target).(*e.Image).Clear()
		op := l.scene
		op.GeoM.Reset()
		op.GeoM.Translate(float64(target.Min.X), float64(target.Min.Y))
		op.GeoM.Concat(l.scene.GeoM)
		op.ColorScale.Reset()
		op.ColorScale.Scale(red+(1-red)*lift, green+(1-green)*lift, blue+(1-blue)*lift, 1)
		l.screen.DrawImage(pixels, &op)
	}
}

func (g *riverGame) drawLitFarmObject(o r.Object, ox, oy int, alpha float32, lampKey string, l riverLampLighting) {
	if o.Kind != r.Lamp || lampKey == "lamp" || g.art[lampKey] == nil {
		g.riverObjectWithLamp(o, ox, oy, alpha, lampKey, nil)
		return
	}
	spec := r.ObjectSpecFor(o.Kind)
	v := o.Anchor()
	im := g.art[lampKey]
	x := int(v.X) - ox + spec.DrawShift[0] - im.Bounds().Dx()/2
	y := int(v.Y) - oy + r.Tile/2 + spec.DrawShift[1] - im.Bounds().Dy()
	l.draw(g.view, im, x, y, alpha, true)
}

func (g *riverGame) drawLitTownLamp(f c.TownFixture, ox, oy int, l riverLampLighting) bool {
	if f.Sprite != "lamp" {
		return false
	}
	key := riverLampArtKey(l.night)
	im := g.art[key]
	if key == "lamp" || im == nil {
		return false
	}
	_, shift := g.townFrame(f.Sprite)
	v := townPt(f.Cell).Center()
	x := int(v.X) + shift.X - im.Bounds().Dx()/2 - ox
	y := int(v.Y) + shift.Y + 8 - im.Bounds().Dy() - oy
	l.draw(g.view, im, x, y, 1, true)
	return true
}
