package rivercontent

import (
	"fmt"
	"image"
)

type YardWater struct {
	Anchor   [2]int          `json:"anchor"`
	Sequence []YardWaterBeat `json:"sequence"`
}
type YardWaterBeat struct {
	Clip    string `json:"clip"`
	Repeats int    `json:"repeats"`
}

// A look's default sheet is the legacy source. An alternate clip must provide
// both its own path and exact dimensions, as validated by the content loader.
func (l YardLook) ClipSource(clip YardClip) (string, [2]int) {
	if clip.Asset != "" && clip.Sheet != nil {
		return clip.Asset, *clip.Sheet
	}
	return l.Asset, l.Sheet
}
func (a YardAnimal) Visibility() (int, int) {
	if a.VisibleMinutes != nil {
		return a.VisibleMinutes[0], a.VisibleMinutes[1]
	}
	return 6 * 60, 19 * 60
}

// These are the current Riverside fishing interaction's real map cells.
// Keep this content-only guard paired with the independent domain witness
// against FishingSpots() so a future change cannot silently contradict it.
func overlapsTownFishing(rect image.Rectangle, t *TownSpec) bool {
	if t.ID != "town.riverside" {
		return false
	}
	for _, p := range [][2]int{{32, 119}, {31, 119}} {
		if rect.Overlaps(image.Rect(p[1]*16, p[0]*16, (p[1]+1)*16, (p[0]+1)*16)) {
			return true
		}
	}
	return false
}
func validateWaterAnimal(a *YardAnimal, l *YardLook, t *TownSpec) error {
	bad := func(s string) error { return fmt.Errorf("%s: water-static %s", a.ID, s) }
	if !l.Optional || a.Water == nil || a.Land != nil || len(a.Stops) != 0 || a.Travel != 0 || a.Yard != [4]int{} || l.Night != "" || l.Stride != "" || l.North != "" || l.South != "" || l.NorthIdle != "" || l.SouthIdle != "" {
		return bad("requires optional stationary look and no land route/stride/night")
	}
	w := a.Water
	if !townIn(w.Anchor, t.Rows, t.Cols) || len(w.Sequence) < 1 || len(w.Sequence) > 12 || w.Sequence[0].Clip != "idle" {
		return bad("invalid anchor or sequence")
	}
	rect := waterActorRect(w, l)
	// An opaque water sprite needs clearance on all sides. This queries
	// authored wet cells; actual water palette/edge still needs native review.
	wet := rect.Inset(-8)
	if !wet.In(image.Rect(0, 0, t.Cols*16, t.Rows*16)) {
		return bad("sprite or water margin leaves map")
	}
	for row := wet.Min.Y / 16; row <= (wet.Max.Y-1)/16; row++ {
		for col := wet.Min.X / 16; col <= (wet.Max.X-1)/16; col++ {
			if _, ok := t.WaterMask(row, col); !ok {
				return bad("sprite or water margin touches dry land")
			}
		}
	}
	for _, solid := range t.contact {
		if rect.Overlaps(solid) {
			return bad("covers scenery contact")
		}
	}
	if overlapsTownFishing(rect, t) {
		return bad("covers fishing stance/target")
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
	for _, b := range w.Sequence {
		c, ok := l.Clips[b.Clip]
		if !ok || b.Repeats < 1 || b.Repeats > 8 {
			return bad("invalid clip or repeat count")
		}
		total += b.Repeats * c.Count * c.Ticks
	}
	if total <= 0 || total > 3600 {
		return bad("sequence exceeds one real minute")
	}
	return nil
}

// The full opaque envelope is also used to reject overlapping actors in the
// same water body, independent of their visual clips or schedule.
func waterActorRect(w *YardWater, l *YardLook) image.Rectangle {
	x, y := w.Anchor[1]*16+8, w.Anchor[0]*16+8
	return image.Rect(x-l.Pivot[0], y-l.Pivot[1], x-l.Pivot[0]+l.Size, y-l.Pivot[1]+l.Size)
}
