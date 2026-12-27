package river

import (
	rivercontent "cozyfarm.local/golang/content/river"
	"image"
)

func initialObjectCatalog() (out [Count]Spec) {
	for i, o := range rivercontent.Active().Objects.Objects {
		out[i] = Spec{o.Name, o.Width, o.Depth, o.Cost}
	}
	return out
}

// RefreshObjectCatalog is startup-only; do not change definitions in a live world.
func RefreshObjectCatalog() { Catalog = initialObjectCatalog() }
func ObjectSpecFor(k Kind) rivercontent.ObjectSpec {
	if k < 0 || k >= Count {
		return rivercontent.ObjectSpec{}
	}
	return rivercontent.Active().Objects.Objects[int(k)]
}
func groundOf(d *rivercontent.ObjectDocument, k Kind) rivercontent.GroundSpec {
	if k < 0 || int(k) >= len(d.Objects) {
		return rivercontent.GroundSpec{Kind: "none"}
	}
	return d.GroundProfiles[d.Objects[int(k)].Ground]
}
func ContentGroundKind(k Kind) string { return groundOf(&rivercontent.Active().Objects, k).Kind }
func JoinsRail(k Kind) bool           { t := ContentGroundKind(k); return t == "fence" || t == "gate" }

// GateCell identifies configured openings for the debug overlay; caller still
// checks the real grounded player box against the surrounding geometry.
func GateCell(o Object, p Cell) bool {
	if o.IsCustomPen() {
		return false
	}
	g := groundOf(&rivercontent.Active().Objects, o.Kind)
	return g.Kind == "gate" && o.Foot == p || g.Kind == "pen" && p.Row == o.Foot.Row && abs(p.Col-o.Foot.Col) <= g.GapCells/2
}
func FenceTile(mask uint8) int { return rivercontent.Active().Objects.Fence.Tiles[mask&15] }
func PenRailPresent(o Object, p Cell) bool {
	if o.IsCustomPen() {
		return false
	}
	d := &rivercontent.Active().Objects
	spec := d.Objects[int(o.Kind)]
	gap := groundOf(d, o.Kind).GapCells
	return gap > 0 && o.Covers(p) && (p.Row == o.Foot.Row-spec.Depth+1 ||
		abs(p.Col-o.Foot.Col) == spec.Width/2 || p.Row == o.Foot.Row && abs(p.Col-o.Foot.Col) > gap/2)
}
func objRect(b [4]int) image.Rectangle { return image.Rect(b[0], b[1], b[2], b[3]) }

