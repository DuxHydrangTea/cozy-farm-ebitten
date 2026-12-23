package rivercontent

import (
	"fmt"
	"image"
	"strings"
)

// TownFrame is an art-only scoped override. Its source is on the whole PNG;
// its offset moves the visual bottom-center anchor in native pixels, not the
// object's position, interaction cell or collision shape.
type TownFrame struct {
	Sprite     string `json:"sprite"`
	IfAsset    string `json:"if_asset"`
	Source     [4]int `json:"source"`
	DrawOffset [2]int `json:"draw_offset"`
}

// Match the renderer's exact ID + path guard: external art with the same
// stable sprite ID but a different filename keeps its own authored frame.
func validateTownFrames(frames []TownFrame, sprites map[string]SpriteSpec) (map[string]image.Rectangle, error) {
	if len(frames) > 64 {
		return nil, fmt.Errorf("town.frames: at most 64 town-specific frame registrations")
	}
	seen := make(map[string]bool, len(frames))
	active := make(map[string]image.Rectangle, len(frames))
	for i, v := range frames {
		s, ok := sprites[v.Sprite]
		if !ok || !validID(v.Sprite) || seen[v.Sprite] {
			return nil, fmt.Errorf("town.frames[%d].sprite: unknown or duplicate registered ID %q", i, v.Sprite)
		}
		seen[v.Sprite] = true
		if !validAssetPath(v.IfAsset) || !strings.HasSuffix(v.IfAsset, ".png") {
			return nil, fmt.Errorf("town.frames[%d].if_asset: expected portable relative PNG path", i)
		}
		b := v.Source
		if b[0] < 0 || b[0] >= 2048 || b[1] < 0 || b[1] >= 2048 || b[2] < 1 || b[2] > 2048-b[0] || b[3] < 1 || b[3] > 2048-b[1] {
			return nil, fmt.Errorf("town.frames[%d].source: expected nonempty crop inside 2048px PNG budget", i)
		}
		x, y := v.DrawOffset[0], v.DrawOffset[1]
		if x < -16 || x > 16 || y < -16 || y > 16 {
			return nil, fmt.Errorf("town.frames[%d].draw_offset: must be within one native tile", i)
		}
		if v.IfAsset == s.Path {
			l := x - b[2]/2
			bt := 8 + y
			active[v.Sprite] = image.Rect(l, bt-b[3], l+b[2], bt)
		}
	}
	return active, nil
}
