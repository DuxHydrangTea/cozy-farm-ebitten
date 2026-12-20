package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/fieldart"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"image/color"
	"slices"
)

// Every open map cell is still farmable. A field-wide, gently scuffed soil bed
// hints at that potential without stamping exactly the same tile 592 times.
// Work and target eligibility remain solely in the simulation.
func undisturbedField(s *ebiten.Image, contrast bool) {
	x, y, w, h := world.FieldLeft*16, world.FieldTop*16, world.FieldCols*16, world.FieldRows*16
	c := color.NRGBA{R: 157, G: 137, B: 82, A: 94}
	if contrast {
		c = color.NRGBA{R: 108, G: 107, B: 65, A: 143}
	}
	vector.FillRect(s, float32(x), float32(y), float32(w), float32(h), c, false)
	// Short, irregular seed-bed furrows live in world coordinates. Keep open
	// grass and seasonal detail visible between them (including in winter).
	for row := 0; row < world.FieldRows*2; row++ {
		xx := 5 + groundNoise(row+801)%11
		for j := 0; xx < w-6; j++ {
			seed := groundNoise(row*83 + j + 2700)
			if seed%5 < 2 {
				n := min(w-xx-3, 3+seed%11)
				yy := y + row*8 + 2 + (seed/29)%3
				vector.FillRect(s, float32(x+xx), float32(yy), float32(n), 1, color.NRGBA{R: 113, G: 95, B: 61, A: 65}, false)
			}
			xx += 14 + seed%23
		}
	}
}

func (g *Game) cultivatedField(s *ebiten.Image) {
	z := g.camera.Zoom
	from := g.camera.Screen(world.Vec{X: world.FieldLeft * 16, Y: world.FieldTop * 16})
	if from.X > float64(g.w) || from.Y > float64(g.h) || from.X+world.FieldCols*16*z < 0 || from.Y+world.FieldRows*16*z < 0 {
		return
	}
	if !g.highContrast && g.fieldArt.Available() {
		im := g.fieldArt.Layer(fieldart.Snapshot(&g.state))
		if im != nil {
			op := &ebiten.DrawImageOptions{}
			op.Filter = ebiten.FilterNearest
			op.GeoM.Scale(z, z)
			op.GeoM.Translate(from.X, from.Y)
			s.DrawImage(im, op)
			g.landscape.CultivatedPasses++
			g.terrainRoles.Soils++
			return
		}
	}
	if !g.fieldEmptyTried && !g.highContrast {
		g.fieldEmptyTried = true
		if g.terrain != nil {
			im := ebiten.NewImage(16, 16)
			if g.terrain.Soil(im, 0, 0, false) {
				g.fieldEmpty = im
			} else {
				im.Deallocate()
			}
		}
	}
	for i := 0; i < farm.PlotCapacity(g.state.Level); i++ {
		pp := g.camera.Screen(g.state.PlotPos(i))
		x, y := pp.X, pp.Y
		if x < -8*z || x > float64(g.w)+8*z || y < -8*z || y > float64(g.h)+8*z {
			continue
		}
		planted := g.state.Plots[i].Crop != farm.CropNone
		if planted && g.plantedSoil(s, x, y, z) {
			g.terrainRoles.Soils++
			continue
		}
		if !planted && !g.highContrast && g.fieldEmpty != nil {
			op := &ebiten.DrawImageOptions{}
			op.Filter = ebiten.FilterNearest
			op.GeoM.Scale(z, z)
			op.GeoM.Translate(x-8*z, y-8*z)
			s.DrawImage(g.fieldEmpty, op)
			g.terrainRoles.Soils++
			continue
		}
		dark, light := rgb{127, 87, 54, 255}, rgb{180, 134, 84, 255}
		if planted {
			dark, light = rgb{77, 64, 39, 255}, rgb{132, 98, 66, 255}
		}
		if g.highContrast {
			dark, light = deep, rgb{189, 153, 100, 255}
			if planted {
				light = rgb{123, 82, 59, 255}
			}
		}
		// No private sheet: retain small covered islands with clear contrasting edges.
		fill(s, x-7*z, y-6*z, 14*z, 12*z, dark)
		fill(s, x-6*z, y-6*z, 12*z, 11*z, light)
		fill(s, x-4*z, y+1*z, 8*z, z, dark)
	}
}

// A stable slot number is not a draw depth after transplanting. Paint the
// entire soil layer first, then ascending world row/col so stems never sit
// behind the next cell's soil and sorting does not alter save identity.
func fieldRenderOrder(s *farm.State) (rows [world.FieldSlots]int, n int) {
	n = farm.PlotCapacity(s.Level)
	for i := 0; i < n; i++ {
		rows[i] = i
	}
	slices.SortFunc(rows[:n], func(a, b int) int { return world.FieldSlotID(&s.FieldCells, a) - world.FieldSlotID(&s.FieldCells, b) })
	return
}
