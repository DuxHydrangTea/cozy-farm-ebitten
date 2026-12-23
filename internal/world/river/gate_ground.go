package river

import (
	rivercontent "cozyfarm.local/golang/content/river"
	"image"
)

// GateGround registers the same open post for simulation, F8 and rendering.
// Tile is a 16x16 cell in Fences.png; DrawShift and Ground are in native
// pixels relative to the tile's usual center, not its grid reservation.
type GateGround struct {
	Tile      int
	DrawShift image.Point
	Ground    image.Rectangle
}

// A neighboring gate is another opening, not a support. This preserves
// existing corridors of adjacent gates and keeps an unjoined gate passable
// on both centerlines. T-junctions use the more strongly supported axis.
func (s *State) GateGroundAt(p Cell) GateGround {
	return s.hingeAt(p, &rivercontent.Active().Objects)
}
func (s *State) hingeAt(p Cell, doc *rivercontent.ObjectDocument) GateGround {
	fence := func(dr, dc int) bool {
		i := s.Index(p.Add(dr, dc))
		return i >= 0 && groundOf(doc, s.Objects[i].Kind).Kind == "fence"
	}
	n, e, so, w := fence(-1, 0), fence(0, 1), fence(1, 0), fence(0, -1)
	poses := &doc.Gate
	pose := poses.East
	count := func(a, b bool) int {
		n := 0
		if a {
			n++
		}
		if b {
			n++
		}
		return n
	}
	switch {
	case !n && !e && !so && !w:
		pose = poses.Isolated
	case count(n, so) > count(e, w):
		if n {
			pose = poses.North
		} else {
			pose = poses.South
		}
	case w && !e:
		pose = poses.West
	}
	return GateGround{pose.Tile, image.Pt(pose.DrawShift[0], pose.DrawShift[1]), objRect(pose.Box)}
}
