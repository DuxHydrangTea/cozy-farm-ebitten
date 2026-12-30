package river

import (
	c "cozyfarm.local/golang/content/river"
	"fmt"
	"image"
)

type TreeGroundProfile struct {
	Key            string
	DrawDX, DrawDY int
	Root           image.Rectangle
}

func (o Object) IsTree() bool {
	return o.Kind >= 0 && o.Kind < Count && ContentGroundKind(o.Kind) == "tree"
}
func treeKind(base string) (Kind, bool) {
	for _, spec := range c.Active().Objects.Objects {
		if spec.ID == base {
			return Kind(spec.Slot), true
		}
	}
	return Count, false
}

func generatedTree(k Kind, p Cell) (c.TreeSpec, bool) {
	return c.Active().Trees.Choose(ObjectSpecFor(k).ID, p.Col, p.Row, Hash(p.ID()))
}

// Untyped historic objects decode using the old sampler, not today's spawn
// rules. Explicit IDs are never silently remapped to another species.
func (o Object) treeDefinition() (c.TreeSpec, bool) {
	if !o.IsTree() {
		return c.TreeSpec{}, false
	}
	base := ObjectSpecFor(o.Kind).ID
	id := o.TypeID
	if id == "" {
		old, ok := c.LegacyTree(base, o.Foot.Col, o.Foot.Row, Hash(o.Foot.ID()))
		if !ok {
			return c.TreeSpec{}, false
		}
		id = old.ID
	}
	spec, ok := c.Active().Trees.Lookup(id)
	return spec, ok && spec.Base == base
}
func profileOf(t c.TreeSpec) TreeGroundProfile {
	b := t.Root
	return TreeGroundProfile{t.Sprite, t.DrawShift[0], t.DrawShift[1], image.Rect(b[0], b[1], b[2], b[3])}
}
func (o Object) TreeGround() TreeGroundProfile { t, _ := o.treeDefinition(); return profileOf(t) }
func (o Object) LegacyTreeGround() TreeGroundProfile {
	var t c.TreeSpec
	var ok bool
	if o.TypeID != "" {
		t, ok = c.LegacyTreeByID(o.TypeID)
	} else {
		t, ok = c.LegacyTree(ObjectSpecFor(o.Kind).ID, o.Foot.Col, o.Foot.Row, Hash(o.Foot.ID()))
	}
	if !ok {
		return o.TreeGround()
	} // custom records never existed in the old geometry
	return profileOf(t)
}
func (o Object) LeafSprite() string {
	if d, ok := o.treeDefinition(); ok && d.LeafSprite != "" {
		return d.LeafSprite
	}
	return "leaf.oak"
}
func (o Object) DisplayName() string {
	if def, ok := o.treeDefinition(); ok {
		return def.Name
	}
	return ObjectSpecFor(o.Kind).Name
}

// SpawnContent places a configured ordinary tree like any other natural world
// object. No money or stock is involved. Failures leave the index unchanged.
func (s *State) SpawnContent(id string, p Cell) error {
	spec, ok := c.Active().Trees.Lookup(id)
	if !ok {
		return fmt.Errorf("unknown tree content id %q", id)
	}
	k, ok := treeKind(spec.Base)
	if !ok {
		return fmt.Errorf("unknown tree base %q", spec.Base)
	}
	if !p.Valid() || Land(p) != Grass || s.Index(p) >= 0 {
		return fmt.Errorf("tree %q: reserved or non-grass cell %v", id, p)
	}
	if _, plot := s.Fields[p.ID()]; plot {
		return fmt.Errorf("tree %q: plot at %v", id, p)
	}
	o := Object{Kind: k, Foot: p, TypeID: id}
	i := len(s.Objects)
	s.Objects = append(s.Objects, o)
	s.mark(i)
	if reason := s.Routes(); reason != "" {
		s.grid[p.ID()] = 0
		s.Objects = s.Objects[:i]
		return fmt.Errorf("tree %q: %s", id, reason)
	}
	s.structureEpoch++
	s.markObjectDirty(i)
	return nil
}

func scatterTreeBase(col, row int, h uint32) string {
	return c.Active().Trees.Scattering.BaseAt(col, row, h)
}
