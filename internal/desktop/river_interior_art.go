package desktop

import (
	"fmt"
	"image"
	"os"
	"sort"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/localart"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Source crop keys are exact audited frame records. Art is loaded once from
// the authorized local pack, never serialized or downloaded/committed.
type interiorArtSet map[rc.InteriorArt]*e.Image

func interiorAlphaBounds(im image.Image, rect image.Rectangle) (image.Rectangle, bool) {
	if im == nil || rect.Empty() || !rect.In(im.Bounds()) {
		return image.Rectangle{}, false
	}
	b := image.Rectangle{}
	have := false
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			_, _, _, a := im.At(x, y).RGBA()
			if a == 0 {
				continue
			}
			pixel := image.Rect(x, y, x+1, y+1)
			if have {
				b = b.Union(pixel)
			} else {
				b = pixel
				have = true
			}
		}
	}
	return b.Sub(rect.Min), have
}

// CPU-only source audit shared by startup and the native asset test. No
// GPU allocation occurs unless every reference validates.
func prepareInteriorArt(root *os.Root, room *rc.InteriorRoom) (map[rc.InteriorArt]image.Image, error) {
	if room == nil {
		return nil, nil
	}
	atlas := map[string]image.Image{}
	out := map[rc.InteriorArt]image.Image{}
	load := func(a rc.InteriorArt) (image.Rectangle, error) {
		im := atlas[a.Asset]
		if im == nil {
			im = localart.ReadPNG(root, a.Asset, a.Atlas[0], a.Atlas[1])
			if im == nil {
				return image.Rectangle{}, fmt.Errorf("thiếu hoặc sai kích thước asset nội thất: %s", a.Asset)
			}
			atlas[a.Asset] = im
		}
		if im.Bounds() != image.Rect(0, 0, a.Atlas[0], a.Atlas[1]) {
			return image.Rectangle{}, fmt.Errorf("kích thước atlas nội thất thay đổi: %s", a.Asset)
		}
		bounds, ok := interiorAlphaBounds(im, a.Rect())
		if !ok {
			return image.Rectangle{}, fmt.Errorf("crop nội thất rỗng: %s %v", a.Asset, a.Source)
		}
		if out[a] == nil {
			frame := image.NewRGBA(image.Rect(0, 0, a.Source[2], a.Source[3]))
			for y := 0; y < a.Source[3]; y++ {
				for x := 0; x < a.Source[2]; x++ {
					frame.Set(x, y, im.At(a.Source[0]+x, a.Source[1]+y))
				}
			}
			out[a] = frame
		}
		return bounds, nil
	}
	if _, err := load(room.Floor); err != nil {
		return nil, err
	}
	// Continuous floor must be opaque across the entire verified 2×2 patch.
	floor := out[room.Floor]
	for y := 0; y < floor.Bounds().Dy(); y++ {
		for x := 0; x < floor.Bounds().Dx(); x++ {
			_, _, _, a := floor.At(x, y).RGBA()
			if a != 65535 {
				return nil, fmt.Errorf("ô sàn nội thất không kín tại %d,%d", x, y)
			}
		}
	}
	for _, wall := range room.Walls {
		if _, err := load(wall.Art); err != nil {
			return nil, err
		}
	}
	for _, d := range room.Decor {
		alpha, err := load(d.Art)
		if err != nil {
			return nil, err
		}
		foot := rc.InteriorRect(d.Foot).Add(image.Pt(d.Art.Pivot[0], d.Art.Pivot[1]))
		if !foot.Overlaps(alpha) {
			return nil, fmt.Errorf("collision nội thất không chạm art: %s", d.ID)
		}
		if _, ok := interiorAlphaBounds(out[d.Art], foot); !ok {
			return nil, fmt.Errorf("collision nội thất không chạm pixel art: %s", d.ID)
		}
	}
	return out, nil
}
func (g *riverGame) loadInteriorArt(root *os.Root) error {
	room := r.ActiveInteriorRoom()
	if room == nil {
		return nil
	}
	source, err := prepareInteriorArt(root, room)
	if err != nil {
		return err
	}
	out := interiorArtSet{}
	for a, im := range source {
		out[a] = e.NewImageFromImage(im)
	}
	g.interiorArt = out
	g.interiorArtReady = true
	return nil
}
func interiorScreenPoint(x, y int) (float64, float64) {
	return float64(interiorScreenX + x*interiorZoom), float64(interiorScreenY + y*interiorZoom)
}
func interiorDrawImage(dst, im *e.Image, x, y int, scale float64, alpha float32) {
	if im == nil {
		return
	}
	op := e.DrawImageOptions{Filter: e.FilterNearest}
	op.GeoM.Scale(scale, scale)
	op.GeoM.Translate(float64(x), float64(y))
	op.ColorScale.ScaleAlpha(alpha)
	dst.DrawImage(im, &op)
}
func (g *riverGame) drawInteriorArt(dst *e.Image, a rc.InteriorArt, x, y int, alpha float32) {
	sx, sy := interiorScreenPoint(x-a.Pivot[0], y-a.Pivot[1])
	interiorDrawImage(dst, g.interiorArt[a], int(sx), int(sy), interiorZoom, alpha)
}

