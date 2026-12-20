package desktop

import (
	"image"
	"math"
	"reflect"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

func TestWorldCalendarAndStudioPreviewHaveIndependentWeather(t *testing.T) {
	g := testDesktop()
	g.state.Day = 3
	g.state.Clock = 120
	g.visualAge = 19
	original := g.state
	g.photo.view.Sky = 4
	g.photo.view.Light = 4
	g.photo.phase = 32
	sky, light, phase := g.weatherNow()
	if sky != 3 || light != 120 || phase != 19 {
		t.Fatal("Studio settings leaked outside", sky, light, phase)
	}
	g.photo.clean = true
	sky, light, phase = g.weatherNow()
	if sky != 4 || light != 550 || phase != 32 {
		t.Fatal("wrong preview", sky, light, phase)
	}
	g.reduced = true
	_, _, phase = g.weatherNow()
	if phase != 0 {
		t.Fatal("preview rain keeps moving")
	}
	g.photo.clean = false
	sky, light, phase = g.weatherNow()
	if sky != 3 || light != 120 || phase != 0 {
		t.Fatal("reduced must freeze cosmetics only")
	}
	if !reflect.DeepEqual(original, g.state) {
		t.Fatal("light or weather altered progress")
	}
}
func TestSourceCloudBoundsTimingAndOcclusionLayer(t *testing.T) {
	a, ok := cloudAt(farm.Farm, 2, 180, 0, false, 0)
	if !ok || a.x != 50 || math.Abs(a.y-(245-420*.49/2)) > 1e-9 || a.w != 420 || a.source != image.Rect(0, 0, 64, 64) {
		t.Fatal(a, ok)
	}
	b, ok := cloudAt(farm.Town, 2, 180, 0, false, 1)
	if !ok || math.Abs(b.y-(665-320*.49/2)) > 1e-9 || b.source != image.Rect(64, 64, 128, 128) {
		t.Fatal(b, ok)
	}
	drift, _ := cloudAt(farm.Farm, 2, 180, 1, false, 0)
	if drift.x-a.x != 8 {
		t.Fatal("first cloud speed")
	}
	for _, sky := range []int{1, 3, 4} {
		if _, ok := cloudAt(0, sky, 120, 0, false, 0); ok {
			t.Fatal("wrong sky", sky)
		}
	}
	if _, ok := cloudAt(0, 2, 480, 0, false, 0); ok {
		t.Fatal("night cloud")
	}
	if _, ok := cloudAt(0, 2, 120, 0, true, 0); ok {
		t.Fatal("high contrast cloud")
	}
}
func TestSourceNightLightStrengthAndRealAnchors(t *testing.T) {
	if lampStrength(435) != 0 || lampStrength(457.5) != .5 || lampStrength(480) != 1 || lampStrength(550) != 1 {
		t.Fatal("dusk gain")
	}
	var a, b []world.Vec
	eachLamp(farm.Farm, func(p world.Vec) { a = append(a, p) })
	eachLamp(farm.Town, func(p world.Vec) { b = append(b, p) })
	if len(a) != 5 || len(b) != 8 || a[0] != (world.Vec{X: world.BedPos.X - 24, Y: world.BedPos.Y - 37}) || b[6] != (world.Vec{X: 735, Y: 421}) || b[7] != (world.Vec{X: 882, Y: 421}) {
		t.Fatal(a, b)
	}
}
func TestOrdinaryWeatherScenesAreRealWorldAtSameFarmCamera(t *testing.T) {
	g := testDesktop()
	var camera world.Camera
	for j, scene := range []string{"weather-clear", "weather-cloudy", "weather-rain", "weather-snow", "weather-dawn", "weather-dusk", "weather-night"} {
		if e := g.setupWeather(scene); e != nil {
			t.Fatal(e)
		}
		c := g.fit(true, g.state.Player.X, g.state.Player.Y)
		if j == 0 {
			camera = c
		} else if c != camera {
			t.Fatalf("unexpected composition change on %s", scene)
		}
		if g.menu != playing || g.photo.clean {
			t.Fatal("weather is not ordinary play")
		}
		sky, light, _ := g.weatherNow()
		if sky != []int{1, 2, 3, 4, 1, 1, 1}[j] || light != []float64{180, 180, 180, 180, 16, 463, 550}[j] {
			t.Fatal(scene, sky, light)
		}
	}
}
