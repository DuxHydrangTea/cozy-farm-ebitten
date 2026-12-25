package desktop

import (
	"image"
	"image/color"
	"image/draw"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Each 16px stamp is anchored to one accepted plot. Never bleed a charged
// pour into a full, invalid or unpaid neighbour. Two different silhouettes
// remain legible even when the user plays without sound or colour.
const riverContactTicks = 16

func (g *riverGame) contactOwnsTarget(p r.Cell) bool {
	if g.swing == nil || (g.tool != r.Hoe && g.tool != r.Pour) {
		return false
	}
	for _, fx := range g.effects {
		if fx.cell == p && fx.tool == g.tool {
			return true
		}
	}
	return false
}

func riverContactStrip(tool r.Tool) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, 16*riverContactTicks, 16))
	// Palette from FarmLand_Tile, FarmLand_Wet_Tile and Rain_Drop_Impact.
	soil := color.NRGBA{184, 111, 80, 255}
	edge := color.NRGBA{228, 166, 114, 255}
	shadow := color.NRGBA{138, 72, 54, 255}
	drop := color.NRGBA{12, 241, 255, 210}
	for t := 0; t < riverContactTicks; t++ {
		frame := image.Rect(16*t, 0, 16*t+16, 16)
		dab := func(x, y, w, h int, c color.NRGBA) {
			if t >= 10 {
				c.A = uint8(int(c.A) * (16 - t) / 6)
			}
			dst := image.Rect(x, y, x+w, y+h).Add(frame.Min).Intersect(frame)
			draw.Draw(im, dst, image.NewUniform(c), image.Point{}, draw.Src)
		}
		if tool == r.Hoe {
			// Two torn ridges at contact, then three clods arc out and settle.
			if t < 9 {
				for i := 0; i < 3; i++ {
					x, y := 4+i*3, 10-i
					dab(x, y, 3, 2, shadow)
					dab(x, y-1, 2, 1, edge)
				}
			}
			spread := 2 + t*4/15
			lift := 4 * t * (15 - t) / 56
			for i, dx := range [...]int{-spread, 0, spread} {
				x, y := 7+dx, 9+i%2-lift
				if i == 1 {
					y -= 2
				}
				dab(x, y, 2, 2, soil)
				dab(x, y, 1, 1, edge)
				dab(x+1, y+2, 1, 1, shadow)
			}
		} else {
			// A broken oval expands across the soil as two droplets fall back in.
			rad := 2 + t*5/15
			dab(8-rad, 9, 1, 2, drop)
			dab(7+rad, 9, 1, 2, drop)
			dab(7, 10+rad/3, 3, 1, drop)
			if t < 11 {
				dab(7, 9-rad/3, 2, 1, drop)
			}
			if t < 10 {
				lift := 3 * t * (10 - t) / 14
				dab(6-t/3, 7-lift, 1, 2, drop)
				dab(9+t/3, 8-lift, 2, 1, drop)
			}
		}
	}
	return im
}

func (g *riverGame) drawSoilContact(fx fieldEffect, x, y int) {
	// The confirmed original hoe art replaces (never stacks with) the old
	// procedural hoe stamp. Its five frames fit the existing 16-tick
	// contact/HUD lifetime; water remains byte-for-byte on the old path.
	if fx.tool == r.Hoe && g.drawOriginalFX(g.view, "hoe_crumbs", fx.age*30/riverContactTicks, x, y+5, 1) {
		return
	}
	key := "contactHoe"
	if fx.tool == r.Pour {
		key = "contactPour"
	}
	sheet := g.art[key]
	if sheet == nil {
		sheet = e.NewImageFromImage(riverContactStrip(fx.tool))
		g.art[key] = sheet
	}
	blitRiver(g.view, cutRiver(sheet, fx.age*16, 0, 16, 16), x-8, y-8, 1)
}
