package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"fmt"
)

func normalWeatherReview(n string) bool {
	switch n {
	case "weather-clear", "weather-cloudy", "weather-rain", "weather-snow", "weather-winter-clear", "weather-dawn", "weather-dusk", "weather-night", "weather-lanterns", "weather-town-clear":
		return true
	}
	return false
}
func ownerM9Scene(n string, s *farm.State, m *OwnerView) bool {
	if normalWeatherReview(n) {
		s.Player = world.Vec{X: world.BedPos.X + 65, Y: world.BedPos.Y + 35}
		m.CameraX, m.CameraY, m.Zoom = s.Player.X, s.Player.Y, 1.8
		m.Note = "Ordinary game calendar weather, not a Photo Studio filter. Fixed farmhouse camera; season and clock follow the source. No player save opened."
		if n == "weather-lanterns" || n == "weather-town-clear" {
			s.Area, s.Player = farm.Town, world.FountainPos.Add(world.Vec{Y:60})
			m.CameraX,m.CameraY=world.FountainPos.X,world.FountainPos.Y
			m.Note = "Ordinary Town at central fountain and lamps; compare the same view by day and after dark. Original local lantern sheet loaded."
		}
		return true
	}
	switch n {
	case "farm-start":
		*s = farm.New()
		m.Width, m.Height = 960, 600
		m.Note = "Normal double-click Go Demo: unmodified new farm, default English, normal 960x600 camera and installed local art. Fixed starting instant, no input or save."
		return true
	case "festival-plaza", "town-bench-world", "town-south-corner":
		s.Area, s.Day, s.Clock = farm.Town, 7, 242
		switch n {
		case "festival-plaza":
			s.Player = world.FestivalPos.Add(world.Vec{X: 24, Y: 22})
			m.Note = "Open fair at town bulletin with fountain, wandering neighbors and decorations; ordinary game."
		case "town-bench-world":
			s.Player = world.Vec{X: 880, Y: 486}
			m.Note = "Source Town bench at (880,464), visible within walking interaction distance; no sitting or world time advance triggered."
		default:
			s.Player = world.Vec{X: 1168, Y: 684}
			m.Note = "South Town path corner at (1168,656); only the actual landscape is shown, no map pin or discovery granted."
		}
		m.CameraX, m.CameraY, m.Zoom = s.Player.X, s.Player.Y, 2
		return true
	case "transplant-before", "transplant-after":
		s.Area, s.Level, s.Clock = farm.Farm, 2, 180
		s.Player = s.PlotPos(1).Add(world.Vec{X: 8, Y: 22})
		s.Plots[1] = farm.Plot{Crop: farm.CropBerry, Growth: .62, Fertilized: true}
		mid := s.PlotPos(1).Add(world.Vec{X: 8, Y: 0})
		m.CameraX, m.CameraY, m.Zoom = mid.X, mid.Y, 3.0
		m.Note = "Same farm, time, exact plot geometry and crop: before/after an explicit transplant between adjacent plots 2 and 3. No save loaded or written."
		return true
	case "market-outlook", "land-plan":
		s.Area = farm.Town
		c := 3
		if n == "land-plan" {
			c = 2
		}
		s.Player = world.Stalls[c]
		s.Player.Y += 52
		m.CameraX, m.CameraY, m.Zoom = s.Player.X, s.Player.Y, 1.65
		m.Note = "On-site read-only counter forecast/plan; bag/purse/deeds are generated. No transaction or progression."
		return true
	}
	return false
}
func (g *Game) prepareM9Review(m *OwnerView) error {
	if m.Scene == "transplant-after" {
		if e := g.setupTransplant("transplant-moved"); e != nil {
			return e
		}
		g.state.Player = g.state.PlotPos(1).Add(world.Vec{X: 8, Y: 22})
	} else if m.Scene == "farm-start" {
		g.opt.Vietnamese = false
		g.vi = false
		g.initializePrefs()
		g.camera = g.fit(true, g.state.Player.X, g.state.Player.Y)
		m.CameraX, m.CameraY, m.Zoom = g.camera.Target.X, g.camera.Target.Y, g.camera.Zoom
	} else if normalWeatherReview(m.Scene) {
		if e := g.setupWeather(m.Scene); e != nil {
			return e
		}
		g.camera = g.qaWorldCamera(m.Scene)
		m.CameraX, m.CameraY, m.Zoom = g.camera.Target.X, g.camera.Target.Y, g.camera.Zoom
	} else if m.Scene == "market-outlook" || m.Scene == "land-plan" {
		if e := g.setupInsightSmoke(m.Scene); e != nil {
			return e
		}
	} else if m.Scene == "festival-plaza" {
		if !g.plazaSmoke(m.Scene) {
			return fmt.Errorf("could not stage the open festival")
		}
	}
	return nil
}