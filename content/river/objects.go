package rivercontent

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// All rectangles in GroundSpec use [left,top,right,bottom), relative to the
// object's bottom-center cell anchor, in native simulation pixels. Sprite
// source rectangles are [atlasX,atlasY,width,height] instead.
type GroundSpec struct {
	Kind     string   `json:"kind"`
	Boxes    [][4]int `json:"boxes,omitempty"`
	GapCells int      `json:"gap_cells,omitempty"`
}
type SpriteSpec struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	Source [4]int `json:"source"`
}
type ObjectSpec struct {
	ID          string   `json:"id"`
	Slot        int      `json:"slot"`
	Name        string   `json:"name"`
	Width       int      `json:"width"`
	Depth       int      `json:"depth"`
	Cost        int      `json:"cost"`
	Flags       []string `json:"flags"`
	Sprite      string   `json:"sprite"`
	DrawShift   [2]int   `json:"draw_shift"`
	SortY       int      `json:"sort_y"`
	BuildMinRow int      `json:"build_min_row"`
	Ground      string   `json:"ground"`
}

func (o ObjectSpec) Has(flag string) bool {
	for _, f := range o.Flags {
		if f == flag {
			return true
		}
	}
	return false
}

type FenceSpec struct {
	Sprite string  `json:"sprite"`
	Tiles  [16]int `json:"tiles"` // neighbor mask, bits north/east/south/west
	Post   [4]int  `json:"post"`
	Beam   [2]int  `json:"beam"` // horizontal barrier: top,bottom
}
type GatePose struct {
	Tile      int    `json:"tile"`
	DrawShift [2]int `json:"draw_shift"`
	Box       [4]int `json:"box"`
}
type GateSpec struct {
	Sprite   string   `json:"sprite"`
	North    GatePose `json:"north"`
	East     GatePose `json:"east"`
	South    GatePose `json:"south"`
	West     GatePose `json:"west"`
	Isolated GatePose `json:"isolated"`
}
type ObjectDocument struct {
	Version        int                   `json:"version"`
	Objects        []ObjectSpec          `json:"objects"`
	Sprites        []SpriteSpec          `json:"sprites"`
	GroundProfiles map[string]GroundSpec `json:"ground_profiles"`
	Fence          FenceSpec             `json:"fence"`
	Gate           GateSpec              `json:"gate"`
}

// These serialized SKU numbers are append-only. Slots 0–25 are the legacy
// stock array; slots added afterward require an appropriate save version.
var stableObjectIDs = [...]string{
	"house", "shed", "well", "barn", "coop", "glass", "mill", "windmill", "stall",
	"fence", "gate", "path", "bloom", "bench", "lamp", "oak", "birch", "spruce", "rock", "weed",
	"barrel", "planter", "hay", "scarecrow", "sign", "picnic", "silo", "hive",
}

