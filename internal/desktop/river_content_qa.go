package desktop

import (
	"fmt"
	"strings"

	rivercontent "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
)

// Only RunRiverFarmDebug's disposable state reaches this entry. Use an
// actual generated specimen when it occupies the known starter tree cell;
// types without a matching rule there can still be placed for inspection.
func (g *riverGame) prepareContentTreePreview(scene string) (bool, error) {
	id, on := strings.CutPrefix(scene, "content-tree:")
	if !on {
		var off bool
		id, off = strings.CutPrefix(scene, "content-tree-off:")
		if !off {
			return false, nil
		}
	}
	spec, ok := rivercontent.Active().Trees.Lookup(id)
	if !ok {
		return true, fmt.Errorf("river-debug: unknown tree ID %q", id)
	}
	s := g.s
	p := r.At(49, 81)
	i := s.Index(p)
	where := "generated"
	if i < 0 || s.Objects[i].TypeID != id {
		where = "preview"
		i = -1
		// Ordinary trees cannot grow on a path or in a reserved plot.
		// Avoid assuming a fixed spare tile in a data-authored world.
		for row := 52; row <= 60 && i < 0; row++ {
			for col := 80; col <= 96 && i < 0; col++ {
				q := r.At(row, col)
				if r.Land(q) != r.Grass || s.Index(q) >= 0 {
					continue
				}
				if _, plotted := s.Fields[q.ID()]; plotted {
					continue
				}
				if err := s.SpawnContent(id, q); err == nil {
					p, i = q, s.Index(q)
				}
			}
		}
		if i < 0 {
			return true, fmt.Errorf("river-debug: no legal grass site for %q", id)
		}
	}
	if i < 0 || s.Objects[i].TypeID != id || s.Objects[i].TreeGround().Key != spec.Sprite {
		return true, fmt.Errorf("river-debug: %q did not resolve to its declared sprite", id)
	}
	found := false
	for _, delta := range [...]r.Cell{{Row: 2, Col: 1}, {Row: 2}, {Row: 2, Col: -1}, {Row: 1}} {
		v := p.Add(delta.Row, delta.Col).Center()
		if s.Fits(v) {
			s.Player = v
			found = true
			break
		}
	}
	if !found {
		return true, fmt.Errorf("river-debug: no free viewpoint near %q", id)
	}
	s.Minutes, s.Phase, s.Remaining = 720, 0, 200
	g.follow.reset(s.Player)
	g.aim = r.At(-1, -1)
	g.debugCollision = on
	g.say(fmt.Sprintf("%s · %s", spec.Name, s.Objects[i].TypeID))
	fmt.Printf("River content-tree id=%s placement=%s row=%d col=%d sprite=%s\n", s.Objects[i].TypeID, where, p.Row, p.Col, spec.Sprite)
	return true, nil
}
