package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

func townWeatherFoot() world.Vec { return world.FountainPos.Add(world.Vec{Y: 60}) }

// Public smoke uses fixed illustrative lenses, not fictitious standing positions.
// Normal player camera and collisions are never routed through this function.
func (g *Game) qaWorldCamera(scene string) world.Camera {
	if scene != "weather-lanterns" && scene != "weather-town-clear" && scene != "town-lanes" && scene != "town-art" && scene != "town-art-hc" {
		return g.fit(true, g.state.Player.X, g.state.Player.Y)
	}
	p := world.FountainPos
	w, h := float64(g.w), float64(g.h)
	return world.FitCamera(p, p, p, 0, w, h, w, h, g.overview, true)
}
func (g *Game) landscapeSmoke(scene string) bool {
	switch scene {
	case "terrain-spring", "terrain-summer", "terrain-autumn", "terrain-winter", "terrain-hc":
		_ = g.setupWeather("weather-clear")
		g.state.Day = map[string]int{"terrain-spring": 1, "terrain-summer": 8, "terrain-autumn": 15, "terrain-winter": 22, "terrain-hc": 1}[scene]
		g.highContrast = scene == "terrain-hc"
	case "missing-crops":
		g.state.Level = 4
		g.state.Clock = 168
		kinds := [3]int{farm.CropMelon, farm.CropSnowTurnip, farm.CropMoonPlum}
		// A generated form comparison only: the ordinary render path still chooses
		// real optional sprites first, no new asset mapping or tool pose is invented.
		for j := 0; j < 6; j++ {
			growth := .45
			if j >= 3 {
				growth = 1
			}
			g.state.Plots[j] = farm.Plot{Crop: kinds[j%3], Growth: growth}
		}
		g.state.Player = g.state.PlotPos(2).Add(world.Vec{X: 8, Y: 35})
	case "cultivated-field":
		g.state.Level = 2
		g.state.Clock = 144
		coords := [][2]int{{27, 29}, {28, 29}, {29, 29}, {27, 30}, {28, 30}, {29, 30}, {27, 31}, {28, 31}, {29, 31}, {32, 30}}
		for j, p := range coords {
			g.state.FieldCells[j] = world.FieldID(p[0], p[1]) + 1
			if j != 4 && j != 6 {
				g.state.Plots[j] = farm.Plot{Crop: farm.CropWheat, Growth: .10 + float64(j%3)*.31, Fertilized: j == 2}
			}
		}
		g.state.Player = g.state.PlotPos(4).Add(world.Vec{Y: 34})
	case "town-lanes":
		g.state.Area = farm.Town
		g.state.Clock = 188
		g.state.Player = townWeatherFoot()
	case "pen-yard":
		g.state.Level = 2
		g.state.Clock = 158
		g.state.Player = world.PenPos(farm.Chicken).Add(world.Vec{Y: 63})
		g.state.AddAnimal(farm.Chicken)
		g.state.AddAnimal(farm.Chicken)
	default:
		return false
	}
	return true
}
