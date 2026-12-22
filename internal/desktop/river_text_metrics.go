package desktop

import "github.com/hajimehoshi/ebiten/v2/text/v2"

const maxRiverTextWidths = 512
const maxRiverTextFaces = 128

type riverTextWidthKey struct {
	text string
	size float64
}

// River redraws the same UI strings every frame. Keep exact widths and default
// faces for the active font only. Cap dynamic labels so a changing farm clock
// or wallet never makes the renderer keep growing its cache.
type riverTextMetrics struct {
	source *text.GoTextFaceSource
	widths map[riverTextWidthKey]float64
	faces  map[float64]*text.GoTextFace
}

func (m *riverTextMetrics) forSource(src *text.GoTextFaceSource) {
	if src != m.source {
		clear(m.widths)
		clear(m.faces)
		m.source = src
	}
}

func (m *riverTextMetrics) face(src *text.GoTextFaceSource, size float64) *text.GoTextFace {
	m.forSource(src)
	if face := m.faces[size]; face != nil {
		return face
	}
	face := &text.GoTextFace{Source: src, Size: size}
	if m.faces == nil {
		m.faces = make(map[float64]*text.GoTextFace)
	} else if len(m.faces) >= maxRiverTextFaces {
		clear(m.faces)
	}
	m.faces[size] = face
	return face
}

func (m *riverTextMetrics) width(src *text.GoTextFaceSource, label string, size float64) float64 {
	m.forSource(src)
	key := riverTextWidthKey{text: label, size: size}
	if w, ok := m.widths[key]; ok {
		return w
	}
	w, _ := text.Measure(label, m.face(src, size), 0)
	if m.widths == nil {
		m.widths = make(map[riverTextWidthKey]float64)
	} else if len(m.widths) >= maxRiverTextWidths {
		clear(m.widths)
	}
	m.widths[key] = w
	return w
}

func (g *Game) labelFace(size float64) *text.GoTextFace {
	if g.riverMetrics != nil {
		return g.riverMetrics.face(g.font, size)
	}
	return &text.GoTextFace{Source: g.font, Size: size}
}
