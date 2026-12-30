//go:build !js

package desktop

import e "github.com/hajimehoshi/ebiten/v2"

const (
	mmoFarmHUDHeight       = riverFarmTopOverscan * 2
	mmoFarmBottomHUDHeight = 94
	mmoFarmWorldBottom     = 720 - mmoFarmBottomHUDHeight
)

type mmoFarmHUDLabel struct {
	area box
	text string
	size float64
}

// Farm-only presentation. The entire permanent shortcut row is inside the
// existing opaque header; its hit boxes remain at the same logical coordinates.
func mmoFarmHUDLabels(town bool) []mmoFarmHUDLabel {
	labels := []mmoFarmHUDLabel{
		{box{770, 19, 246, 25}, "F1 / R3 · Trợ giúp", 18},
		{box{660, 60, 110, 24}, "B · Xây dựng", 18},
		{box{778, 60, 130, 24}, "F3 · Nhật ký", 18},
		{box{916, 60, 170, 24}, "F4 · Bản đồ/JPEG", 18},
	}
	if town {
		labels = append(labels, mmoFarmHUDLabel{box{1094, 60, 166, 24}, "F6 · Vào phố (cổng)", 18})
	}
	return labels
}

var mmoFarmHUDTitle = box{30, 12, 470, 36}
var mmoFarmHUDMetadata = box{32, 50, 610, 30}

// Contextual E/F controls are shown only at their original eligible location.
// The small backing is a label, not a new input button.
func mmoFarmContextLabels(indoor bool, fish string) []mmoFarmHUDLabel {
	var labels []mmoFarmHUDLabel
	if indoor {
		labels = append(labels, mmoFarmHUDLabel{box{816, 570, 214, 30}, "E: vào nhà", 18})
	}
	if fish != "" {
		labels = append(labels, mmoFarmHUDLabel{box{1046, 570, 214, 30}, fish, 18})
	}
	return labels
}

func (g *mmoShell) drawMMOFarmHeader(dst *e.Image, metadata string, town bool) {
	g.drawMMOFarmHoverAndWater(dst)
	fill(dst, 0, 0, 1280, mmoFarmHUDHeight, dark)
	b := mmoFarmHUDTitle
	g.ui.fitLabel(dst, float64(b.x), float64(b.y), float64(b.w), "Cozy Farm ONLINE · Nông trại", 28, white)
	if g.preview != nil {
		g.preview.drawRiverXP(dst, mmoFarmXPBox)
	}
	b = mmoFarmHUDMetadata
	g.ui.fitLabel(dst, float64(b.x), float64(b.y), float64(b.w), metadata, 21, mint)
	for _, label := range mmoFarmHUDLabels(town) {
		b := label.area
		g.ui.fitLabel(dst, float64(b.x), float64(b.y), float64(b.w), label.text, label.size, mint)
	}
}

func (g *mmoShell) drawMMOFarmContextHints(dst *e.Image, indoor bool, fish string) {
	for _, label := range mmoFarmContextLabels(indoor, fish) {
		b := label.area
		fill(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), dark)
		g.ui.fitLabel(dst, float64(b.x+7), float64(b.y+4), float64(b.w-14), label.text, label.size, mint)
	}
}