func objInterval(n, lo, hi int) bool { return n >= lo && n <= hi }
func groundBoxIn(b [4]int, l, t, r, bt int) bool {
	return b[0] >= l && b[1] >= t && b[2] <= r && b[3] <= bt && b[0] < b[2] && b[1] < b[3]
}
func validateObjects(d *ObjectDocument) error {
	if d.Version != 1 {
		return fmt.Errorf("objects.version: unsupported %d", d.Version)
	}
	if len(d.Objects) != len(stableObjectIDs) {
		return fmt.Errorf("objects: expected %d stable object slots; add tree types to the tree document", len(stableObjectIDs))
	}
	if len(d.Sprites) < 1 || len(d.Sprites) > 2048 {
		return fmt.Errorf("sprites: expected 1..2048 entries")
	}
	sprites := make(map[string]SpriteSpec, len(d.Sprites))
	for i, s := range d.Sprites {
		if !validID(s.ID) {
			return fmt.Errorf("sprites[%d].id: invalid %q", i, s.ID)
		}
		if _, ok := sprites[s.ID]; ok {
			return fmt.Errorf("sprites[%d].id: duplicate %s", i, s.ID)
		}
		sprites[s.ID] = s
		if !validAssetPath(s.Path) || !strings.HasSuffix(strings.ToLower(s.Path), ".png") {
			return fmt.Errorf("sprites[%d].path: expected relative PNG", i)
		}
		b := s.Source
		if !objInterval(b[0], 0, 2047) || !objInterval(b[1], 0, 2047) || !objInterval(b[2], 1, 2048-b[0]) || !objInterval(b[3], 1, 2048-b[1]) {
			return fmt.Errorf("sprites[%d].source: invalid crop", i)
		}
	}
	if len(d.GroundProfiles) < 1 || len(d.GroundProfiles) > 2048 {
		return fmt.Errorf("ground_profiles: expected 1..2048 profiles")
	}
	for id, g := range d.GroundProfiles {
		if !validID(id) {
			return fmt.Errorf("ground_profiles.%s: invalid ID", id)
		}
		switch g.Kind {
		case "rects", "pen":
			if len(g.Boxes) < 1 || len(g.Boxes) > 32 {
				return fmt.Errorf("ground_profiles.%s.boxes: expected 1..32 rectangles", id)
			}
		case "tree", "none", "reservation", "gate", "fence":
			if len(g.Boxes) > 0 {
				return fmt.Errorf("ground_profiles.%s.boxes: not used by %s", id, g.Kind)
			}
		default:
			return fmt.Errorf("ground_profiles.%s.kind: unknown generator %q", id, g.Kind)
		}
		if g.Kind == "pen" && (!objInterval(g.GapCells, 1, 15) || g.GapCells%2 == 0) || g.Kind != "pen" && g.GapCells != 0 {
			return fmt.Errorf("ground_profiles.%s.gap_cells: use an odd centered gap for pens only", id)
		}
		for _, b := range g.Boxes {
			if !groundBoxIn(b, -512, -512, 512, 512) {
				return fmt.Errorf("ground_profiles.%s.boxes: empty, reversed or outside allowed bounds", id)
			}
		}
	}
	for i, o := range d.Objects {
		if o.Slot != i || o.ID != stableObjectIDs[i] {
			return fmt.Errorf("objects[%d]: stable slot must be %d (%s)", i, i, stableObjectIDs[i])
		}
		if !utf8.ValidString(o.Name) || strings.TrimSpace(o.Name) == "" || len(o.Name) > 128 || !objInterval(o.Width, 1, 31) || !objInterval(o.Depth, 1, 31) || !objInterval(o.Cost, 0, 1000000) || !objInterval(o.BuildMinRow, 0, 32) || !objInterval(o.SortY, -256, 256) || !objInterval(o.DrawShift[0], -256, 256) || !objInterval(o.DrawShift[1], -256, 256) {
			return fmt.Errorf("objects[%d]: invalid label, size, cost or draw registration", i)
		}
		if _, ok := sprites[o.Sprite]; !ok {
			return fmt.Errorf("objects[%d].sprite: unknown %q", i, o.Sprite)
		}
		g, ok := d.GroundProfiles[o.Ground]
		if !ok {
			return fmt.Errorf("objects[%d].ground: unknown %q", i, o.Ground)
		}
		var flags = map[string]bool{}
		for _, f := range o.Flags {
			switch f {
			case "natural", "decor", "pen", "interactive":
			default:
				return fmt.Errorf("objects[%d].flags: unknown %q", i, f)
			}
			if flags[f] {
				return fmt.Errorf("objects[%d].flags: duplicate %q", i, f)
			}
			flags[f] = true
		}
		if flags["pen"] != (g.Kind == "pen") || flags["pen"] && !flags["interactive"] || flags["natural"] && flags["interactive"] {
			return fmt.Errorf("objects[%d]: conflicting category flags for %s", i, g.Kind)
		}
		if (g.Kind == "gate" || g.Kind == "fence" || g.Kind == "tree") && (o.Width != 1 || o.Depth != 1) {
			return fmt.Errorf("objects[%d]: %s occupies one cell", i, g.Kind)
		}
		if g.Kind == "pen" && (o.Width%2 == 0 || o.Width < g.GapCells+2 || o.Depth < 2) {
			return fmt.Errorf("objects[%d]: centered pen opening does not fit footprint", i)
		}
		// Uniform cell indexing searches only reserved cells plus the offset halo.
		// Never silently accept a box the broad-phase would not be able to find.
		left, top := -(o.Width/2)*16-8, -(o.Depth-1)*16-8
		for _, b := range g.Boxes {
			if !groundBoxIn(b, left, top, left+o.Width*16, top+o.Depth*16) {
				return fmt.Errorf("objects[%d].ground: box %v outside reserved cells", i, b)
			}
		}
	}
	sheet := func(id string) (int, error) {
		s, ok := sprites[id]
		if !ok || s.Source[2]%16 != 0 || s.Source[3]%16 != 0 {
			return 0, fmt.Errorf("rail sprite %q must be a grid of 16px frames", id)
		}
		return (s.Source[2] / 16) * (s.Source[3] / 16), nil
	}
	count, err := sheet(d.Fence.Sprite)
	if err != nil {
		return err
	}
	for i, t := range d.Fence.Tiles {
		if !objInterval(t, 0, count-1) {
			return fmt.Errorf("fence.tiles[%d]: frame out of range", i)
		}
	}
	if !groundBoxIn(d.Fence.Post, -8, -8, 8, 8) || d.Fence.Post[0] >= 0 || d.Fence.Post[2] <= 0 || d.Fence.Beam[0] < -8 || d.Fence.Beam[1] > 8 || d.Fence.Beam[0] >= d.Fence.Beam[1] || d.Fence.Beam[1] <= d.Fence.Post[1] || d.Fence.Beam[0] >= d.Fence.Post[3] {
		return fmt.Errorf("fence: invalid or disconnected post/beam footprint")
	}
	count, err = sheet(d.Gate.Sprite)
	if err != nil {
		return err
	}
	for i, g := range []GatePose{d.Gate.North, d.Gate.East, d.Gate.South, d.Gate.West, d.Gate.Isolated} {
		if !objInterval(g.Tile, 0, count-1) || !objInterval(g.DrawShift[0], -15, 15) || !objInterval(g.DrawShift[1], -15, 15) || !groundBoxIn(g.Box, -8, -8, 8, 8) {
			return fmt.Errorf("gate pose %d: invalid frame, draw registration or ground", i)
		}
		if g.Box[0] <= 0 && g.Box[2] > 0 && g.Box[1] <= 0 && g.Box[3] > 0 {
			return fmt.Errorf("gate pose %d: hinge closes center", i)
		}
	}
	return nil
}

// Local geometry is only half of a gate's contract: the centered sole from
// the same selected terrain document must fit the gap in every orientation.
func validateGateSole(d *ObjectDocument, sole SoleSpec) error {
	for name, pose := range map[string]GatePose{"north": d.Gate.North, "east": d.Gate.East, "south": d.Gate.South, "west": d.Gate.West, "isolated": d.Gate.Isolated} {
		b := pose.Box
		if sole.Left < b[2] && sole.Right >= b[0] && sole.Top < b[3] && sole.Bottom >= b[1] {
			return fmt.Errorf("gate.%s.box overlaps terrain.player_sole at the center of the opening", name)
		}
	}
	return nil
}
