//go:build cozykitgpu

package ebitenkit

import (
	"fmt"
	"image"
	"image/color"
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/camera"
	"cozyfarm.local/golang/pkg/cozykit/tilemap"
	"github.com/hajimehoshi/ebiten/v2"
)

// Test này chạy trong tiến trình riêng vì Ebitengine chỉ cho RunGame một lần.
func TestTilePixels(t *testing.T) {
	if err := ebiten.RunGame(&pixelCheck{}); err != nil {
		t.Fatal(err)
	}
}

type pixelCheck struct{}

func (*pixelCheck) Layout(int, int) (int, int) { return 16, 16 }
func (*pixelCheck) Draw(*ebiten.Image)         {}
func (*pixelCheck) Update() error {
	// Atlas thử nghiệm hai ô vuông màu, không dùng dữ liệu trò chơi.
	const size = 4
	red := color.RGBA{R: 255, A: 255}
	blue := color.RGBA{B: 255, A: 255}
	atlas := ebiten.NewImage(2*size, size)
	defer atlas.Deallocate()
	atlas.Fill(red)
	atlas.SubImage(image.Rect(size, 0, 2*size, size)).(*ebiten.Image).Fill(blue)
	set, err := tilemap.NewSet([]tilemap.Tile{
		{ID: 1, Name: "static", Atlas: 0},
		{ID: 2, Name: "dynamic", Atlas: 1, Animation: []int{1, 0}, TicksPerFrame: 1},
	})
	if err != nil {
		return err
	}
	m, err := tilemap.DecodeJSON([]byte(`{"width":2,"height":1,"size":4,"chunk":1,"layers":[{"name":"base","data":[1,1]},{"name":"overlay","data":[2,0]}]}`), set)
	if err != nil {
		return err
	}
	c, err := NewChunks(m, Sheet{Image: atlas, Cell: image.Pt(size, size)})
	if err != nil {
		return err
	}
	defer c.Clear()
	dst := ebiten.NewImage(2*size, size)
	defer dst.Deallocate()
	for tick, expected := range [][2]color.RGBA{{blue, red}, {red, red}, {blue, red}, {red, red}, {red, {}}} {
		if tick == 3 {
			if err := m.Layer("overlay").Put(image.Point{}, 0); err != nil {
				return err
			}
		}
		if tick == 4 {
			if err := m.Layer("base").Put(image.Pt(1, 0), 0); err != nil {
				return err
			}
		}
		dst.Clear()
		n := c.Draw(dst, camera.Transform{Zoom: 1}, dst.Bounds(), uint64(tick))
		if n != [5]int{4, 0, 0, 1, 1}[tick] {
			return fmt.Errorf("tick %d: rebuilt %d", tick, n)
		}
		pixels := make([]byte, 2*size*size*4)
		dst.ReadPixels(pixels)
		for i := 0; i < len(pixels); i += 4 {
			got := color.RGBA{R: pixels[i], G: pixels[i+1], B: pixels[i+2], A: pixels[i+3]}
			if got != expected[i/4/size%2] {
				return fmt.Errorf("tick %d pixel %d: %v, want %v", tick, i/4, got, expected)
			}
		}
	}
	return ebiten.Termination
}
