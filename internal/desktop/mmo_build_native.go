//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	"slices"
)

type mmoBuildMode uint8

const (
	mmoBuildPlace mmoBuildMode = iota
	mmoBuildMove
	mmoBuildReturn
)

type mmoBuildReview struct {
	view    mmoFarmActionView
	action  protocol.CommandType
	payload any
	object  r.Object
	ghost   bool
	reduced bool
	impacts []mmoPenImpact
	label   string
}
type mmoBuildUI struct {
	open                   bool
	kind                   r.Kind
	mode                   mmoBuildMode
	custom                 bool
	special                bool
	specialSource          *mmoSpecialBuildRef
	source                 *protocol.BuildingRef
	sourceView             mmoFarmActionView
	review                 *mmoBuildReview
	reviewPage, reviewSeen int
}

func mmoBuildKinds() []r.Kind {
	var result []r.Kind
	for _, k := range r.Buildable {
		if k != r.Hive {
			result = append(result, k)
		}
	}
	return result
}
func mmoBuildMenuKinds(special bool) []r.Kind {
	if special {
		return []r.Kind{r.Oak, r.Birch, r.Spruce, r.Hive}
	}
	return mmoBuildKinds()
}
func mmoBuildRef(o r.Object) protocol.BuildingRef {
	q := protocol.BuildingRef{Kind: uint8(o.Kind), Row: o.Foot.Row, Col: o.Foot.Col, SubRow: uint8(o.SubRow), SubCol: uint8(o.SubCol)}
	if o.Pen != nil {
		q.ObjectID = o.Pen.ID
	}
	if o.Kind == r.Shed {
		q.ObjectID = o.WarehouseID
	}
	if o.Processing != nil {
		q.StationID = o.Processing.StationID
	}
	return q
}
func mmoBuildReach(v mmoFarmActionView, o r.Object) bool {
	return o.Foot.Valid() && o.OffsetOK() && world.Dist2(v.position, o.Anchor()) <= mmoBuildRange*mmoBuildRange
}
func mmoBuildTarget(v mmoFarmActionView, cell r.Cell) (int, r.Object, bool) {
	if v.state == nil || !cell.Valid() {
		return -1, r.Object{}, false
	}
	i := v.state.Index(cell)
	if i < 0 || i >= len(v.state.Objects) {
		return -1, r.Object{}, false
	}
	o := v.state.Objects[i]
	if o.Kind.Natural() || o.IsTree() || o.PlantedTree != nil || o.Kind == r.Hive || o.Hive != nil || !mmoBuildReach(v, o) {
		return -1, r.Object{}, false
	}
	return i, o, true
}

type mmoPenImpact struct {
	kind                r.Kind
	id                  uint64
	cell, afterCell     r.Cell
	before, after, herd int
}

func mmoBuildImpacts(p r.PenLayoutChange) ([]mmoPenImpact, bool) {
	var out []mmoPenImpact
	reduced := false
	for _, a := range p.After {
		for _, b := range p.Before {
			same := a.Ref.Kind == b.Ref.Kind && a.Ref.Foot == b.Ref.Foot
			if a.Ref.ID != 0 || b.Ref.ID != 0 {
				same = a.Ref.ID != 0 && a.Ref.ID == b.Ref.ID
			}
			if same && (a.Capacity != b.Capacity || a.Reason != b.Reason || a.UsableTiles != b.UsableTiles || a.AnchorCapacity != b.AnchorCapacity || a.Ref.Foot != b.Ref.Foot || !slices.Equal(a.Region, b.Region) || !slices.Equal(a.Usable, b.Usable) || !slices.Equal(a.Gates, b.Gates) || !slices.Equal(a.Anchors, b.Anchors)) {
				out = append(out, mmoPenImpact{kind: b.Ref.Kind, id: b.Ref.ID, cell: b.Ref.Foot, afterCell: a.Ref.Foot, before: b.Capacity, after: a.Capacity, herd: b.HerdCount})
				reduced = reduced || a.Capacity < b.Capacity
			}
		}
	}
	slices.SortFunc(out, func(a, b mmoPenImpact) int {
		if a.cell.Row != b.cell.Row {
			return a.cell.Row - b.cell.Row
		}
		if a.cell.Col != b.cell.Col {
			return a.cell.Col - b.cell.Col
		}
		return int(a.kind - b.kind)
	})
	return out, reduced
}
func (i mmoPenImpact) text() string {
	id := fmt.Sprintf("(%d,%d)", i.cell.Row, i.cell.Col)
	if i.afterCell != i.cell {
		id += fmt.Sprintf("->(%d,%d)", i.afterCell.Row, i.afterCell.Col)
	}
	if i.id != 0 {
		id = fmt.Sprintf("#%d %s", i.id, id)
	}
	return fmt.Sprintf("%s %s: %d -> %d · %d con", r.Catalog[i.kind].Name, id, i.before, i.after, i.herd)
}

const mmoImpactPageSize = 8

func mmoImpactPages(p *mmoBuildReview) int {
	if p == nil {
		return 1
	}
	return max(1, (len(p.impacts)+mmoImpactPageSize-1)/mmoImpactPageSize)
}
