// Package desktop's visual review entry is deliberately independent of smoke capture.
// The caller cannot choose assets, camera coordinates, player data or output path.
package desktop

import (
	"bytes"
	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/animalart"
	"cozyfarm.local/golang/internal/cropart"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/fieldart"
	"cozyfarm.local/golang/internal/itemart"
	"cozyfarm.local/golang/internal/meadow"
	"cozyfarm.local/golang/internal/penart"
	"cozyfarm.local/golang/internal/structureart"
	"cozyfarm.local/golang/internal/terrainart"
	"cozyfarm.local/golang/internal/townart"
	"cozyfarm.local/golang/internal/treeart"
	"cozyfarm.local/golang/internal/world"
	"errors"
	"fmt"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"
	"image"
	"os"
	"path/filepath"
)

type OwnerView struct {
	Landscape                     LandscapeDrawStats
	Scene                         string
	Day                           int
	Clock, CameraX, CameraY, Zoom float64
	Width, Height                 int
	FarmLevel                     int
	Note                          string
}

func ownerScene(scene string) (farm.State, OwnerView, error) {
	g := farm.New()
	g.Day = 1
	g.Clock = 140
	g.Level = 4
	r := OwnerView{Scene: scene, Day: 1, Clock: 140, Width: 1200, Height: 700, FarmLevel: 4}
	switch scene {
	case "farm-pens":
		g.Player = world.Vec{X: 703, Y: 230}
		r.CameraX, r.CameraY, r.Zoom = 795, 220, 1.55
		for i, b := range []int{farm.Chicken, farm.Chicken, farm.Chicken, farm.Duck, farm.Cow, farm.Sheep} {
			g.Animals[i] = farm.Animal{Kind: b, Progress: float64(i%3) * .38}
		}
		r.Note = "Generated farm herd: chicken coop, duck pond & deck, cow barn, sheep shelter. Ordinary daytime appearance; original interaction positions."
	case "farm-cattle":
		g.Player = world.Vec{X: 905, Y: 240}
		r.CameraX, r.CameraY, r.Zoom = 905, 182, 2.3
		g.Animals[0] = farm.Animal{Kind: farm.Cow}
		g.Animals[1] = farm.Animal{Kind: farm.Cow, Progress: 1}
		g.Animals[2] = farm.Animal{Kind: farm.Sheep}
		g.Animals[3] = farm.Animal{Kind: farm.Duck}
		r.Note = "Generated cow pasture at real pen: two cows, sheep shelter edge, state-specific empty trough and nearby duck pond."
	case "town-stalls":
		g.Area = farm.Town
		g.Player = townWeatherFoot()
		r.CameraX, r.CameraY, r.Zoom = 795, 455, 1.17
		r.Note = "Generated Town, fountain and five merchant stalls; no actual farm progress or profile read."
	case "farm-terrain":
		g.Player = g.PlotPos(1)
		g.Player.Y += 18
		r.CameraX, r.CameraY, r.Zoom = 560, 505, 1.75
		for i, kind := range []int{farm.CropWheat, farm.CropBerry, farm.CropPumpkin, farm.CropSunflower} {
			g.Plots[i] = farm.Plot{Crop: kind, Growth: []float64{.4, .75, 1, .5}[i]}
		}
		r.Note = "Generated field near the road: seasonal grass, road, cropped soil, field rail and wheat/berry/pumpkin/sunflower. M6 layers in this build."
	case "studio-rain", "studio-clear":
		g.Clock, r.Clock = 180, 180
		g.Player = world.BedPos
		r.CameraX, r.CameraY, r.Zoom = g.Player.X, g.Player.Y, 1.65
		r.Note = "Photo Studio at farmhouse; fixed Dusk lighting, clear sky. Same seed, background, simulation time and lens as the rain view."
		if scene == "studio-rain" {
			r.Note = "Photo Studio at farmhouse; fixed Dusk lighting and rain. Same seed, background, simulation time and lens as the clear view."
		}
	case "farm-compost", "farm-pantry":
		g.Player = world.ProcessPos
		r.CameraX, r.CameraY, r.Zoom = g.Player.X, g.Player.Y, 1.65
		g.Inv[farm.Wheat], g.Inv[farm.Berry] = 2, 3
		g.Animals[0] = farm.Animal{Kind: farm.Cow, Progress: 1}
		g.Animals[1] = farm.Animal{Kind: farm.Chicken, Progress: 1}
		g.Inv[farm.Fertilizer] = farm.InventoryLimit - 1
		r.Note = "Generated example at the actual Farm workshop. No recipe or transfer is executed; local item icons and numbers are rendered in the ordinary panel."
	case "town-favor":
		g.Day, r.Day = 2, 2
		g.Area = farm.Town
		r.CameraX, r.CameraY, r.Zoom = 795, 455, 1.65
		r.Note = "Synthetic accepted Mira favor at her actual scheduled Town location. The game selects her dynamic map pin; no actual profile or order is touched."
	case "town-errand":
		g.Area, g.Player = farm.Town, townWeatherFoot()
		g.Day, g.Clock, r.Day, r.Clock = 4, farm.Dusk-9, 4, farm.Dusk-9
		r.CameraX, r.CameraY, r.Zoom = 795, 455, 1.17
		r.Note = "Generated Town notebook at the central fountain, shortly before dusk. Proposed itinerary only; no travel, purchase or save."
	default:
		if !ownerM9Scene(scene, &g, &r) {
			return farm.State{}, OwnerView{}, errors.New("unsupported private review scene; choose one of the documented fixed game locations")
		}
	}
	return g, r, nil
}

