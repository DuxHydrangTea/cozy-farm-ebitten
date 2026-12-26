package rivercontent

import (
	"fmt"
	"image"
)

// Optional stationary land life uses the same bounded clip-beat contract as
// water-static, but remains in the ordinary ground-depth draw order.
type YardLand struct {
	Anchor   [2]int          `json:"anchor"`
	Sequence []YardWaterBeat `json:"sequence"`
}

func landActorRect(a *YardLand, l *YardLook) image.Rectangle {
	p := townPoint(a.Anchor)
	return image.Rect(p.X-l.Pivot[0], p.Y-l.Pivot[1], p.X-l.Pivot[0]+l.Size, p.Y-l.Pivot[1]+l.Size)
}

func landActorFoot(a *YardLand, l *YardLook) image.Rectangle {
	p := townPoint(a.Anchor)
	return image.Rect(p.X-l.Radius, p.Y-2, p.X+l.Radius+1, p.Y+1)
}

func validateLandAnimal(a *YardAnimal, l *YardLook, t *TownSpec) error {
	bad := func(s string) error { return fmt.Errorf("%s: land-static %s", a.ID, s) }
	if !l.Optional || a.Land == nil || a.Water != nil || len(a.Stops) != 0 || a.Travel != 0 || a.Yard != [4]int{} || l.Night != "" || l.Stride != "" || l.North != "" || l.South != "" || l.NorthIdle != "" || l.SouthIdle != "" {
		return bad("requires optional stationary look and no route/stride/night/water")
	}
	d := a.Land
	if !townIn(d.Anchor, t.Rows, t.Cols) || len(d.Sequence) < 1 || len(d.Sequence) > 12 || d.Sequence[0].Clip != "idle" {
		return bad("invalid anchor or sequence")
	}
	rect, foot := landActorRect(d, l), landActorFoot(d, l)
	bounds := image.Rect(0, 0, t.Cols*16, t.Rows*16)
	if !rect.In(bounds) || !foot.In(bounds) {
		return bad("sprite or foot leaves map")
	}
	// A transparent land atlas can overhang the shore; only its physical
	// native foot must be on dry grass. Full alpha separation from adjacent
	// water art is a separate native-art gate, not guessed from a frame box.
	for row := foot.Min.Y / 16; row <= (foot.Max.Y-1)/16; row++ {
		for col := foot.Min.X / 16; col <= (foot.Max.X-1)/16; col++ {
			if _, wet := t.WaterMask(row, col); wet || t.GroundAt(row, col) != "grass" {
				return bad("foot touches water or paved ground")
			}
		}
	}
	for _, solid := range t.contact {
		if rect.Overlaps(solid) || foot.Overlaps(solid) {
			return bad("covers scenery contact")
		}
	}
	if overlapsTownFishing(rect.Inset(-4), t) {
		return bad("near fishing stance/target")
	}
	for _, v := range t.Fixtures {
		if v.Approach != nil && townPoint(*v.Approach).In(rect.Inset(-12)) {
			return bad("near service")
		}
	}
	for _, g := range [][2]int{t.Portal.TownCell, t.Portal.TownArrival} {
		if townPoint(g).In(rect.Inset(-12)) {
			return bad("near portal")
		}
	}
	total := 0
	for _, b := range d.Sequence {
		clip, ok := l.Clips[b.Clip]
		if !ok || b.Repeats < 1 || b.Repeats > 8 {
			return bad("invalid clip or repeat count")
		}
		total += b.Repeats * clip.Count * clip.Ticks
	}
	if total <= 0 || total > 3600 {
		return bad("sequence exceeds one real minute")
	}
	return nil
}
