package desktop

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
	"github.com/hajimehoshi/ebiten/v2"
)

// Called inside the existing real but offscreen Ebitengine native proof. Both
// sheets below are generated color blocks. No owner artwork or saves are read.
func probeAmbientNative() error {
	root, e := os.MkdirTemp("", "cozy-go-synthetic-weather-")
	if e != nil {
		return e
	}
	defer os.Remove(root)
	write := func(name string, img *image.RGBA) error {
		dir := filepath.Join(root, filepath.Dir(name))
		if e := os.Mkdir(dir, 0700); e != nil {
			return e
		}
		f, e := os.OpenFile(filepath.Join(root, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		en := png.Encode(f, img)
		ce := f.Close()
		if en != nil {
			return en
		}
		return ce
	}
	cloud := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := range 128 {
		for x := range 128 {
			c := color.RGBA{R: 255, B: 255, A: 255}
			if x < 64 && y < 64 {
				c = color.RGBA{G: 255, A: 255}
			}
			if x >= 64 && y >= 64 {
				c = color.RGBA{R: 255, A: 255}
			}
			cloud.SetRGBA(x, y, c)
		}
	}
	lamp := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			lamp.SetRGBA(x, y, color.RGBA{R: 255, B: 240, A: 255})
		}
	}
	for _, q := range []struct {
		name string
		im   *image.RGBA
	}{{"Weather effects/Clouds.png", cloud}, {"Outdoor decoration/Lantern.png", lamp}} {
		if e := write(q.name, q.im); e != nil {
			return e
		}
		defer os.Remove(filepath.Join(root, filepath.Dir(q.name)))
		defer os.Remove(filepath.Join(root, q.name))
	}
	g := testDesktop()
	g.state.Day = 2
	g.state.Clock = 180
	g.w, g.h = 1600, 1000
	g.air = loadAmbient(root)
	defer g.air.close()
	if g.air.cloud == nil || g.air.lantern == nil {
		return fmt.Errorf("synthetic sheets not loaded")
	}
	g.camera = world.Camera{Zoom: 1}
	s := ebiten.NewImageWithOptions(image.Rect(0, 0, g.w, g.h), &ebiten.NewImageOptions{Unmanaged: true})
	defer s.Deallocate()
	s.Fill(color.Black)
	at := func(x, y int) color.RGBA {
		b := make([]byte, 4)
		s.SubImage(image.Rect(x, y, x+1, y+1)).(*ebiten.Image).ReadPixels(b)
		return color.RGBA{R: b[0], G: b[1], B: b[2], A: b[3]}
	}
	g.drawClouds(s)
	a, b := at(260, 245), at(920, 615)
	if a.G < 50 || a.R != 0 || a.B != 0 || b.R < 50 || b.G != 0 || b.B != 0 || at(12, 12) != (color.RGBA{A: 255}) {
		return fmt.Errorf("source cloud crop, tint or anchor wrong: %v %v", a, b)
	}
	s.Fill(color.Black)
	g.highContrast = true
	g.drawClouds(s)
	if at(260, 245) != (color.RGBA{A: 255}) {
		return fmt.Errorf("high-contrast cloud remained")
	}
	g.highContrast = false
	g.state.Area = farm.Town
	g.state.Clock = 550
	s.Fill(color.Black)
	g.drawLanterns(s)
	if at(735, 421) != (color.RGBA{R: 255, B: 240, A: 255}) || at(882, 421) != (color.RGBA{R: 255, B: 240, A: 255}) {
		return fmt.Errorf("original Town lamps failed at both prescribed plaza positions")
	}
	s.Fill(color.Black)
	g.state.Clock = 180
	g.drawLanterns(s)
	if at(735, 421) != (color.RGBA{A: 255}) {
		return fmt.Errorf("day lamp must be absent")
	}
	g.state.Clock = 550
	g.highContrast = true
	g.drawLanterns(s)
	if at(735, 421) == (color.RGBA{R: 255, B: 240, A: 255}) {
		return fmt.Errorf("high-contrast fallback used local sprite")
	}
	return nil
}