// The label stays below the actual exit marker. Opaque contrasting ink
// keeps it legible over every repeated floor tile at either viewport.
func interiorExitLabelBox(doorX, doorY float64) box {
	return box{int(doorX) - 43, int(doorY) + 42, 86, 24}
}

func (g *riverGame) drawInteriorFrame(dst *e.Image) {
	scene := g.renderState()
	room := r.ActiveInteriorRoom()
	u, p := g.ui, &g.interiorUI
	fill(dst, 0, 0, 1280, 720, rgb{28, 48, 43, 255})
	bevel(dst, 42, 100, 632, 560, farmCream)
	bevel(dst, 680, 100, 558, 560, farmCream)
	u.label(dst, 70, 28, "Nhà của bạn", 34, cream)
	clock := fmt.Sprintf("Ngày %d · %02d:%02d", scene.Minutes/r.Day+1, (scene.Minutes%r.Day)/60, scene.Minutes%60)
	if g.riverRealClockActive() {
		clock = g.riverRealtimeClockText()
	}
	u.fitLabel(dst, 74, 76, 550, clock, 18, cream)
	u.label(dst, 910, 28, fmt.Sprintf("Xu %d", scene.Coins), 28, cream)
	g.drawRiverXP(dst, riverInteriorXPBox)
	if g.notice > 0 && g.msg != "" {
		u.fitLabel(dst, 700, 76, 520, g.msg, 16, cream)
	}
	if room == nil || !g.interiorArtReady {
		u.fitLabel(dst, 76, 180, 1120, "Thiếu art nội thất đã kiểm chứng. Hãy mở lại với gói asset phù hợp.", 22, farmCream)
		if g.help {
			g.drawRiverInteriorHelp(dst)
		}
		g.drawRiverSaveNotice(dst)
		return
	}
	for y := 0; y < room.Size[1]; y += room.Floor.Source[3] {
		for x := 0; x < room.Size[0]; x += room.Floor.Source[2] {
			g.drawInteriorArt(dst, room.Floor, x, y, 1)
		}
	}
	for _, tile := range room.Walls {
		g.drawInteriorArt(dst, tile.Art, tile.At[0], tile.At[1], 1)
	}
	// Every prop and the player use one depth list at their native foot Y.
	type drawEntry struct {
		o      r.InteriorPlacement
		y      float64
		player bool
	}
	draw := []drawEntry{{y: scene.InteriorPosition().Y, player: true}}
	for _, o := range scene.InteriorPlacements() {
		foot, ok := r.InteriorPlacementFoot(o)
		depth := float64(o.Y)
		if ok {
			depth = float64(foot.Max.Y)
		}
		draw = append(draw, drawEntry{o: o, y: depth})
	}
	sort.SliceStable(draw, func(i, j int) bool {
		if draw[i].y != draw[j].y {
			return draw[i].y < draw[j].y
		}
		if draw[i].player != draw[j].player {
			return !draw[i].player
		}
		return draw[i].o.ID < draw[j].o.ID
	})
	for _, v := range draw {
		if v.player {
			at := scene.InteriorPosition()
			x := float64(interiorScreenX) + at.X*interiorZoom
			y := float64(interiorScreenY) + at.Y*interiorZoom
			g.actors.DrawPlayer(dst, x, y, interiorZoom, g.townFacing(), g.walk && !u.reduced, g.playerTime())
		} else if d, ok := room.Find(v.o.Decor); ok {
			g.drawInteriorArt(dst, d.Art, v.o.X, v.o.Y, 1)
		}
	}
	if p.build {
		// Native 4px grid and fixed snapped candidate preview; no simulation
		// or ticket mutation from Draw, only the previously cached verdict.
		for x := 0; x <= room.Size[0]; x += 16 {
			sx, sy := interiorScreenPoint(x, 0)
			stroke(dst, sx, sy, sx, sy+float64(room.Size[1]*interiorZoom), 1, rgb{57, 88, 72, 95})
		}
		for y := 0; y <= room.Size[1]; y += 16 {
			sx, sy := interiorScreenPoint(0, y)
			stroke(dst, sx, sy, sx+float64(room.Size[0]*interiorZoom), sy, 1, rgb{57, 88, 72, 95})
		}
		req := g.interiorPlacementRequest()
		var d rc.InteriorDecor
		if req.Operation == r.InteriorMove {
			for _, o := range scene.InteriorPlacements() {
				if o.ID == req.PlacementID {
					d, _ = room.Find(o.Decor)
					break
				}
			}
		} else {
			d, _ = room.Find(req.Decor)
		}
		if d.ID != "" {
			g.drawInteriorArt(dst, d.Art, req.X, req.Y, .55)
			f := rc.InteriorRect(d.Foot).Add(image.Pt(req.X, req.Y))
			x, y := interiorScreenPoint(f.Min.X, f.Min.Y)
			ink := rgb{205, 84, 75, 255}
			if p.previewOK {
				ink = mint
			}
			border(dst, x, y, float64(f.Dx()*interiorZoom), float64(f.Dy()*interiorZoom), 2, ink)
		}
		x, y := interiorScreenPoint(p.cursor[0], p.cursor[1])
		border(dst, x-3, y-3, 7, 7, 2, paper)
	}
	if g.riverCollisionVisible() {
		scene.InteriorCollisionRects(func(f image.Rectangle) bool {
			x, y := interiorScreenPoint(f.Min.X, f.Min.Y)
			border(dst, x, y, float64(f.Dx()*interiorZoom), float64(f.Dy()*interiorZoom), 2, rgb{76, 211, 232, 255})
			return true
		})
		pts := r.PlayerContactPoints(scene.InteriorPosition())
		x, y := float64(interiorScreenX)+pts[0].X*interiorZoom, float64(interiorScreenY)+pts[0].Y*interiorZoom
		border(dst, x, y, (pts[2].X-pts[0].X)*interiorZoom, (pts[2].Y-pts[0].Y)*interiorZoom, 2, paper)
	}
	doorX, doorY := interiorScreenPoint(room.Door[0], room.Door[1])
	border(dst, doorX-15, doorY-7, 30, 14, 2, mint)
	exitLabel := interiorExitLabelBox(doorX, doorY)
	fill(dst, float64(exitLabel.x), float64(exitLabel.y), float64(exitLabel.w), float64(exitLabel.h), bark)
	u.center(dst, doorX, doorY+44, "Cửa ra", 16, cream)
	button := func(id int, label string, focus bool) {
		b := interiorActionBoxes[id]
		bg := invLight
		ink := bark
		if focus {
			bg = farmGreen
			ink = cream
		}
		x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
		fill(dst, x, y, w, h, bg)
		border(dst, x, y, w, h, 2, farmLine)
		u.center(dst, x+w/2, y+float64(max(0, (b.h-20)/2)), label, 17, ink)
	}
	if p.build {
		u.label(dst, 700, 120, "Kho & đặt mua nội thất", 24, bark)
		u.fitLabel(dst, 700, 151, 518, "Đồ trong kho chỉ được dùng khi đặt hoặc thu hồi.", 17, farmMuted)
		for i, d := range room.Decor {
			b := interiorItemBox(i)
			x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
			bg := invLight
			if i == p.selected {
				bg = mint
			}
			fill(dst, x, y, w, h, bg)
			border(dst, x, y, w, h, 2, farmLine)
			if im := g.interiorArt[d.Art]; im != nil {
				interiorDrawImage(dst, im, int(x+4), int(y+(h-float64(im.Bounds().Dy()))/2), 1, 1)
			}
			u.fitLabel(dst, x+58, y+4, w-66, d.Name, 18, bark)
			u.fitLabel(dst, x+58, y+27, w-66, fmt.Sprintf("%d xu · kho %d", scene.CoinScale(d.Price), scene.InteriorStock(d.ID)), 15, farmMuted)
		}
		u.fitLabel(dst, 700, 416, 518, p.previewReason, 16, func() rgb {
			if p.previewOK {
				return farmGreen
			}
			return clay
		}())
		button(interiorBuyButton, g.riverHint("Mua 1 · P", "Mua 1 · A"), p.focus == interiorBuyButton)
		button(interiorPlaceButton, g.riverHint("Xem trước đặt · Space", "Xem trước đặt · A"), p.focus == interiorPlaceButton)
		button(interiorMoveButton, g.riverHint("Di chuyển · M", "Di chuyển · A"), p.focus == interiorMoveButton)
		button(interiorReclaimButton, g.riverHint("Thu hồi · R", "Thu hồi · A"), p.focus == interiorReclaimButton)
		button(interiorBackButton, g.riverHint("Quay lại · B/Esc", "Quay lại · Y/B"), p.focus == interiorBackButton)
		u.fitLabel(dst, 700, 628, 518, g.riverHint("Z/X chọn đồ · WASD lưới", "LB/RB đồ · D-pad chọn nút · cần trái lưới"), 16, farmMuted)
	} else {
		u.label(dst, 700, 120, "Góc nhà của bạn", 28, bark)
		u.fitLabel(dst, 700, 184, 510, "Trang trí theo sở thích, không ảnh hưởng tiến độ trồng trọt.", 18, farmMuted)
		u.fitLabel(dst, 700, 218, 510, "Đến cửa phía dưới rồi tương tác để trở về nông trại.", 18, farmMuted)
		u.fitLabel(dst, 700, 252, 510, "Mở chế độ xây để mua, đặt, di chuyển hoặc thu hồi đồ.", 18, farmMuted)
		button(interiorExitButton, g.riverHint("Ra ngoài · E", "Ra ngoài · X"), false)
		button(interiorBuildButton, g.riverHint("Trang trí · B", "Trang trí · Y"), false)
		button(interiorHelpButton, g.riverHint("Trợ giúp · F1", "Trợ giúp · R3"), false)
	}
	button(interiorSaveButton, "Lưu · F5", p.focus == interiorSaveButton && p.build)
	if p.message != "" {
		u.fitLabel(dst, 74, 655, 1150, p.message, 19, cream)
	}
	if p.ticket != nil {
		fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 170})
		bevel(dst, 304, 220, 672, 300, farmCream)
		u.label(dst, 338, 245, "Xem lại giao dịch nội thất", 28, bark)
		u.fitLabel(dst, 338, 300, 600, interiorQuoteSummary(p.ticket.Quote()), 23, bark)
		u.fitLabel(dst, 338, 360, 600, "Chỉ cập nhật kho và xu khi xác nhận.", 18, farmMuted)
		button(interiorCancelQuote, "Quay lại", !p.confirm)
		button(interiorAcceptQuote, "Xác nhận", p.confirm)
	}
	if g.help {
		g.drawRiverInteriorHelp(dst)
	}
	g.drawRiverSaveNotice(dst)
}
