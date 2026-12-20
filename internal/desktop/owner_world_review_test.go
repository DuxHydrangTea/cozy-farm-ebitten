package desktop

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"testing"
)

func TestOwnerOrdinaryWeatherUsesMatchedLensWithoutStudioOrSaves(t *testing.T) {
	var cams [2]world.Camera
	for _, n := range []string{"weather-clear", "weather-cloudy", "weather-rain", "weather-winter-clear", "weather-snow", "weather-dawn", "weather-dusk", "weather-night", "weather-town-clear", "weather-lanterns"} {
		s, m, e := ownerScene(n)
		if e != nil {
			t.Fatal(n, e)
		}
		g := Game{state: s, w: 1200, h: 700, opt: Options{Demo: true}}
		if e = g.prepareOwnerReview(&m); e != nil {
			t.Fatal(n, e)
		}
		if g.menu != playing || g.opt.SavePhoto != nil || g.state.Clock != m.Clock || g.state.Day != m.Day || g.state.Player.X <= 0 {
			t.Fatal("not ordinary isolated gameplay", n)
		}
		k := g.state.Area
		if cams[k].Zoom != 0 && cams[k] != g.camera {
			t.Fatal("moving comparison camera", n)
		}
		cams[k] = g.camera
		sky, light, _ := g.weatherNow()
		if light != m.Clock {
			t.Fatal("Studio changed light")
		}
		if n == "weather-snow" && sky != 4 || n == "weather-rain" && sky != 3 {
			t.Fatal("wrong weather", n, sky)
		}
	}
	for _, n := range []string{"festival-plaza", "town-bench-world", "town-south-corner", "market-outlook", "land-plan"} {
		s, m, e := ownerScene(n)
		if e != nil || s.Area != farm.Town {
			t.Fatal("not Town", n)
		}
		g := Game{state: s, w: 1200, h: 700, opt: Options{Demo: true}}
		if e = g.prepareOwnerReview(&m); e != nil {
			t.Fatal(n, e)
		}
	}
}
