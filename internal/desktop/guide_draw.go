package desktop

import (
	"cozyfarm.local/golang/internal/guide"
	"github.com/hajimehoshi/ebiten/v2"
)

type readerPalette struct{ paper, ink, card, picked, white, secondary rgb }

func (g *Game) readerColors() readerPalette {
	if g.highContrast {
		return readerPalette{rgb{255, 255, 255, 255}, rgb{12, 12, 12, 255}, rgb{255, 255, 255, 255}, rgb{12, 12, 12, 255}, rgb{255, 255, 255, 255}, rgb{40, 40, 40, 255}}
	}
	return readerPalette{cream, deep, mint, deep, white, ink}
}
func (g *Game) refButton(s *ebiten.Image, id int, label string, active bool) {
	t := g.readerColors()
	b := g.refBox(id)
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	paper, ink := t.card, t.ink
	if active {
		paper, ink = t.picked, t.white
	}
	fill(s, x, y, w, h, paper)
	border(s, x, y, w, h, 2, t.ink)
	if active {
		fill(s, x+5, y+5, 3, h-10, ink)
	}
	g.fitLabel(s, x+12, y+(h-17)/2, w-22, label, 15, ink)
}
func (g *Game) referenceDraw(s *ebiten.Image) {
	v := &g.reader
	r := g.refFrame()
	x, y, w, h := float64(r.x), float64(r.y), float64(r.w), float64(r.h)
	t := g.readerColors()
	fill(s, 0, 0, float64(g.w), float64(g.h), rgb{24, 36, 26, 205})
	fill(s, x, y, w, h, t.paper)
	border(s, x, y, w, h, 3, t.ink)
	title, sub := g.tr("Field guide", "Hướng dẫn nông trại"), g.tr("Choose a reference below. Reading won't advance the farm.", "Chọn hướng dẫn bên dưới. Đọc không làm thời gian trôi.")
	if v.mode == viReference {
		title, sub = "Hướng dẫn tiếng Việt", "Ba mục đọc theo tình trạng nông trại hiện tại."
	}
	if v.mode == controlsReference {
		title, sub = g.tr("Controls", "Phím điều khiển"), g.tr("Reference only. Rows describe actions but don't trigger them.", "Chỉ tra cứu. Bảng giải thích thao tác, không thực hiện thao tác.")
	}
	g.fitLabel(s, x+25, y+15, w-317, title, 26, t.ink)
	g.fitLabel(s, x+26, y+57, w-51, sub, 16, t.secondary)
	close := g.tr("Close", "Đóng")
	if v.mode == viReference {
		close = "Đóng"
	}
	g.refButton(s, refClose, close, false)
	switch v.mode {
	case fieldReference:
		g.drawFieldReference(s, r, t)
	case viReference:
		g.drawVIReference(s, r, t)
	case controlsReference:
		g.drawControlsReference(s, r, t)
	}
	v.painted = true
}
func (g *Game) drawFieldReference(s *ebiten.Image, r box, t readerPalette) {
	x, y, w := float64(r.x), float64(r.y), float64(r.w)
	lines := []string{g.tr("Walk: WASD or arrows; hold Shift to sprint.", "Đi: WASD hoặc mũi tên; giữ Shift để chạy."),
		g.tr("Act: E or click when nearby. With a controller, use A.", "Tương tác gần: E hoặc nhấp chuột; tay cầm bấm A."),
		g.tr("Open the atlas with M/X or the inventory with I/Y.", "M/X mở bản đồ; I/Y mở túi đồ."),
		g.tr("Read first, then return to your farm or the Pause menu.", "Đọc rồi trở về nông trại hoặc menu tạm dừng.")}
	for i, line := range lines {
		g.fitLabel(s, x+26, y+119+float64(i)*35, w-52, line, 18, t.ink)
	}
	g.refButton(s, refGuide, "Hướng dẫn tiếng Việt", g.reader.focus == 0)
	g.refButton(s, refControls, g.tr("Controls", "Phím điều khiển"), g.reader.focus == 1)
	g.fitLabel(s, x+26, y+471, w-52, g.tr("Arrows / D-pad: choose · Enter / A: open · Esc / B: back", "Mũi tên / D-pad: chọn · Enter / A: mở · Esc / B: quay lại"), 14, t.secondary)
}
func (g *Game) refPager(s *ebiten.Image, r box, page, pages int, vi bool, t readerPalette) {
	x, y, w := float64(r.x), float64(r.y), float64(r.w)
	label := readerPageLabel(page, pages, vi)
	if pages > 1 {
		g.fitLabel(s, x+w-322, y+420, 91, label, 14, t.secondary)
		a, b := "Previous", "Next"
		if vi {
			a, b = "Trang trước", "Trang sau"
		}
		if page > 0 {
			g.refButton(s, refPrevious, a, false)
		}
		if page < pages-1 {
			g.refButton(s, refMore, b, false)
		}
	}
	if g.reader.nested {
		back := g.tr("Back to guide", "Về hướng dẫn")
		if vi {
			back = "Về hướng dẫn"
		}
		g.refButton(s, refBack, back, false)
	}
}
func (g *Game) drawVIReference(s *ebiten.Image, r box, t readerPalette) {
	x, y, w := float64(r.x), float64(r.y), float64(r.w)
	v := &g.reader
	size := g.refFont()
	zoom := "Tab/RB: Chữ lớn"
	if v.large {
		zoom = "Tab/RB: Chữ thường"
	}
	g.refButton(s, refScale, zoom, v.large)
	for i, name := range guide.ChapterNames {
		g.refButton(s, refTab+i, name, i == v.chapter)
	}
	layout := g.refLines()
	start, end, pages := guide.Span(len(layout.Rows), guide.RowsPerPage, v.chunk)
	v.chunk = start / guide.RowsPerPage
	for i := start; i < end; i++ {
		line := layout.Rows[i]
		g.label(s, x+35, y+157+float64(i-start)*37, line, size, t.ink)
	}
	g.refPager(s, r, v.chunk, pages, true, t)
	if layout.Clipped {
		g.fitLabel(s, x+26, y+394, w-52, "Bố cục không đủ chỗ. Hãy đổi cỡ chữ hoặc làm rộng cửa sổ.", 14, t.secondary)
	}
	g.fitLabel(s, x+25, y+461, w-50, "Lên/xuống, PgUp/PgDn hoặc cuộn trong khung: lật trang. Home/End: đầu/cuối.", 14, t.secondary)
	g.fitLabel(s, x+25, y+487, w-50, "Trái/phải hoặc chọn thẻ: đổi mục. V, Esc hoặc B: đóng.", 14, t.ink)
}
func (g *Game) drawControlsReference(s *ebiten.Image, r box, t readerPalette) {
	x, y, w := float64(r.x), float64(r.y), float64(r.w)
	v := &g.reader
	lang := 0
	if g.vi {
		lang = 1
	}
	label := g.tr("Now: keyboard / mouse", "Đang dùng: phím / chuột")
	if g.activePad {
		label = g.tr("Now: controller", "Đang dùng: tay cầm")
	}
	fill(s, x+w-302, y+18, 191, 27, t.picked)
	g.fitLabel(s, x+w-294, y+21, 175, label, 14, t.white)
	for i, name := range guide.ControlNames {
		g.refButton(s, refTab+i, name[lang], i == v.category)
	}
	rows := guide.Rows(guide.Category(v.category))
	start, end, pages := guide.Span(len(rows), 7, v.controlChunk)
	v.controlChunk = start / 7
	heads := [...]string{g.tr("Action", "Thao tác"), g.tr("Keys / mouse", "Phím / chuột"), g.tr("Controller", "Tay cầm"), g.tr("Scope", "Ghi chú")}
	col := float64(r.w - 53)
	cuts := [...]float64{0, .248, .465, .695, 1}
	for i, title := range heads {
		on := i == 1 && !g.activePad || i == 2 && g.activePad
		fg := t.ink
		if on {
			fill(s, x+26+col*cuts[i], y+143, col*(cuts[i+1]-cuts[i])-3, 22, t.picked)
			fg = t.white
		}
		g.fitLabel(s, x+32+col*cuts[i], y+144, col*(cuts[i+1]-cuts[i])-16, title, 15, fg)
	}
	for j := start; j < end; j++ {
		r0 := rows[j]
		keys, pad := guide.Bindings(r0, g.vi)
		cells := [...]string{r0.En, keys, pad, r0.Scope}
		if g.vi {
			cells[0], cells[3] = r0.VI, r0.ScopeVI
		}
		yy := y + 174 + 34*float64(j-start)
		fill(s, x+26, yy, col, 29, t.card)
		border(s, x+26, yy, col, 29, 1, t.ink)
		for i, label := range cells {
			sz := 14.
			if i == 3 {
				sz = 13
			}
			g.fitLabel(s, x+32+col*cuts[i], yy+5, col*(cuts[i+1]-cuts[i])-13, label, sz, t.ink)
		}
	}
	g.refPager(s, r, v.controlChunk, pages, g.vi, t)
	g.fitLabel(s, x+25, y+461, w-50, g.tr("Arrows / Tab / LB or RB: category · Up/down: page · F/Esc/B: exit", "Mũi tên / Tab / LB hoặc RB: đổi mục · Lên/xuống: đổi trang · F/Esc/B: thoát"), 14, t.ink)
	g.fitLabel(s, x+25, y+487, w-50, g.tr("From the farm or town: F or RB+B reopens this reference.", "Đang chơi: nhấn F hoặc RB+B để mở lại bảng."), 14, t.secondary)
}
