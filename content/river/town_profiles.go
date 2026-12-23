package rivercontent

import (
	"fmt"
	"image"
	"strings"
)

// TownArt is a complete local atlas frame. Its bottom center uses the same
// cell pivot as ordinary town fixtures; drawing offsets never shift physics.
// Solids and SortY are native pixels relative to the fixture's cell center.
type TownArt struct {
	Loop       *TownLoop `json:"loop,omitempty"`
	ID         string    `json:"id"`
	Asset      string    `json:"asset"`
	Source     [4]int    `json:"source"`
	DrawOffset [2]int    `json:"draw_offset"`
	Solids     [][4]int  `json:"solids"`
	SortY      int       `json:"sort_y,omitempty"`
}

func (p TownArt) bounds() image.Rectangle {
	w, h := p.Source[2], p.Source[3]
	x := p.DrawOffset[0] - w/2
	y := p.DrawOffset[1] + 8
	return image.Rect(x, y-h, x+w, y)
}

// SortedGroundY is the horizontal line where an actor passes in front of a
// fixture. It is independent of transparent padding and visual crown height.
func (t *TownSpec) SortedGroundY(f TownFixture) int {
	return f.Cell[0]*16 + 8 + t.localArt[f.Sprite].SortY
}

// CollisionRects visits the immutable exact geometry validated against the
// player's authored sole. F8, walking and route checks share this sequence.
func (t *TownSpec) CollisionRects(yield func(image.Rectangle) bool) {
	for _, q := range t.contact {
		if !yield(q) {
			return
		}
	}
}
func validateLocalArt(t *TownSpec, global map[string]SpriteSpec) error {
	if len(t.Art) > 128 {
		return fmt.Errorf("town.art: at most 128 profiles")
	}
	t.localArt = make(map[string]TownArt, len(t.Art))
	pixels := 0
	for i, p := range t.Art {
		fail := func(msg string) error { return fmt.Errorf("town.art[%d] (%s): %s", i, p.ID, msg) }
		if !validID(p.ID) || !strings.HasPrefix(p.ID, "town.") || len(p.ID) <= 5 {
			return fail("ID must use the town.* namespace")
		}
		if _, ok := global[p.ID]; ok {
			return fail("name conflicts with a global sprite")
		}
		if _, ok := t.localArt[p.ID]; ok {
			return fail("duplicate local profile ID")
		}
		if !validAssetPath(p.Asset) || !strings.HasSuffix(p.Asset, ".png") {
			return fail("expected a portable relative PNG path")
		}
		b := p.Source
		if b[2] < 1 || b[3] < 1 || b[2] > 512 || b[3] > 512 || b[0] < 0 || b[1] < 0 || b[0] > 2048-b[2] || b[1] > 2048-b[3] {
			return fail("source must be a positive crop within 512x512 and the 2048px PNG bounds")
		}
		pixels += b[2] * b[3]
		if pixels > 2<<20 {
			return fail("combined native crop budget exceeded")
		}
		if p.DrawOffset[0] < -128 || p.DrawOffset[0] > 128 || p.DrawOffset[1] < -128 || p.DrawOffset[1] > 128 || p.SortY < -128 || p.SortY > 128 {
			return fail("visual/depth offsets out of range")
		}
		if len(p.Solids) > 16 {
			return fail("at most 16 collision rectangles per profile")
		}
		art := p.bounds()
		for _, s := range p.Solids {
			if s[0] >= s[2] || s[1] >= s[3] || s[0] < art.Min.X || s[1] < art.Min.Y || s[2] > art.Max.X || s[3] > art.Max.Y {
				return fail("solid must be nonempty and entirely within the local sprite")
			}
		}
		t.localArt[p.ID] = p
	}
	return nil
}
