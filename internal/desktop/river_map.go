package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

const riverMapScale = 4

// Extra footer line gives the existing map pin note its own space.
var riverMapFrame = box{96, 53, 1088, 636}
var riverMapArea = box{121, 121, r.Cols * riverMapScale, r.Rows * riverMapScale}
var riverMapClose = riverControl{rhMap, box{1031, 70, 125, 40}, "Đóng", "F4"}

// The survey samples the same terrain the player walks on; these colors
// highlight terrain categories, not a second set of game assets.
var riverMapPalette = [...]rgb{
	{124, 150, 60, 255},  // Grass (the underlying 16 px texture color)
	{235, 183, 115, 255}, // Road
	{51, 156, 203, 255},  // Water
	{172, 103, 68, 255},  // Bridge
	{144, 213, 224, 255}, // Falls
	{191, 143, 83, 255},  // Dock
}

func riverMapPixels() []byte {
	pix := make([]byte, 4*r.Size)
	for idx := 0; idx < r.Size; idx++ {
		p := r.From(idx)
		t := r.Land(p)
		c := riverMapPalette[t]
		if t == r.Grass {
			shade := patch(p, 11)
			c.R = uint8(float64(c.R) * (.86 + .23*shade))
			c.G = uint8(float64(c.G) * (.88 + .18*shade))
			c.B = uint8(float64(c.B) * (1.04 - .14*shade))
		}
		off := idx * 4
		pix[off+0], pix[off+1], pix[off+2], pix[off+3] = c.R, c.G, c.B, c.A
	}
	return pix
}

type riverMapMarker struct {
	name   string
	pos    world.Vec
	target r.Cell
	ink    rgb
}

var riverMapHome = rgb{253, 231, 154, 255}
var riverMapWell = rgb{181, 234, 253, 255}
var riverMapPen = rgb{251, 164, 110, 255}
var riverMapShed = rgb{223, 188, 239, 255}
var riverMapSilo = rgb{162, 231, 177, 255}

func riverMapMarkers(s *r.State) []riverMapMarker {
	markers := make([]riverMapMarker, 0, 8)
	for i, o := range s.Objects {
		var name string
		var ink rgb
		switch o.Kind {
		case r.House:
			name, ink = "Nhà / giỏ giao hàng", riverMapHome
		case r.Well:
			name, ink = "Giếng", riverMapWell
		case r.Barn:
			name, ink = "Chuồng bò", riverMapPen
		case r.Coop:
			name, ink = "Chuồng gà", riverMapPen
		case r.Shed:
			markers = append(markers, riverMapMarker{name: warehouseMapMarkerText(s, i), pos: o.Door().Center(), target: o.Door(), ink: riverMapShed})
			continue
		case r.Silo:
			markers = append(markers, riverMapMarker{name: "Silo cám", pos: o.Door().Center(), target: o.Door(), ink: riverMapSilo})
			continue
		default:
			continue
		}
		markers = append(markers, riverMapMarker{name: name, pos: o.Anchor(), target: o.Door(), ink: ink})
	}
	return markers
}

func riverMapPoint(v world.Vec) (float64, float64) {
	const scale = float64(riverMapScale) / r.Tile
	b := riverMapArea
	x := float64(b.x) + min(float64(b.w-6), max(6., v.X*scale))
	y := float64(b.y) + min(float64(b.h-6), max(6., v.Y*scale))
	return x, y
}

func riverMapToggleTap() bool {
	if inpututil.IsKeyJustPressed(e.KeyF4) {
		return true
	}
	for _, id := range e.AppendGamepadIDs(nil) {
		if e.IsStandardGamepadLayoutAvailable(id) && inpututil.IsStandardGamepadButtonJustPressed(id, e.StandardGamepadButtonFrontBottomLeft) {
			return true
		}
	}
	return false
}

func (g *riverGame) showRiverMap() {
	g.miningFeel.settle()
	g.mapRain = g.s.ForecastRain() // Snapshot taken on opening the map.
	g.mapOpen = true
	g.resetRiverMapPinInput()
	g.velocity = world.Vec{}
	g.held, g.pressedHUD, g.armedHUD = 0, 0, 0
	g.pointer, g.mouseWorld = false, false
}

func (g *riverGame) updateRiverMap() {
	if !e.IsFocused() {
		g.stepRiverMapPin(riverMapPinInput{lostFocus: true})
		return
	}
	if riverMapToggleTap() || riverControls().cancel {
		g.stepRiverMapPin(riverMapPinInput{close: true})
		return
	}
	x, y := e.CursorPosition()
	g.stepRiverMapPin(riverMapPinControls(x, y))
	g.hoveredHUD = 0
	if g.mapOpen && riverMapClose.b.contains(x, y) {
		g.hoveredHUD = rhMap
	}
}

func riverMapRainLines(look r.RainForecast) (now, next string) {
	now, next = "Hiện không mưa", "Không mưa trong 12 giờ tới"
	if look.Raining {
		now, next = "Đang mưa", "Chưa tạnh trong 12 giờ tới"
	}
	if look.ChangeIn == 0 {
		return now, next
	}
	hours, minutes := look.ChangeIn/60, look.ChangeIn%60
	var duration string
	switch {
	case hours == 0:
		duration = fmt.Sprintf("%d phút", minutes)
	case minutes == 0:
		duration = fmt.Sprintf("%d giờ", hours)
	default:
		duration = fmt.Sprintf("%d giờ %d phút", hours, minutes)
	}
	if look.Raining {
		return now, "Tạnh sau " + duration
	}
	return now, "Mưa sau " + duration
}