func (s *State) objectGroundRects(index int, rev groundRevision, yield func(image.Rectangle) bool) {
	o := s.Objects[index]
	d := &rivercontent.Active().Objects
	if rev != currentGround && !o.IsCustomPen() {
		d = rivercontent.PreRegistryObjects()
	}
	if o.Kind < 0 || int(o.Kind) >= len(d.Objects) {
		return
	}
	meta := d.Objects[o.Kind]
	profile := groundOf(d, o.Kind)
	typ := profile.Kind
	// Before the hinge release these objects used their placement reservation;
	// gates had no post at all. This is a decode-only, immutable revision.
	if rev == preHingeGround || rev == preSoleGround {
		switch o.Kind {
		case House, Shed, Stall:
			typ = "reservation"
		case Gate:
			typ = "none"
		}
	}
	if typ == "none" {
		return
	}
	v := o.Anchor()
	anchor := image.Pt(int(v.X), int(v.Y))
	box := func(l, t, r, b int) bool {
		if l >= r || t >= b {
			return true
		}
		return yield(image.Rect(l, t, r, b).Add(anchor))
	}
	post := d.Fence.Post
	top, bottom := d.Fence.Beam[0], d.Fence.Beam[1]
	if rev == preSoleGround {
		post = [4]int{-2, -2, 2, 4}
		top, bottom = -2, 2
	}
	switch typ {
	case "reservation":
		left := -(meta.Width/2)*Tile - Tile/2
		up := -(meta.Depth-1)*Tile - Tile/2
		// A full reservation is on the tile grid, not decor's sub-tile shift.
		base := o.Foot.Center()
		yield(image.Rect(left, up, left+meta.Width*Tile, up+meta.Depth*Tile).Add(image.Pt(int(base.X), int(base.Y))))
	case "fence":
		joined := func(dr, dc int) bool {
			i := s.Index(o.Foot.Add(dr, dc))
			if i < 0 {
				return false
			}
			k := groundOf(d, s.Objects[i].Kind).Kind
			return k == "fence" || k == "gate"
		}
		l, r, t, b := post[0], post[2], post[1], post[3]
		if joined(0, -1) {
			l = -Tile / 2
		}
		if joined(0, 1) {
			r = Tile / 2
		}
		if joined(-1, 0) {
			t = -Tile / 2
		}
		if joined(1, 0) {
			b = Tile / 2
		}
		if (l < post[0] || r > post[2]) && !box(l, top, r, bottom) {
			return
		}
		box(post[0], t, post[2], b)
	case "gate":
		yield(s.hingeAt(o.Foot, d).Ground.Add(anchor))
	case "tree":
		if rev == preSoleGround {
			if o.Kind == Oak {
				box(-5, 0, 4, 6)
			} else {
				box(-4, 0, 3, 6)
			}
		} else if rev == currentGround {
			yield(o.TreeGround().Root.Add(anchor))
		} else {
			yield(o.LegacyTreeGround().Root.Add(anchor))
		}
	case "pen":
		if o.IsCustomPen() {
			for _, b := range profile.Boxes {
				if !yield(objRect(b).Add(anchor.Add(image.Pt(0, 64)))) {
					return
				}
			}
			return
		}
		half := (meta.Width / 2) * Tile
		back := -(meta.Depth - 1) * Tile
		opening := (profile.GapCells/2 + 1) * Tile
		if !box(-half+post[0], back+top, half+post[2], back+bottom) ||
			!box(-half+post[0], back+bottom, -half+post[2], bottom) || !box(half+post[0], back+bottom, half+post[2], bottom) ||
			!box(-half+post[2], top, -opening+post[2], bottom) || !box(opening+post[0], top, half+post[0], bottom) {
			return
		}
		fallthrough
	case "rects":
		for _, b := range profile.Boxes {
			if !yield(objRect(b).Add(anchor)) {
				return
			}
		}
	}
}
func historicalGridBlocks(k Kind) bool {
	typ := groundOf(rivercontent.PreRegistryObjects(), k).Kind
	return typ != "none" && typ != "gate"
}

// On load only, a user may have changed placement dimensions as well as
// collision boxes. An old-shape lookup must not borrow a newly narrowed
// spatial index: that can miss old walls to the west/north of a reservation.
// Never guess which object occupied an invalid/overlapping historical cell.
func (s *State) preRegistryIndex() (*State, bool) {
	old := rivercontent.PreRegistryObjects()
	changed := false
	for k, o := range old.Objects {
		if Catalog[k].Width != o.Width || Catalog[k].Depth != o.Depth {
			changed = true
			break
		}
	}
	if !changed {
		return s, true
	}
	snapshot := new(State)
	snapshot.Player = s.Player
	snapshot.Objects = s.Objects
	for i, o := range snapshot.Objects {
		if o.Kind < 0 || int(o.Kind) >= len(old.Objects) {
			return nil, false
		}
		def := old.Objects[o.Kind]
		width, depth := def.Width, def.Depth
		if o.IsCustomPen() {
			spec := o.FootprintSpec()
			width, depth = spec.Width, spec.Depth
		}
		left, top := o.Foot.Col-width/2, o.Foot.Row-depth+1
		for y := top; y < top+depth; y++ {
			for x := left; x < left+width; x++ {
				p := At(y, x)
				if !p.Valid() || snapshot.grid[p.ID()] != 0 {
					return nil, false
				}
				snapshot.grid[p.ID()] = i + 1
			}
		}
	}
	return snapshot, true
}
