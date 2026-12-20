package desktop

import (
	"math"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/landground"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
)

type groundM11Art struct {
	art                        *landground.Art
	road, basin                *ebiten.Image
	jets                       [landground.JetFrames]*ebiten.Image
	jetPrepared, basinPrepared bool
	area, season               int
}

func loadGroundM11(root string) groundM11Art {
	return groundM11Art{art: landground.Load(root), area: -1, season: -1}
}
func (a *groundM11Art) close() {
	if a.road != nil {
		a.road.Deallocate()
		a.road = nil
	}
	if a.basin != nil {
		a.basin.Deallocate()
		a.basin = nil
	}
	for i, p := range a.jets {
		if p != nil {
			p.Deallocate()
			a.jets[i] = nil
		}
	}
}
func (g *Game) m11Roads(s *ebiten.Image, area int) bool {
	a := &g.roadArt
	if g.highContrast || a.art == nil {
		return false
	}
	season := farm.Season(g.state.Day)
	if a.area != area || a.season != season {
		if a.road != nil {
			a.road.Deallocate()
			a.road = nil
		}
		// Mark absent seasonal art as a cache entry as well; never build it again on
		// each focus/locale/lighting change unless its area or season changes.
		a.area, a.season = area, season
		if im := a.art.Roads(world.Area(area), season); im != nil {
			a.road = ebiten.NewImageFromImage(im)
		}
	}
	if a.road == nil {
		return false
	}
	s.DrawImage(a.road, &ebiten.DrawImageOptions{Filter: ebiten.FilterNearest})
	g.terrainRoles.Paths++
	g.landscape.RoadPasses++
	return true
}
func (g *Game) m11Basin(s *ebiten.Image) bool {
	a := &g.roadArt
	if g.highContrast || a.art == nil {
		return false
	}
	if !a.basinPrepared {
		a.basinPrepared = true
		if im := a.art.Fountain(); im != nil {
			a.basin = ebiten.NewImageFromImage(im)
		}
	}
	if a.basin == nil {
		return false
	}
	z := landground.BasinSide / 2
	var o ebiten.DrawImageOptions
	o.Filter = ebiten.FilterNearest
	o.GeoM.Translate(world.FountainPos.X-float64(z), world.FountainPos.Y-float64(z))
	s.DrawImage(a.basin, &o)
	g.landscape.Basins++
	return true
}
func (g *Game) m11Jet(s *ebiten.Image) {
	if g.state.Area != farm.Town || !(g.camera.Zoom > 0 && g.camera.Zoom <= 16) || g.highContrast {
		return
	}
	a := &g.roadArt
	if !a.jetPrepared {
		a.jetPrepared = true
		if a.art != nil {
			for i, im := range a.art.JetFrames() {
				if im != nil {
					a.jets[i] = ebiten.NewImageFromImage(im)
				}
			}
		}
	}
	z := g.camera.Zoom
	p := g.camera.Screen(world.FountainPos)
	bounds := s.Bounds()
	x, y := p.X-landground.JetWidth/2*z, p.Y-landground.JetLift*z
	if x+landground.JetWidth*z <= float64(bounds.Min.X) || x >= float64(bounds.Max.X) || y+landground.JetHeight*z <= float64(bounds.Min.Y) || y >= float64(bounds.Max.Y) {
		return
	}
	if im := a.jets[landground.JetFrame(g.visualAge, g.reduced)]; im != nil {
		o := ebiten.DrawImageOptions{Filter: ebiten.FilterNearest}
		o.GeoM.Scale(z, z)
		o.GeoM.Translate(math.Round(p.X-landground.JetWidth/2*z), math.Round(p.Y-landground.JetLift*z))
		s.DrawImage(im, &o)
		// Two tiny glints light up the narrow original animated silhouette
		// against the blue basin without widening the jet or its hit area.
		glint := rgb{205, 241, 242, 164}
		fill(s, math.Round(p.X-z/2), math.Round(p.Y-12*z), max(1, z), max(1, 2*z), glint)
		stroke(s, p.X-2.5*z, p.Y+4*z, p.X+2.5*z, p.Y+4*z, max(1, z), glint)
		g.landscape.VisibleJets++
		return
	}
	// Keep current geometry-only mode; missing licensed sprite is not an error.
}