func (g *riverGame) drawRiverMap(dst *e.Image) {
	scene := g.renderState()
	if !g.mapOpen {
		return
	}
	if g.mapTexture == nil {
		g.mapTexture = e.NewImage(r.Cols, r.Rows)
		g.mapTexture.WritePixels(riverMapPixels())
	}
	const x, y = 121., 121.
	b := riverMapArea
	fill(dst, 0, 0, 1280, 720, rgb{14, 29, 25, 202})
	f := riverMapFrame
	bevel(dst, float64(f.x), float64(f.y), float64(f.w), float64(f.h), paper)
	g.ui.label(dst, 122, 68, "Bản đồ vùng ven suối", 31, bark)
	g.riverButton(dst, riverMapClose)
	op := &e.DrawImageOptions{Filter: e.FilterNearest}
	op.GeoM.Scale(riverMapScale, riverMapScale)
	op.GeoM.Translate(x, y)
	dst.DrawImage(g.mapTexture, op)

	mark := func(px, py, size float64, ink rgb) {
		border(dst, px-size/2-1, py-size/2-1, size+2, size+2, 1, deep)
		fill(dst, px-size/2, py-size/2, size, size, ink)
	}
	var cropCounts [len(riverMapCropLegend)]int
	for id, p := range scene.Fields {
		if status := riverMapCropState(p); status != riverMapNoCrop {
			cropCounts[status]++
			cell := r.From(id)
			drawRiverMapCrop(dst, x+float64(cell.Col*riverMapScale), y+float64(cell.Row*riverMapScale), 1, status)
		}
	}
	cam := g.cameraPixels()
	q := float64(riverMapScale) / (2 * r.Tile)
	border(dst, x+float64(cam.x)*q, y+float64(cam.y)*q, 1280*q, 720*q, 1, cream)
	for _, m := range riverMapMarkers(scene) {
		mx, my := riverMapPoint(m.pos)
		mark(mx, my, 8, m.ink)
	}
	gx, gy := riverMapPoint(r.FarmTownGate().Center())
	mark(gx, gy, 7, townSeed)
	g.ui.label(dst, gx+7, gy-12, "Lối vào phố", 14, deep)
	for _, spot := range r.FishingSpots() {
		if spot.Site == r.FishingFarm {
			sx, sy := riverMapPoint(spot.Stance.Center())
			mark(sx, sy, 8, maize)
			g.ui.label(dst, sx+7, sy-12, fishSpotName(spot.ID), 14, deep)
		}
	}
	px, py := riverMapPoint(scene.Player)
	mark(px, py, 11, mint)
	border(dst, x, y, float64(b.w), float64(b.h), 2, bark)

	sideX, sideY := x+float64(b.w)+22, y
	fill(dst, sideX, sideY, 213, 512, deep)
	g.ui.fitLabel(dst, sideX+13, sideY+12, 189, fmt.Sprintf("%d × %d ô đất", r.Cols, r.Rows), 22, maize)
	legendRow := func(row int, name string, ink rgb, crop riverMapCropStatus) {
		rowY := sideY + 53 + float64(row*24)
		if crop == riverMapNoCrop {
			mark(sideX+22, rowY+11, 9, ink)
		} else {
			drawRiverMapCrop(dst, sideX+18, rowY+7, 2, crop)
		}
		g.ui.fitLabel(dst, sideX+37, rowY+1, 165, name, 16, paper)
	}
	legendRow(0, "Bạn", mint, riverMapNoCrop)
	legendRow(1, "Nhà / giỏ giao hàng", riverMapHome, riverMapNoCrop)
	legendRow(2, "Giếng", riverMapWell, riverMapNoCrop)
	legendRow(3, "Chuồng bò / chuồng gà", riverMapPen, riverMapNoCrop)
	legendRow(4, "Kho", riverMapShed, riverMapNoCrop)
	for status := riverMapRipeCrop; status <= riverMapWetCrop; status++ {
		legendRow(4+int(status), riverMapCropCaption(status, cropCounts[status]), rgb{}, status)
	}
	legendRow(8, "Đường và cầu", riverMapPalette[r.Road], riverMapNoCrop)
	legendRow(9, "Suối và ao", riverMapPalette[r.Water], riverMapNoCrop)
	g.ui.fitLabel(dst, sideX+13, sideY+296, 192, "Khung sáng: vùng đang nhìn", 14, cream)
	at := r.Locate(scene.Player)
	g.ui.fitLabel(dst, sideX+13, sideY+318, 192, fmt.Sprintf("Bạn ở hàng %d, cột %d", at.Row+1, at.Col+1), 15, paper)
	fill(dst, sideX+13, sideY+348, 187, 1, farmMuted)
	g.ui.fitLabel(dst, sideX+13, sideY+358, 188, g.riverMapForecastHeading(), 15, cream)
	now, next := riverMapRainLines(g.mapRain)
	g.ui.fitLabel(dst, sideX+13, sideY+381, 188, now, 19, paper)
	g.ui.fitLabel(dst, sideX+13, sideY+407, 188, next, 16, riverMapWell)
	g.ui.fitLabel(dst, sideX+13, sideY+452, 188, g.riverClockModalText(), 16, mint)
	g.ui.fitLabel(dst, sideX+13, sideY+477, 193, "F4 / LT / Esc để trở về", 14, farmAmber)
	g.drawRiverMapPinMarks(dst)
	g.drawFarmJPEGButton(dst)
}
