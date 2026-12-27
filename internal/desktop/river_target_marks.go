package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

type riverTargetCue struct {
	tint  rgb
	glyph [5]uint8
}

// The tile border still carries the familiar tint. A small high-contrast
// corner mark describes the same target without relying on hue or obscuring
// the crop. These marks belong to tool targets, not construction or aim itself.
var riverTargetCues = [...]riverTargetCue{
	r.Invalid: {rgb{244, 106, 93, 255}, [5]uint8{0b10001, 0b01010, 0b00100, 0b01010, 0b10001}},  // ×
	r.Ready:   {rgb{153, 255, 173, 255}, [5]uint8{0b00100, 0b00100, 0b11111, 0b00100, 0b00100}}, // +
	r.DryCan:  {rgb{255, 183, 64, 255}, [5]uint8{0b00100, 0b00100, 0b00100, 0b00000, 0b00100}},  // !
	r.Full:    {rgb{108, 207, 247, 255}, [5]uint8{0b00000, 0b11111, 0b00000, 0b11111, 0b00000}}, // =
	r.BagFull: {rgb{224, 178, 250, 255}, [5]uint8{0b11111, 0b10001, 0b10001, 0b10001, 0b11111}}, // □
}

func (g *riverGame) riverWaterPreviewIsWide() bool {
	return g.tool == r.Pour && g.charge() > 0
}

func (g *riverGame) riverFarmCardTip(f r.Plot) string {
	if f.Growth < 1 {
		if g.riverRealClockActive() {
			return g.riverRealtimeCropETA(f)
		}
		return farmRemaining(f.Timing().WetDaysLeft, g.s.DebugGrowth)
	}
	if g.tool == r.Reap && !g.s.CanCarry(r.ProduceItem(f.Crop), 1) {
		return "Cây đã chín · Túi đầy"
	}
	return "Sẵn sàng thu hoạch"
}

func riverCueFor(status r.Status) riverTargetCue {
	if status < 0 || int(status) >= len(riverTargetCues) {
		status = r.Invalid
	}
	return riverTargetCues[status]
}

func drawRiverTargetMark(dst *e.Image, x, y float64, cue riverTargetCue) {
	fill(dst, x+2, y+2, 14, 14, deep)
	for row, bits := range cue.glyph {
		for col := 0; col < 5; col++ {
			if bits&(1<<uint(4-col)) != 0 {
				fill(dst, x+4+float64(2*col), y+4+float64(2*row), 2, 2, cream)
			}
		}
	}
}
