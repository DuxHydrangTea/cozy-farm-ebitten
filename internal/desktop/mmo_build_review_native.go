//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	"math"
	"slices"
)

func mmoBuildAcquireReview(v mmoFarmActionView, k r.Kind, craft bool) (mmoBuildReview, string) {
	s := v.state
	if s == nil || !slices.Contains(mmoBuildKinds(), k) {
		return mmoBuildReview{}, "Không có mẫu công trình"
	}
	price := s.BuildCost(k, craft)
	if price <= 0 || s.Stock[k] < 0 || s.Stock[k] >= math.MaxInt32 || k == r.Lamp && s.Harvest < 3 {
		return mmoBuildReview{}, "Chưa thể nhận công trình"
	}
	cost := fmt.Sprintf("%d xu", price)
	if craft {
		cost = fmt.Sprintf("%d gỗ", price)
	}
	if craft && s.Wood < price || !craft && s.Coins < price {
		return mmoBuildReview{}, "Không đủ " + cost
	}
	return mmoBuildReview{view: v, action: protocol.CommandBuildAcquire, payload: protocol.BuildAcquirePayload{Kind: uint8(k), Craft: craft}, label: fmt.Sprintf("Nhận 1 %s · %s", r.Catalog[k].Name, cost)}, ""
}

// PreviewPenPlacement is the existing read-only domain projection: its trial
// owns the spatial mutation set. The actual MMO State and live feet never
// enter an offline Place/Acquire/Commit path. This is called only for an
// explicit clicked/confirmed target, not continuously in Draw.
func mmoBuildPlacementReview(v mmoFarmActionView, k r.Kind, custom bool, dest protocol.BuildingDestination, source *protocol.BuildingRef) (mmoBuildReview, string) {
	if v.state == nil || k < 0 || k >= r.Count || source == nil && !slices.Contains(mmoBuildKinds(), k) {
		return mmoBuildReview{}, "Không có mẫu công trình"
	}
	read := *v.state
	read.Player = v.position
	foot := r.At(dest.Row, dest.Col)
	o := r.Object{Kind: k, Foot: foot, SubRow: int(dest.SubRow), SubCol: int(dest.SubCol)}
	i := -1
	if source != nil {
		var old r.Object
		var ok bool
		i, old, ok = mmoBuildTarget(v, r.At(source.Row, source.Col))
		if !ok || old.Kind != k || mmoBuildRef(old) != *source || old.Kind == r.Path {
			return mmoBuildReview{}, "Vật thể nguồn đã đổi"
		}
		if old.Foot == foot && old.SubRow == o.SubRow && old.SubCol == o.SubCol {
			return mmoBuildReview{}, "Chọn vị trí mới"
		}
		old.Foot, old.SubRow, old.SubCol = foot, o.SubRow, o.SubCol
		o = old
	} else {
		if read.Stock[k] <= 0 {
			return mmoBuildReview{}, "Hết mẫu trong kho xây dựng"
		}
		if custom {
			newPen, ok := read.NewCustomPenObject(k, foot)
			if !ok {
				return mmoBuildReview{}, "Không thể tạo chuồng tự do"
			}
			o = newPen
			o.SubRow, o.SubCol = int(dest.SubRow), int(dest.SubCol)
		}
	}
	if !mmoBuildReach(v, o) {
		return mmoBuildReview{}, "Đến gần vị trí đặt (tầm 64px)"
	}
	p := read.PreviewPenPlacement(o, i)
	if p.Reason != "" {
		return mmoBuildReview{}, p.Reason
	}
	impacts, reduced := mmoBuildImpacts(p)
	review := mmoBuildReview{view: v, object: o, ghost: true, reduced: reduced, impacts: impacts, label: "Đặt " + r.Catalog[k].Name}
	if source == nil {
		review.action = protocol.CommandBuildPlace
		review.payload = protocol.BuildPlacePayload{Kind: uint8(k), Row: foot.Row, Col: foot.Col, SubRow: dest.SubRow, SubCol: dest.SubCol, CustomPen: custom, ConfirmReducedCapacity: review.reduced}
	} else {
		review.action = protocol.CommandBuildMove
		review.label = "Di chuyển " + r.Catalog[k].Name
		review.payload = protocol.BuildMovePayload{From: *source, To: dest, ConfirmReducedCapacity: review.reduced}
	}
	if reduced {
		review.label += " · Giảm sức chứa chuồng"
	}
	return review, ""
}
func mmoBuildReturnReview(v mmoFarmActionView, cell r.Cell) (mmoBuildReview, string) {
	_, o, ok := mmoBuildTarget(v, cell)
	if !ok {
		return mmoBuildReview{}, "Chọn đúng công trình đã đặt trong tầm với"
	}
	read := *v.state
	read.Player = v.position
	if o.Kind != r.Path && (read.Stock[o.Kind] < 0 || read.Stock[o.Kind] >= math.MaxInt32) {
		return mmoBuildReview{}, "Kho công trình đã đầy"
	}
	review := mmoBuildReview{view: v, action: protocol.CommandBuildReclaim, payload: protocol.BuildReclaimPayload{Target: mmoBuildRef(o), Confirm: true}, object: o, ghost: true, label: "Thu hồi " + r.Catalog[o.Kind].Name}
	if o.Kind.Interactive() {
		_, status := read.PreviewBuildingReturn(o.Foot)
		if status != r.BuildingReturnReady {
			return mmoBuildReview{}, "Không thể thu hồi: công trình gốc, có tài sản hoặc đang sử dụng"
		}
	} else if o.Kind == r.Path {
		review.label = "Xóa lối đi cũ (không hoàn mẫu)"
	} else {
		p := read.PreviewPenReclaim(o.Foot)
		if p.Reason != "" {
			return mmoBuildReview{}, p.Reason
		}
		review.impacts, review.reduced = mmoBuildImpacts(p)
		if review.reduced {
			review.label += " · Giảm sức chứa chuồng"
		}
	}
	return review, ""
}

var mmoBuildPanel = box{18, 94, 430, 522}
var mmoBuildBuy = box{30, 441, 190, 38}
var mmoBuildCraft = box{230, 441, 206, 38}
var mmoBuildPlaceBox = box{30, 487, 126, 38}
var mmoBuildMoveBox = box{164, 487, 126, 38}
var mmoBuildReturnBox = box{298, 487, 138, 38}
var mmoBuildCustom = box{30, 533, 190, 34}
var mmoBuildConfirm = box{230, 533, 206, 34}
var mmoBuildClose = box{332, 100, 104, 32}
var mmoBuildSpecial = box{222, 100, 104, 32}
var mmoImpactPrev = box{30, 487, 126, 38}
var mmoImpactNext = box{298, 487, 138, 38}