type reviewDisplay struct {
	g     *Game
	meta  OwnerView
	off   *ebiten.Image
	frame *image.RGBA
	err   error
}

func (r *reviewDisplay) Layout(w, h int) (int, int) { return r.meta.Width, r.meta.Height }
func (r *reviewDisplay) Update() error {
	if r.err != nil {
		return r.err
	}
	if r.frame != nil {
		return ebiten.Termination
	}
	return nil
}
func (r *reviewDisplay) Draw(screen *ebiten.Image) {
	if r.frame != nil || r.err != nil {
		return
	}
	if r.g.menu == studioPanel {
		r.g.drawStudio(r.off)
	} else {
		r.g.render(r.off)
	}
	// Verify that the native renderer actually used the supplied ground layers.
	a := r.g.terrain.Drawn()
	if a.Grass == 0 || (a.Paths == 0 && r.g.terrainRoles.Paths == 0) {
		r.err = errors.New("native scene did not draw the real local terrain")
		return
	}
	im := image.NewRGBA(r.off.Bounds())
	r.off.ReadPixels(im.Pix)
	r.frame = im
	screen.DrawImage(r.off, nil)
}

// OwnerReview returns a composed game-view frame, not a source texture. It consumes no
// keyboard, mouse or controller events, and has no callbacks to open any profile or file.
func OwnerReview(scene string) (*image.RGBA, OwnerView, error) {
	s, m, e := ownerScene(scene)
	if e != nil {
		return nil, m, e
	}
	exe, e := os.Executable()
	if e != nil {
		return nil, m, e
	}
	root := filepath.Join(filepath.Dir(exe), "assets")
	if got := terrainart.Inspect(root); got != (terrainart.Report{Grass: 4, Paths: 1, Soils: 2, Fences: 1}) {
		return nil, m, fmt.Errorf("local licensed terrain incomplete: %+v", got)
	}
	font := goregular.TTF
	if win := os.Getenv("WINDIR"); win != "" {
		if b, x := os.ReadFile(filepath.Join(win, "Fonts", "segoeui.ttf")); x == nil {
			font = b
		}
	}
	f, e := text.NewGoTextFaceSource(bytes.NewReader(font))
	if e != nil {
		return nil, m, e
	}
	g := &Game{opt: Options{Demo: true, Vietnamese: true}, state: s, font: f, vi: true, w: m.Width, h: m.Height, bgArea: -1, menu: playing, requireNeutral: true}
	g.camera = world.Camera{Target: world.Vec{X: m.CameraX, Y: m.CameraY}, Offset: world.Vec{X: float64(m.Width) / 2, Y: float64(m.Height) / 2}, Zoom: m.Zoom}
	if e := g.prepareOwnerReview(&m); e != nil {
		return nil, m, e
	}
	var ar actors.Report
	g.sprites, ar = actors.Load(root)
	defer g.sprites.Close()
	var eCount, nt, trees, icons, crops, houses int
	g.livestock, eCount = animalart.Load(root)
	g.plants, crops = cropart.Load(root)
	defer g.plants.Close()
	g.buildings, houses = structureart.Load(root)
	defer g.buildings.Close()
	g.townObjects, nt = townart.Load(root)
	var pens penart.Report
	g.pens, pens = penart.Load(root)
	defer g.pens.Close()
	g.treeImages, trees = treeart.Load(root)
	g.itemImages, icons = itemart.Load(root)
	g.air = loadAmbient(root)
	defer g.air.close()
	if g.air.cloud == nil || g.air.lantern == nil {
		return nil, m, errors.New("incomplete local cloud or lantern art")
	}
	g.roadArt = loadGroundM11(root)
	defer g.roadArt.close()
	g.meadow = meadow.Load(root)
	defer g.meadow.Close()
	g.fieldArt = fieldart.Load(root)
	defer g.fieldArt.Close()
	defer func() {
		if g.fieldEmpty != nil {
			g.fieldEmpty.Deallocate()
		}
	}()
	g.terrain = terrainart.Load(root)
	defer g.terrain.Close()
	defer g.livestock.Close()
	defer g.townObjects.Close()
	defer g.treeImages.Close()
	defer g.itemImages.Close()
	if ar.PlayerLayers != 6 || ar.NPCs != 7 || eCount != 5 || nt != 5 || trees != 4 || icons < 1 || pens.Count != 8 || crops != 2 || houses != 3 {
		return nil, m, fmt.Errorf("incomplete local scene assets (%+v, animals %d, Town %d, trees %d, icon sheets %d)", ar, eCount, nt, trees, icons)
	}
	r := &reviewDisplay{g: g, meta: m, off: ebiten.NewImage(m.Width, m.Height)}
	defer r.off.Deallocate()
	ebiten.SetWindowTitle("Cozy Farm | private local visual review")
	ebiten.SetWindowSize(m.Width, m.Height)
	ebiten.SetWindowPosition(-18000, -18000)
	ebiten.SetRunnableOnUnfocused(true)
	e = ebiten.RunGameWithOptions(r, &ebiten.RunGameOptions{InitUnfocused: true, SkipTaskbar: true})
	if e != nil {
		return nil, m, e
	}
	if r.err != nil {
		return nil, m, r.err
	}
	if r.frame == nil {
		return nil, m, errors.New("no native frame rendered")
	}
	m.Landscape = g.landscape
	return r.frame, m, nil
}

