package desktop

import (
	"github.com/hajimehoshi/ebiten/v2"
	"image"
	"image/color"
	"math"
)

func validPhotoFrame(w, h int) bool {
	return w > 0 && h > 0 && w <= 16*1024*1024 && h <= 16*1024*1024 && int64(w)*int64(h) <= 16*1024*1024
}
func fitsPhotoPresentation(b image.Rectangle, geo ebiten.GeoM, lw, lh int) bool {
	if !validPhotoFrame(b.Dx(), b.Dy()) || !validPhotoFrame(lw, lh) {
		return false
	}
	sx, sy := geo.Element(0, 0), geo.Element(1, 1)
	tx, ty := geo.Element(0, 2), geo.Element(1, 2)
	for _, n := range []float64{sx, sy, tx, ty} {
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return false
		}
	}
	w, h := float64(b.Dx()), float64(b.Dy())
	return sx > 0 && math.Abs(sx-sy) < .0001 && geo.Element(1, 0) == 0 && geo.Element(0, 1) == 0 && math.Abs(sx-math.Min(w/float64(lw), h/float64(lh))) < .003 && math.Abs(tx-(w-float64(lw)*sx)/2) < 1.1 && math.Abs(ty-(h-float64(lh)*sy)/2) < 1.1
}

// Ebitengine's FinalScreen is intentionally unreadable. Render precisely its actual
// scale, filtering and letterbox to a transient private surface, but never run this
// path without a single deliberate photo action in normal Play. No window/UI capture.
func (g *Game) finishStudioPresentation(b image.Rectangle, geo ebiten.GeoM) {
	v := &g.photo
	if !v.presented {
		return
	}
	v.presented = false
	if !v.pending || g.menu != studioPanel || !g.studioAllowed() || v.frame == nil || v.width != g.w || v.height != g.h {
		v.pending = false
		return
	}
	if !fitsPhotoPresentation(b, geo, g.w, g.h) {
		g.studioCancel()
		v.receipt = g.tr("Photo not saved: the window changed or is too large.", "Không lưu ảnh: cửa sổ vừa đổi hoặc quá lớn.")
		v.receiptTicks = 225
		return
	}
	p := v.frame
	if b.Dx() != g.w || b.Dy() != g.h {
		final := ebiten.NewImage(b.Dx(), b.Dy())
		defer final.Deallocate()
		final.Fill(color.Black)
		drawPresentedFrame(final, p, geo)
		p = final
	}
	g.studioShot(p)
}

// Mirrors Ebitengine v2.10.7 DefaultDrawFinalScreen's scale/filter rules; writes
// into a private image because FinalScreen itself doesn't expose pixels.
func drawPresentedFrame(dst, src *ebiten.Image, geo ebiten.GeoM) {
	op := &ebiten.DrawImageOptions{GeoM: geo}
	scale := geo.Element(0, 0)
	if ebiten.IsScreenFilterEnabled() && math.Floor(scale) != scale {
		if scale < 1 {
			op.Filter = ebiten.FilterLinear
		} else {
			op.Filter = ebiten.FilterPixelated
		}
	}
	dst.DrawImage(src, op)
}
func (g *Game) DrawFinalScreen(screen ebiten.FinalScreen, offscreen *ebiten.Image, geo ebiten.GeoM) {
	ebiten.DefaultDrawFinalScreen(screen, offscreen, geo)
	if g.photo.presented {
		if !ebiten.IsFocused() || ebiten.IsWindowMinimized() {
			g.studioCancel()
			return
		}
		g.finishStudioPresentation(screen.Bounds(), geo)
	}
}
