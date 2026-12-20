package penart

import (
	"image"
	"image/color"
	"math"

	"cozyfarm.local/golang/internal/farm"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

type Art struct {
	parent, frames [RoleCount]*ebiten.Image
	shore          [PondRows][PondColumns]*ebiten.Image
	ripples        [RippleFrames][2][2]*ebiten.Image
	deck           [BridgeColumns]*ebiten.Image
}

func Load(root string) (*Art, Report) {
	a := new(Art)
	r := decode(root, func(role Role, src image.Image) { a.parent[role] = ebiten.NewImageFromImage(src) })
	for role, s := range sprites {
		if p := a.parent[role]; p != nil && !s.src.Empty() {
			a.frames[role] = p.SubImage(s.src).(*ebiten.Image)
		}
	}
	if p := a.parent[Shore]; p != nil {
		for row := 0; row < PondRows; row++ {
			for col := 0; col < PondColumns; col++ {
				q, _ := ShoreCell(col, row)
				a.shore[row][col] = p.SubImage(q.Src).(*ebiten.Image)
			}
		}
	}
	if p := a.parent[Ripple]; p != nil {
		for frame := 0; frame < RippleFrames; frame++ {
			for littleWidth := 0; littleWidth < 2; littleWidth++ {
				for littleHeight := 0; littleHeight < 2; littleHeight++ {
					r := image.Rect(frame*16, 0, (frame+1)*16-8*littleWidth, 16-8*littleHeight)
					a.ripples[frame][littleWidth][littleHeight] = p.SubImage(r).(*ebiten.Image)
				}
			}
		}
	}
	if p := a.parent[Deck]; p != nil {
		for col := 0; col < BridgeColumns; col++ {
			q, _ := BridgeCell(col, 0)
			a.deck[col] = p.SubImage(q.Src).(*ebiten.Image)
		}
	}
	return a, r
}

func (a *Art) Close() {
	if a == nil {
		return
	}
	for _, p := range a.parent {
		if p != nil {
			p.Deallocate()
		}
	}
	*a = Art{}
}

func (a *Art) HasWater(highContrast bool) bool {
	return a != nil && !highContrast && a.parent[Shore] != nil
}

func onScreen(dst *ebiten.Image, x, y, w, h float64) bool {
	b := dst.Bounds()
	return x+w > float64(b.Min.X) && x < float64(b.Max.X) && y+h > float64(b.Min.Y) && y < float64(b.Max.Y)
}

func put(dst, src *ebiten.Image, x, y, z float64) {
	if src == nil {
		return
	}
	b := src.Bounds()
	if !onScreen(dst, x, y, float64(b.Dx())*z, float64(b.Dy())*z) {
		return
	}
	o := ebiten.DrawImageOptions{Filter: ebiten.FilterNearest}
	o.GeoM.Scale(z, z)
	o.GeoM.Translate(x, y)
	dst.DrawImage(src, &o)
}

func (a *Art) DrawHouse(dst *ebiten.Image, kind int, x, y, z float64, highContrast bool) bool {
	role, ok := houseRole(kind)
	if !ok || a == nil || highContrast || dst == nil || a.frames[role] == nil || !validDraw(x, y, z) {
		return false
	}
	r, _ := SpriteBounds(role, x, y, z)
	if role == Hive {
		fill(dst, x-4*z, y-11*z, 2*z, 8*z, fenceDark)
		fill(dst, x+2*z, y-11*z, 2*z, 8*z, fenceDark)
	}
	put(dst, a.frames[role], r.X, r.Y, z)
	return true
}

func (a *Art) DrawTrough(dst *ebiten.Image, kind int, x, y, z float64, highContrast bool) bool {
	if a == nil || dst == nil || highContrast || a.frames[Trough] == nil ||
		(kind != farm.Cow && kind != farm.Sheep) || !validDraw(x, y, z) {
		return false
	}
	r, _ := SpriteBounds(Trough, x, y, z)
	put(dst, a.frames[Trough], r.X, r.Y, z)
	return true
}

func (a *Art) DrawDeck(dst *ebiten.Image, x, y, z float64, highContrast bool) bool {
	if a == nil || dst == nil || highContrast || a.parent[Deck] == nil || !validDraw(x, y, z) {
		return false
	}
	for row := 0; row < BridgeRows; row++ {
		for col := 0; col < BridgeColumns; col++ {
			q, _ := BridgeCell(col, row)
			put(dst, a.deck[col], x+q.X*z, y+q.Y*z, z)
		}
	}
	return true
}

func (a *Art) DrawWater(dst *ebiten.Image, x, y, z, elapsed float64, reduced, highContrast bool) bool {
	if !a.HasWater(highContrast) || dst == nil || !validDraw(x, y, z) {
		return false
	}
	if !onScreen(dst, x-PondWidth*z/2, y+(3-PondHeight/2)*z, PondWidth*z, PondHeight*z) {
		return false
	}
	for row := 0; row < PondRows; row++ {
		for col := 0; col < PondColumns; col++ {
			cell, _ := ShoreCell(col, row)
			src := a.shore[row][col]
			if a.parent[Ripple] != nil {
				if r, ok := RippleCell(col, row, elapsed, reduced); ok {
					src = a.ripples[r.Src.Min.X/16][(16-r.Src.Dx())/8][(16-r.Src.Dy())/8]
				}
			}
			put(dst, src, x+cell.X*z, y+cell.Y*z, z)
		}
	}
	return true
}

var (
	fenceDark      = color.RGBA{111, 76, 56, 255}
	fenceHighlight = color.RGBA{205, 173, 123, 255}
	openYard       = color.RGBA{177, 184, 113, 255}
	lockedYard     = color.RGBA{167, 177, 119, 255}
)

func fill(dst *ebiten.Image, x, y, w, h float64, c color.RGBA) {
	if onScreen(dst, x, y, w, h) {
		vector.FillRect(dst, float32(x), float32(y), float32(w), float32(h), c, false)
	}
}
func rounded(dst *ebiten.Image, x, y, w, h, r float64, c color.RGBA) {
	fill(dst, x+r, y, w-2*r, h, c)
	fill(dst, x, y+r, w, h-2*r, c)
	for _, cx := range [2]float64{x + r, x + w - r} {
		for _, cy := range [2]float64{y + r, y + h - r} {
			vector.FillCircle(dst, float32(cx), float32(cy), float32(r), c, false)
		}
	}
}

// Enclosure paints the source's decorative yard and four fence segments;
// the same 70-pixel front opening remains unpainted, and no segment is
// ever set in the collision map. High contrast uses the older vector path.
func Enclosure(dst *ebiten.Image, kind int, x, y float64, unlocked, highContrast bool) bool {
	return EnclosureOverGrass(dst, kind, x, y, unlocked, highContrast, false)
}
func EnclosureOverGrass(dst *ebiten.Image, kind int, x, y float64, unlocked, highContrast, overGrass bool) bool {
	if dst == nil || kind < farm.Chicken || kind > farm.Sheep || highContrast || !validDraw(x, y, 1) {
		return false
	}
	c := openYard
	if !unlocked {
		c = lockedYard
	}
	if overGrass {
		naturalYard(dst, kind, x, y, unlocked)
	} else {
		rounded(dst, x-85, y-37, 170, 129, 13, c)
	}
	for _, seg := range [4][4]float64{{-81, 9, -81, 79}, {81, 9, 81, 79}, {-81, 79, -35, 79}, {35, 79, 81, 79}} {
		x1, y1, x2, y2 := x+seg[0], y+seg[1], x+seg[2], y+seg[3]
		line := func(offset, width float64, color color.RGBA) {
			vector.StrokeLine(dst, float32(x1), float32(y1+offset), float32(x2), float32(y2+offset), float32(width), color, false)
		}
		line(-13, 4, fenceDark)
		line(-5, 4, fenceDark)
		line(-14, 1, fenceHighlight)
		n := max(1, int(math.Hypot(x2-x1, y2-y1)/29))
		for i := 0; i <= n; i++ {
			t := float64(i) / float64(n)
			px, py := x1+(x2-x1)*t, y1+(y2-y1)*t
			rounded(dst, px-3, py-18, 6, 19, 1, fenceDark)
			fill(dst, px-2, py-17, 2, 16, fenceHighlight)
		}
	}
	return true
}
