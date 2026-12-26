package actors

import (
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
)

// idleFaceBounds is the common alpha extent of every south-facing idle frame,
// expressed in native cell coordinates. One union for the entire clip prevents
// a character shifting inside a portrait as clothing and hair animate.
func idleFaceBounds(page *image.NRGBA, count int) image.Rectangle {
	if page == nil || count <= 0 || page.Bounds().Dx() < count*64 || page.Bounds().Dy() < 64 {
		return image.Rectangle{}
	}
	bounds := image.Rectangle{}
	for i := 0; i < count; i++ {
		any := false
		for y := 0; y < 64; y++ {
			for x := 0; x < 64; x++ {
				if page.NRGBAAt(i*64+x, y).A != 0 {
					any = true
					bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		if !any {
			return image.Rectangle{}
		}
	}
	return bounds
}

// IdleUIFrame exposes only an existing baked idle sprite. Borrowed subimage;
// caller must not deallocate it. No new texture or asset I/O occurs in Draw.
func (a *TownCast) IdleUIFrame(look string, tick int) *e.Image {
	if a == nil {
		return nil
	}
	cl, ok := a.cur[look]["idle"]
	if !ok || len(cl.idleUI) == 0 {
		return nil
	}
	return cl.idleUI[max(0, tick)/36%len(cl.idleUI)]
}
