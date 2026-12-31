// Chạy bằng go run ./examples/cozykit. Demo chỉ dùng hình tự tạo.
package main

import (
	"flag"
	"image"
	"image/color"
	"log"

	"cozyfarm.local/golang/pkg/cozykit/camera"
	kit "cozyfarm.local/golang/pkg/cozykit/ebitenkit"
	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"cozyfarm.local/golang/pkg/cozykit/ui"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
)

var smoke = flag.Bool("smoke", false, "exit after 30 ticks")
var view = image.Rect(0, 0, 480, 270)
var cam = camera.Transform{Zoom: 1}

type game struct {
	scenes  kit.Scenes
	keys    kit.Actions
	devices kit.Devices
	debug   kit.Debug
	images  kit.Images
	clip    kit.Clip
	actor   kit.Sprite
	box     image.Rectangle
	queue   kit.Queue
	buttons kit.Buttons
	sparks  *kit.Particles
	ticks   int
}

func (g *game) Layout(int, int) (int, int) { return view.Dx(), view.Dy() }
func (g *game) Update() error {
	g.ticks++
	if *smoke && g.ticks > 30 {
		return ebiten.Termination
	}
	g.keys.Poll(&g.devices)
	if g.keys["debug"].Pressed() {
		g.debug.Enabled = !g.debug.Enabled
	}
	if err := g.scenes.Update(); err != nil {
		return err
	}
	g.debug.Tick(g.queue.Len())
	return nil
}
func (g *game) Draw(dst *ebiten.Image) {
	g.scenes.Draw(dst)
	g.debug.Draw(dst, ebitenutil.DebugPrint, g.box)
}

type lab struct{ g *game }

func (l lab) Update() error {
	g := l.g
	if g.keys["pause"].Pressed() || (*smoke && g.ticks == 15) {
		g.scenes.Push(pause{g})
		return nil
	}
	g.sparks.Tick()
	if g.ticks > 1 {
		g.clip.Tick()
	}
	g.actor.Image = g.clip.Current()
	delta := 0
	if g.keys["left"].Pressed() {
		delta--
	}
	if g.keys["right"].Pressed() {
		delta++
	}
	click := g.keys["click"]
	picked := g.buttons.Update(kit.ButtonInput{Cursor: image.Pt(ebiten.CursorPosition()), Press: click.Pressed(), Release: click.Released, Step: delta, Confirm: g.keys["use"].Pressed() || (*smoke && g.ticks == 5), Cancel: !ebiten.IsFocused() && !*smoke})
	if picked >= 0 {
		from := g.actor.Position
		g.sparks.Emit(kit.Sprite{Image: g.actor.Image, Scale: .5}, kit.Tween{From: from, To: from.Add(geometry.Vec2{X: float64((picked - 1) * 90), Y: -80}), Ticks: 40})
	}
	g.queue.Reset(view)
	g.queue.Add(&g.actor, 0, g.actor.Position.Y, g.box)
	return nil
}
func (l lab) Draw(dst *ebiten.Image) {
	g := l.g
	dst.Fill(color.RGBA{24, 57, 48, 255})
	g.queue.Draw(dst, cam)
	g.sparks.Draw(dst, cam)
	g.buttons.Draw(dst, color.RGBA{53, 103, 96, 255}, color.RGBA{204, 123, 43, 255}, func(i int, r image.Rectangle) {
		ebitenutil.DebugPrintAt(dst, []string{"Left", "Up", "Right"}[i], r.Min.X+20, r.Min.Y+6)
	})
	ebitenutil.DebugPrintAt(dst, "Arrows + Space / click    Esc pause    F3 debug", 50, 240)
}

type pause struct{ g *game }

func (p pause) Enter() { p.g.buttons.Update(kit.ButtonInput{Cancel: true}) }
func (p pause) Update() error {
	if p.g.keys["pause"].Pressed() || (*smoke && p.g.ticks == 20) {
		p.g.scenes.Pop()
	}
	return nil
}
func (p pause) Draw(dst *ebiten.Image) { ebitenutil.DebugPrintAt(dst, "Paused", 218, 160) }

func main() {
	flag.Parse()
	g := &game{sparks: kit.NewParticles(12), box: image.Rect(224, 108, 256, 140)}
	g.debug.Enabled = true
	g.buttons = kit.Buttons{Row: ui.CenteredRow(view.Dx(), 190, 3, 80, 30, 8), Focus: 1}
	g.keys = kit.Actions{
		"left":  {Binding: kit.Binding{Keys: []ebiten.Key{ebiten.KeyArrowLeft}}},
		"right": {Binding: kit.Binding{Keys: []ebiten.Key{ebiten.KeyArrowRight}}},
		"use":   {Binding: kit.Binding{Keys: []ebiten.Key{ebiten.KeySpace}, Buttons: []ebiten.StandardGamepadButton{ebiten.StandardGamepadButtonRightBottom}}},
		"pause": {Binding: kit.Binding{Keys: []ebiten.Key{ebiten.KeyEscape}}},
		"debug": {Binding: kit.Binding{Keys: []ebiten.Key{ebiten.KeyF3}}},
		"click": {Binding: kit.Binding{Mouse: []ebiten.MouseButton{ebiten.MouseButtonLeft}}},
	}
	img, err := g.images.Get("blocks", func(string) (*ebiten.Image, error) {
		img := ebiten.NewImage(64, 32)
		img.Fill(color.RGBA{230, 173, 64, 255})
		img.SubImage(image.Rect(32, 0, 64, 32)).(*ebiten.Image).Fill(color.RGBA{148, 211, 120, 255})
		return img, nil
	})
	if err != nil {
		log.Fatal(err)
	}
	defer g.images.Clear()
	sheet := kit.Sheet{Image: img, Cell: image.Pt(32, 32)}
	g.clip = kit.Clip{Frames: []*ebiten.Image{sheet.Frame(0), sheet.Frame(1)}, Loop: true, TicksPerFrame: 20}
	g.actor = kit.Sprite{Origin: geometry.Vec2{X: 16, Y: 32}, Position: geometry.Vec2{X: 240, Y: 140}}
	g.scenes.Push(lab{g})
	ebiten.SetWindowTitle("CozyKit")
	ebiten.SetWindowSize(960, 540)
	if err := ebiten.RunGame(g); err != nil {
		log.Fatal(err)
	}
}