func (g *Game) prepareOwnerReview(m *OwnerView) error {
	switch m.Scene {
	case "studio-rain", "studio-clear":
		g.openStudio()
		g.photo.view.Sky, g.photo.view.Light = 1, 3
		if m.Scene == "studio-rain" {
			g.photo.view.Sky = 3
		}
		g.photo.view.Overlay = false
		g.photo.view.Adjust(g.w, g.h, 0, 0, 0, 0, 0, false, false)
		c := g.photo.view.Camera
		m.CameraX, m.CameraY, m.Zoom = c.Target.X, c.Target.Y, c.Zoom
	case "farm-pantry", "farm-compost":
		g.pantryOpen(m.Scene == "farm-compost")
		if m.Scene == "farm-pantry" {
			g.artisan.index = 1
		}
	case "town-favor":
		if e := g.setupFavorSmoke(false); e != nil {
			return e
		}
		g.camera = g.fit(true, g.state.Player.X, g.state.Player.Y)
		m.CameraX, m.CameraY, m.Zoom = g.camera.Target.X, g.camera.Target.Y, g.camera.Zoom
	case "town-errand":
		if !g.setupErrandsSmoke("errands-best") {
			return errors.New("could not prepare Town itinerary")
		}
	}
	if e := g.prepareM9Review(m); e != nil {
		return e
	}
	m.Day, m.Clock, m.FarmLevel = g.state.Day, g.state.Clock, g.state.Level
	return nil
}
