package rivercontent

import (
	"fmt"
	"image"
	"strings"
)

// TownLoop advances by game ticks, not wall time, so F4 and gameplay stay in
// lockstep and a paused town freezes. Its pivot never moves a solid or a venue.
type TownLoop struct {
	// OptionalCosmetic is only for noninteractive, nonblocking timed art.
	// Missing art is omitted and quiet/RM holds frame zero, never a fallback.
	OptionalCosmetic bool    `json:"optional_cosmetic,omitempty"`
	VisibleMinutes   *[2]int `json:"visible_minutes,omitempty"`
	Asset            string  `json:"asset"`
	Source           [4]int  `json:"source"`
	Stride           [2]int  `json:"stride"`
	Frames           int     `json:"frames"`
	HoldTicks        int     `json:"hold_ticks"`
	DrawOffset       [2]int  `json:"draw_offset"`
}

func (a TownLoop) Visible(minute int) bool {
	if a.VisibleMinutes == nil {
		return true
	}
	m := minute % 1440
	return m >= a.VisibleMinutes[0] && m < a.VisibleMinutes[1]
}
func (a TownLoop) Frame(i int) [4]int {
	q := a.Source
	q[0] += i * a.Stride[0]
	q[1] += i * a.Stride[1]
	return q
}
func (a TownLoop) Index(tick int) int {
	if a.Frames < 2 || a.HoldTicks < 1 || tick < 0 {
		return 0
	}
	return tick / a.HoldTicks % a.Frames
}

// VisualIndex keeps existing fixture clocks unchanged, including journal
// nature. Only explicitly optional cosmetic animations settle in quiet mode.
func (a TownLoop) VisualIndex(tick int, quiet bool) int {
	if a.OptionalCosmetic && quiet {
		return 0
	}
	return a.Index(tick)
}

func validateTownLoops(t *TownSpec) error {
	total := 0
	mapBox := image.Rect(0, 0, t.Cols*16, t.Rows*16)
	for _, p := range t.Art {
		a := p.Loop
		if a == nil {
			continue
		}
		fail := func(s string) error { return fmt.Errorf("town.art.%s.loop: %s", p.ID, s) }
		q := a.Source
		if a.OptionalCosmetic && (a.VisibleMinutes == nil || len(p.Solids) != 0 || p.Asset != a.Asset || p.Source != a.Source || p.DrawOffset != a.DrawOffset) {
			return fail("optional cosmetic loop must be timed, nonblocking and match its native base crop")
		}
		if v := a.VisibleMinutes; v != nil {
			if v[0] < 0 || v[0] >= v[1] || v[1] > 1440 || len(p.Solids) != 0 {
				return fail("visible_minutes requires a nonblocking decorative window")
			}
			for _, f := range t.Fixtures {
				if f.Sprite == p.ID && (f.Solid != [4]int{} || f.Approach != nil || f.Service != "" && f.Service != "none") {
					return fail("cannot hide a service or a blocker")
				}
			}
		}
		if !validAssetPath(a.Asset) || !strings.HasSuffix(a.Asset, ".png") || a.Frames < 2 || a.Frames > 24 || a.HoldTicks < 1 || a.HoldTicks > 600 ||
			q[0] < 0 || q[0] > 2047 || q[1] < 0 || q[1] > 2047 || q[2] < 1 || q[3] < 1 || q[2] > 512 || q[3] > 512 ||
			a.Stride == [2]int{} || a.Stride[0] < -512 || a.Stride[0] > 512 || a.Stride[1] < -512 || a.Stride[1] > 512 ||
			a.DrawOffset[0] < -128 || a.DrawOffset[0] > 128 || a.DrawOffset[1] < -128 || a.DrawOffset[1] > 128 {
			return fail("invalid native loop path, dimensions, count, stride, pivot or cadence")
		}
		for i := 0; i < a.Frames; i++ {
			b := a.Frame(i)
			if b[0] < 0 || b[1] < 0 || b[0] > 2048-b[2] || b[1] > 2048-b[3] {
				return fail("animation samples outside the atlas budget")
			}
		}
		total += a.Frames * q[2] * q[3]
		if total > 2<<20 {
			return fail("aggregate native loop atlas budget exceeded")
		}
		left, bot := a.DrawOffset[0]-q[2]/2, a.DrawOffset[1]+8
		bounds := image.Rect(left, bot-q[3], left+q[2], bot)
		for _, s := range p.Solids {
			if !image.Rect(s[0], s[1], s[2], s[3]).In(bounds) {
				return fail("loop frame does not cover authored physical base")
			}
		}
		for _, f := range t.Fixtures {
			if f.Sprite == p.ID && !bounds.Add(townPoint(f.Cell)).In(mapBox) {
				return fail("fixture animation extends past map edge")
			}
		}
	}
	return nil
}
