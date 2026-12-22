package desktop

import (
	"fmt"
	"image"
	"strings"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const riverGridStep = 2 * r.Tile

func riverGridFirstLine(camera int) int {
	return (riverGridStep - camera%riverGridStep) % riverGridStep
}

func (g *riverGame) toggleRiverTileGrid() {
	g.debugTileGrid = !g.debugTileGrid
}

func (g *riverGame) riverTileGridVisible() bool {
	return g.debugTileGrid && !g.help && !g.mapOpen && !g.inv.open && !g.cropPicker && !g.farmPanel.open && !g.saveExit.open
}

func riverTileGridLabel(p r.Cell) string {
	if !p.Valid() {
		return "Lưới 16×16 px · Ô ngắm ngoài tầm"
	}
	names := [...]string{"cỏ", "đường", "nước", "cầu", "thác", "bến"}
	return fmt.Sprintf("Lưới 16×16 px · Hàng %d, cột %d · %s", p.Row, p.Col, names[r.Land(p)])
}

type riverTilePart struct {
	key    string
	bounds image.Rectangle
}

// Only base terrain and structural layers (bridge, falls, doorstep paving)
// enter this trace. Decoration, farm plots, objects and colors are not sources
// for the base atlas. The maximum is one base tile or four quarters, and two
// structural porch layers (when both entries in the porch loop qualify).
type riverTileSourceTrace struct {
	base            [4]riverTilePart
	overlays        [2]riverTilePart
	baseN, overlayN int
}

func (t *riverTileSourceTrace) record(key string, src *e.Image, overlay bool) {
	if t == nil {
		return
	}
	// Ebitengine SubImage keeps the original PNG origin, including loader
	// crops (e.g. seasonal atlas Y+80). Read it from the drawn source itself.
	t.note(riverTilePart{key: key, bounds: src.Bounds()}, overlay)
}

func (t *riverTileSourceTrace) note(part riverTilePart, overlay bool) {
	if overlay {
		if t.overlayN < len(t.overlays) {
			t.overlays[t.overlayN] = part
			t.overlayN++
		}
	} else if t.baseN < len(t.base) {
		t.base[t.baseN] = part
		t.baseN++
	}
}

func riverSourcePath(key string, paths map[string]string) string {
	if p := paths[key]; p != "" {
		return p
	}
	return key
}

func riverTilePartLabel(part riverTilePart, paths map[string]string) string {
	b := part.bounds
	return fmt.Sprintf("%s (%d,%d) %d×%d", riverSourcePath(part.key, paths), b.Min.X, b.Min.Y, b.Dx(), b.Dy())
}

func (t *riverTileSourceTrace) sourceLabels(aim r.Cell, paths map[string]string) (base, overlay string) {
	if t == nil || !aim.Valid() || t.baseN == 0 {
		return "", ""
	}
	base = "Nền · "
	if t.baseN == len(t.base) &&
		t.base[0].key == t.base[1].key &&
		t.base[0].key == t.base[2].key &&
		t.base[0].key == t.base[3].key &&
		t.base[0].bounds.Size() == t.base[1].bounds.Size() &&
		t.base[0].bounds.Size() == t.base[2].bounds.Size() &&
		t.base[0].bounds.Size() == t.base[3].bounds.Size() {
		a, b, c, d := t.base[0].bounds, t.base[1].bounds, t.base[2].bounds, t.base[3].bounds
		base += fmt.Sprintf("%s · %d×%d · TL %d,%d  TR %d,%d  BL %d,%d  BR %d,%d",
			riverSourcePath(t.base[0].key, paths), a.Dx(), a.Dy(), a.Min.X, a.Min.Y, b.Min.X, b.Min.Y, c.Min.X, c.Min.Y, d.Min.X, d.Min.Y)
	} else {
		var parts [4]string
		for i, part := range t.base[:t.baseN] {
			parts[i] = riverTilePartLabel(part, paths)
		}
		base += strings.Join(parts[:t.baseN], " · ")
	}
	if t.overlayN > 0 {
		var parts [2]string
		for i, part := range t.overlays[:t.overlayN] {
			parts[i] = riverTilePartLabel(part, paths)
		}
		overlay = "Phủ · " + strings.Join(parts[:t.overlayN], " · ")
	}
	return base, overlay
}

func (g *riverGame) drawRiverTileGrid(dst *e.Image, cam riverCamera, trace *riverTileSourceTrace) {
	if !g.riverTileGridVisible() {
		return
	}
	tint := rgb{17, 26, 19, 65}
	// Use the same snapped logical camera used by the terrain and target tiles.
	// A tile is still 16 native pixels. The 2× camera alone makes a 32px step.
	for x := riverGridFirstLine(cam.x); x < 1280; x += riverGridStep {
		fill(dst, float64(x), 0, 1, 720, tint)
	}
	for y := riverGridFirstLine(cam.y); y < 720; y += riverGridStep {
		fill(dst, 0, float64(y), 1280, 1, tint)
	}
	base, overlay := trace.sourceLabels(g.aim, g.artSourcePaths)
	const x, y, w = 340, 74, 600
	h := 34.
	if base != "" {
		h += 18
	}
	if overlay != "" {
		h += 18
	}
	fill(dst, x, y, w, h, rgb{25, 46, 37, 245})
	g.ui.fitLabel(dst, x+12, y+5, w-24, riverTileGridLabel(g.aim), 17, cream)
	if base != "" {
		g.ui.fitLabel(dst, x+12, y+27, w-24, base, 15, cream)
	}
	if overlay != "" {
		g.ui.fitLabel(dst, x+12, y+45, w-24, overlay, 15, cream)
	}
}

// The actual native fixture holds the same scene with the grid both on and off,
// with an odd snapped camera in each direction to catch drift from integer division.
func (g *riverGame) prepareRiverTileAtlas(scene string) error {
	s := g.s
	s.Minutes, s.Phase, s.Remaining = 720, 0, 200
	var player, aim r.Cell
	var want r.Terrain
	switch scene {
	case "tile-atlas-grass":
		player, aim, want = r.At(59, 97), r.At(59, 98), r.Grass
	case "tile-atlas-road":
		player, aim, want = r.At(56, 150), r.At(55, 150), r.Road
	case "tile-atlas-falls":
		player, aim, want = r.At(2, 171), r.At(1, 174), r.Falls
		g.frame = 8 // Choose animation frame 1 rather than zero.
	case "tile-atlas-paving":
		player, aim, want = r.At(51, 92), r.At(50, 92), r.Road
	case "tile-atlas-no-aim":
		if err := g.prepareRiverTileGrid(true); err != nil {
			return err
		}
		g.aim = r.At(-1, -1)
		return nil
	default:
		return fmt.Errorf("tile atlas fixture: unknown scene %s", scene)
	}
	s.Player = player.Center()
	if !s.Fits(s.Player) || r.Land(aim) != want {
		return fmt.Errorf("tile atlas fixture expected walkable player and %v terrain: %v & %v", want, player, aim)
	}
	g.follow.reset(s.Player)
	g.debugTileGrid, g.aim = true, aim
	return nil
}

func (g *riverGame) prepareRiverTileGrid(on bool) error {
	s := g.s
	s.Minutes, s.Phase, s.Remaining = 720, 0, 200
	s.Player = r.At(56, 168).Center()
	g.follow.reset(s.Player)
	g.follow.center = g.follow.center.Add(world.Vec{X: .5, Y: .5})
	g.aim = r.At(56, 170)
	cam := g.cameraPixels()
	if cam.x%2 != 1 || cam.y%2 != 1 || r.Land(g.aim) != r.Bridge {
		return fmt.Errorf("tile grid fixture expected an odd snapped bridge camera: %+v", cam)
	}
	g.debugTileGrid = on
	return nil
}
