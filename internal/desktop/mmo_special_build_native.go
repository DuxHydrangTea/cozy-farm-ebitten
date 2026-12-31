//go:build !js

package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

type mmoSpecialBuildRef struct {
	kind r.Kind
	cell r.Cell
	id   uint64
}

func mmoSpecialKind(k r.Kind) bool { return k == r.Hive || k == r.Oak || k == r.Birch || k == r.Spruce }
func mmoTreeSpecies(k r.Kind) (r.TreeSpecies, bool) {
	for _, sp := range r.TreeCatalog() {
		if sp.Kind == k {
			return sp, true
		}
	}
	return r.TreeSpecies{}, false
}
func mmoSpecialBuildReach(v mmoFarmActionView, c r.Cell) bool {
	return c.Valid() && world.Dist2(c.Center(), v.position) <= mmoBuildRange*mmoBuildRange
}
func mmoSpecialTarget(v mmoFarmActionView, c r.Cell) (mmoSpecialBuildRef, bool) {
	if v.state == nil || !c.Valid() {
		return mmoSpecialBuildRef{}, false
	}
	i := v.state.Index(c)
	if i < 0 || i >= len(v.state.Objects) {
		return mmoSpecialBuildRef{}, false
	}
	o := v.state.Objects[i]
	if !mmoSpecialBuildReach(v, o.Foot) {
		return mmoSpecialBuildRef{}, false
	}
	if t, ok := v.state.TreeViewAt(o.Foot); ok {
		return mmoSpecialBuildRef{o.Kind, o.Foot, t.ID}, true
	}
	if h, ok := v.state.HiveViewAt(o.Foot); ok {
		return mmoSpecialBuildRef{r.Hive, o.Foot, h.ID}, true
	}
	return mmoSpecialBuildRef{}, false
}
func mmoSpecialStock(s *r.State, k r.Kind) int {
	if k == r.Hive {
		return s.HiveStock()
	}
	if sp, ok := mmoTreeSpecies(k); ok {
		return s.TreeStock(sp.ID)
	}
	return 0
}
func mmoSpecialAcquire(v mmoFarmActionView, k r.Kind, craft bool) (mmoBuildReview, string) {
	if v.state == nil {
		return mmoBuildReview{}, "Không có trạng thái"
	}
	if k != r.Hive {
		return mmoBuildReview{}, "Mua giống cây tại quầy cô Liên ở phố."
	}
	if craft {
		return mmoBuildReview{}, "Tổ ong chỉ mua bằng xu"
	}
	q, e := v.state.QuoteHiveAction(r.HiveActionRequest{Action: r.HiveBuy, Quantity: 1})
	if e != nil || !q.Ready {
		return mmoBuildReview{}, q.Reason
	}
	return mmoBuildReview{view: v, action: protocol.CommandHiveBuy, payload: protocol.HiveBuyPayload{}, label: fmt.Sprintf("Mua 1 tổ ong · %d xu", q.Price)}, ""
}
func mmoSpecialReview(v mmoFarmActionView, k r.Kind, mode mmoBuildMode, dest r.Cell, source *mmoSpecialBuildRef) (mmoBuildReview, string) {
	if v.state == nil || !mmoSpecialKind(k) || !mmoSpecialBuildReach(v, dest) {
		return mmoBuildReview{}, "Chọn ô trong tầm 64px"
	}
	read := *v.state
	read.Player = v.position
	if mode == mmoBuildReturn {
		ref, ok := mmoSpecialTarget(v, dest)
		if !ok || ref.kind != k {
			return mmoBuildReview{}, "Cây/tổ đã đổi hoặc không thể thu hồi"
		}
		source = &ref
	}
	if mode != mmoBuildPlace {
		if source == nil || source.kind != k || !mmoSpecialBuildReach(v, source.cell) {
			return mmoBuildReview{}, "Chọn đúng cây/tổ nguồn"
		}
		ref, ok := mmoSpecialTarget(v, source.cell)
		if !ok || ref != *source {
			return mmoBuildReview{}, "Cây/tổ nguồn đã đổi"
		}
	}
	tile := func(c r.Cell) protocol.TilePayload { return protocol.TilePayload{Row: c.Row, Col: c.Col} }
	result := mmoBuildReview{view: v, ghost: true}
	if k == r.Hive {
		req := r.HiveActionRequest{Action: r.HivePlace, ToCell: dest}
		result.action = protocol.CommandHivePlace
		result.payload = tile(dest)
		result.label = "Đặt tổ ong"
		switch mode {
		case mmoBuildMove:
			req.Action = r.HiveMove
			req.HiveID = source.id
			req.FromCell = source.cell
			result.action = protocol.CommandHiveMove
			result.payload = protocol.HiveMovePayload{HiveID: source.id, From: tile(source.cell), To: tile(dest)}
			result.label = "Di chuyển tổ ong"
		case mmoBuildReturn:
			req.Action = r.HiveReturn
			req.HiveID = source.id
			req.FromCell = source.cell
			req.ToCell = r.Cell{}
			result.action = protocol.CommandHiveReturn
			result.payload = protocol.HiveReturnPayload{HiveID: source.id, Row: source.cell.Row, Col: source.cell.Col, Confirm: true}
			result.label = "Thu hồi tổ ong"
		}
		q, e := read.QuoteHiveAction(req)
		if e != nil || !q.Ready {
			return mmoBuildReview{}, q.Reason
		}
		if mode == mmoBuildPlace {
			// Metadata below is a renderer-only ghost, never sent on wire.
			result.object = r.Object{Kind: r.Hive, Foot: dest, Hive: &r.HiveMeta{ID: q.Hive.ID, Level: q.Hive.Level, Honey: q.Hive.Honey, NextReadyMinute: q.Hive.NextReadyMinute}}
		} else {
			result.object = read.Objects[read.Index(source.cell)]
			if mode == mmoBuildMove {
				result.object.Foot = dest
			}
		}
		return result, ""
	}
	sp, ok := mmoTreeSpecies(k)
	if !ok {
		return mmoBuildReview{}, "Loại cây không hợp lệ"
	}
	req := r.TreeActionRequest{Action: r.TreePlace, Species: sp.ID, ToCell: dest}
	result.action = protocol.CommandTreePlace
	result.payload = protocol.TreePlacePayload{Species: sp.ID, Row: dest.Row, Col: dest.Col}
	result.label = "Trồng " + sp.Name
	switch mode {
	case mmoBuildMove:
		req.Action = r.TreeMove
		req.TreeID = source.id
		req.FromCell = source.cell
		result.action = protocol.CommandTreeMove
		result.payload = protocol.TreeMovePayload{TreeID: source.id, From: tile(source.cell), To: tile(dest)}
		result.label = "Di chuyển " + sp.Name
	case mmoBuildReturn:
		req.Action = r.TreeReturn
		req.TreeID = source.id
		req.FromCell = source.cell
		req.ToCell = r.Cell{}
		result.action = protocol.CommandTreeReturn
		result.payload = protocol.TreeReturnPayload{TreeID: source.id, Row: source.cell.Row, Col: source.cell.Col}
		result.label = "Thu hồi " + sp.Name
	}
	q, e := read.QuoteTreeAction(req)
	if e != nil || !q.Ready {
		return mmoBuildReview{}, q.Reason
	}
	if mode == mmoBuildPlace {
		t := q.Tree
		result.object = r.Object{Kind: k, TypeID: sp.ID, Foot: dest, PlantedTree: &r.PlantedTreeMeta{ID: t.ID, PlantedMinute: t.PlantedMinute, MidDawn: t.MidDawn, MatureDawn: t.MatureDawn, MidMinute: t.MidMinute, MatureMinute: t.MatureMinute}}
	} else {
		result.object = read.Objects[read.Index(source.cell)]
		if mode == mmoBuildMove {
			result.object.Foot = dest
		}
	}
	return result, ""
}
