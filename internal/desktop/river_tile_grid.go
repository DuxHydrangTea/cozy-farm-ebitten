package desktop

import (
	"fmt"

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

func (g *riverGame) drawRiverTileGrid(dst *e.Image, cam riverCamera) {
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
	fill(dst, 392, 74, 496, 34, rgb{25, 46, 37, 235})
	g.ui.fitLabel(dst, 404, 79, 472, riverTileGridLabel(g.aim), 17, cream)
}

// The actual native fixture holds the same scene with the grid both on and off,
// with an odd snapped camera in each direction to catch drift from integer division.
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
