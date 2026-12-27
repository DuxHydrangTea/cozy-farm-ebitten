//go:build !js

package desktop

import (
	"fmt"
	"math"
	"slices"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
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
	return o.Foot.Valid() && o.OffsetOK() && world.Dist2(v.position, o.Anchor()) <= 64*64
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

func mmoBuildKindBox(i int) box { return box{30 + (i%2)*204, 142 + (i/2)*29, 198, 27} }

func (g *mmoShell) closeMMOBuild() {
	g.farmModalClosed(g.building.open)
	g.building = mmoBuildUI{}
}
func (g *mmoShell) cancelMMOBuildReview() {
	g.building.review = nil
	g.building.reviewPage = 0
	g.building.reviewSeen = 0
	g.building.source = nil
	g.building.specialSource = nil
}
func (g *mmoShell) beginMMOBuild(action func(mmoFarmActionView) (mmoBuildReview, string)) {
	v, ok := g.plainFarmView()
	if !ok {
		g.notice = "Dừng lại và chờ đồng bộ trước khi xây."
		return
	}
	review, reason := action(v)
	if reason != "" {
		g.notice = reason
		return
	}
	g.building.review = &review
	g.building.reviewPage = 0
	g.building.reviewSeen = 0
	g.notice = review.label
}
func (g *mmoShell) confirmMMOBuild() {
	p := g.building.review
	if p == nil || g.building.reviewSeen < mmoImpactPages(p)-1 {
		return
	}
	// Exact view and the immutable typed payload are revalidated at
	// confirmation. A fresh preview is required on movement/change.
	if !g.sameFarmReviewContext(p.view) {
		g.cancelMMOBuildReview()
		g.notice = "Vị trí hoặc nông trại đã đổi. Chọn lại."
		return
	}
	if g.sendPlainFarmAction(p.view, p.action, p.payload) {
		g.cancelMMOBuildReview()
	} else if !g.sameFarmReviewContext(p.view) {
		g.cancelMMOBuildReview()
	} else {
		// A Stop keepalive in flight temporarily blocks sending, not the
		// read-only review. Never discard long multi-page consent for a
		// harmless heartbeat; explicit confirmation must be repeated.
		g.notice = "Chờ server xác nhận đã dừng. Bấm xác nhận lại."
	}
}
func (g *mmoShell) updateMMOBuild(x, y int, click, esc bool) bool {
	b := &g.building
	if g.townBlocksFarm() || !g.commandAvailable() || g.shipping.open {
		g.closeMMOBuild()
		return false
	}
	toggle := inpututil.IsKeyJustPressed(e.KeyB)
	if !b.open {
		if !toggle {
			return false
		}
		*b = mmoBuildUI{open: true, kind: r.Fence}
		g.notice = "Xây & mở rộng · B đóng, chọn mẫu hoặc vị trí."
		return true
	}
	if toggle || esc || click && mmoBuildClose.contains(x, y) {
		g.closeMMOBuild()
		return true
	}
	if g.inputFocusBlocked {
		g.cancelMMOBuildReview()
		return true
	}
	if b.review != nil || b.source != nil || b.specialSource != nil {
		if mmoMovementInputDown() || b.review != nil && !g.sameFarmReviewContext(b.review.view) || (b.source != nil || b.specialSource != nil) && !g.sameFarmReviewContext(b.sourceView) {
			g.cancelMMOBuildReview()
			g.notice = "Vị trí hoặc nông trại đã đổi. Chọn lại."
		}
	}
	if g.commands.retry != nil {
		g.closeMMOBuild()
		return false // shared retry/logout remain reachable
	}
	if b.review != nil {
		pages := mmoImpactPages(b.review)
		if pages > 1 {
			if click && mmoImpactNext.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyPageDown) {
				b.reviewPage = min(pages-1, b.reviewPage+1)
				b.reviewSeen = max(b.reviewSeen, b.reviewPage)
				return true
			}
			if click && mmoImpactPrev.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyPageUp) {
				b.reviewPage = max(0, b.reviewPage-1)
				return true
			}
		}
		if click && (mmoRetryBox.contains(x, y) || mmoLogoutBox.contains(x, y)) {
			g.cancelMMOBuildReview()
			return false
		}
		if inpututil.IsKeyJustPressed(e.KeyEnter) || click && mmoBuildConfirm.contains(x, y) {
			g.confirmMMOBuild()
		}
		return true
	}
	if click && mmoBuildSpecial.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyT) {
		b.special = !b.special
		b.kind = r.Fence
		if b.special {
			b.kind = r.Oak
		}
		b.mode = mmoBuildPlace
		b.custom = false
		g.cancelMMOBuildReview()
		return true
	}
	kinds := mmoBuildMenuKinds(b.special)
	if inpututil.IsKeyJustPressed(e.KeyPageUp) || inpututil.IsKeyJustPressed(e.KeyPageDown) {
		step := 1
		if inpututil.IsKeyJustPressed(e.KeyPageUp) {
			step = -1
		}
		i := slices.Index(kinds, b.kind)
		b.kind = kinds[(i+len(kinds)+step)%len(kinds)]
		b.mode = mmoBuildPlace
		b.custom = false
		g.cancelMMOBuildReview()
		return true
	}
	for i, k := range kinds {
		if click && mmoBuildKindBox(i).contains(x, y) {
			b.kind = k
			b.custom = false
			b.mode = mmoBuildPlace
			g.cancelMMOBuildReview()
			return true
		}
	}
	acquire := click && mmoBuildBuy.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyP)
	craft := click && mmoBuildCraft.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyC)
	if acquire || craft {
		g.cancelMMOBuildReview()
		if mmoMovementInputDown() {
			g.notice = "Dừng lại trước khi nhận công trình."
			return true
		}
		g.beginMMOBuild(func(v mmoFarmActionView) (mmoBuildReview, string) {
			if mmoSpecialKind(b.kind) {
				return mmoSpecialAcquire(v, b.kind, craft)
			}
			return mmoBuildAcquireReview(v, b.kind, craft)
		})
		return true
	}
	switch {
	case click && mmoBuildPlaceBox.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyG):
		b.mode = mmoBuildPlace
		g.cancelMMOBuildReview()
		return true
	case click && mmoBuildMoveBox.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyM):
		b.mode = mmoBuildMove
		g.cancelMMOBuildReview()
		return true
	case click && mmoBuildReturnBox.contains(x, y) || inpututil.IsKeyJustPressed(e.KeyR):
		b.mode = mmoBuildReturn
		g.cancelMMOBuildReview()
		return true
	case b.kind.Pen() && click && mmoBuildCustom.contains(x, y):
		b.custom = !b.custom
		g.cancelMMOBuildReview()
		return true
	}
	if click && !mmoBuildPanel.contains(x, y) {
		// Preserve shared buttons (retry/logout) below the actual world.
		if x < 0 || x >= 1280 || y < 86 || y >= 626 {
			return !(mmoRetryBox.contains(x, y) || mmoLogoutBox.contains(x, y))
		}
		if mmoMovementInputDown() {
			g.notice = "Dừng lại trước khi chọn vị trí."
			return true
		}
		p := g.mmoCamera().worldAt(x, y)
		cell := r.Locate(p)
		if !cell.Valid() {
			return true
		}
		if b.mode == mmoBuildMove && b.source == nil && b.specialSource == nil {
			v, ok := g.plainFarmView()
			if !ok {
				g.notice = "Chờ đồng bộ trước khi chọn vật thể."
				return true
			}
			if special, ok := mmoSpecialTarget(v, cell); ok {
				b.special = true
				b.kind = special.kind
				b.specialSource = &special
				b.sourceView = v
				g.notice = "Chọn vị trí mới."
				return true
			}
			_, o, ok := mmoBuildTarget(v, cell)
			if !ok || o.Kind == r.Path {
				g.notice = "Không thể di chuyển vật thể này."
				return true
			}
			q := mmoBuildRef(o)
			b.source = &q
			b.sourceView = v
			b.kind = o.Kind
			b.special = false
			b.custom = o.IsCustomPen()
			g.notice = "Chọn vị trí mới."
			return true
		}
		if b.mode == mmoBuildReturn {
			g.beginMMOBuild(func(v mmoFarmActionView) (mmoBuildReview, string) {
				if special, ok := mmoSpecialTarget(v, cell); ok {
					return mmoSpecialReview(v, special.kind, mmoBuildReturn, special.cell, nil)
				}
				return mmoBuildReturnReview(v, cell)
			})
		} else {
			dest := protocol.BuildingDestination{Row: cell.Row, Col: cell.Col}
			if b.kind.Decor() {
				dest.SubRow = uint8(int(p.Y) % r.Tile / 4)
				dest.SubCol = uint8(int(p.X) % r.Tile / 4)
			}
			g.beginMMOBuild(func(v mmoFarmActionView) (mmoBuildReview, string) {
				if mmoSpecialKind(b.kind) {
					return mmoSpecialReview(v, b.kind, b.mode, cell, b.specialSource)
				}
				return mmoBuildPlacementReview(v, b.kind, b.custom, dest, b.source)
			})
		}
		return true
	}
	return true
}

// Render world ghost before the fixed header/footer are painted, so
// oversized house art cannot cover Sync/Logout or action controls.
func (g *mmoShell) drawMMOBuildGhost(dst *e.Image) {
	b := g.building
	if !b.open || g.preview == nil || g.townBlocksFarm() {
		return
	}
	if b.review != nil && b.review.ghost {
		o := b.review.object
		p := g.preview
		v := o.Anchor()
		if p.ghost == nil {
			p.ghost = e.NewImage(224, 240)
		}
		p.ghost.Clear()
		old := p.view
		p.view = p.ghost
		p.riverObject(o, int(v.X)-112, int(v.Y)-208, 1)
		p.view = old
		cam := g.mmoCamera()
		op := e.DrawImageOptions{Filter: e.FilterNearest}
		op.GeoM.Scale(2, 2)
		op.ColorScale.ScaleAlpha(.65)
		op.GeoM.Translate(2*(v.X-112)-float64(cam.x), 2*(v.Y-208)-float64(cam.y))
		dst.DrawImage(p.ghost, &op)
		for _, cell := range mmoBuildGhostCells(o) {
			border(dst, float64(cell.Col*32-cam.x), float64(cell.Row*32-cam.y), 32, 32, 2, maize)
		}
		if door, ok := mmoBuildGhostDoor(o); ok {
			border(dst, float64(door.Col*32-cam.x), float64(door.Row*32-cam.y), 32, 32, 2, gold)
		}
	}
}

func (g *mmoShell) drawMMOBuild(dst *e.Image) {
	b := g.building
	if !b.open || g.preview == nil || g.townBlocksFarm() {
		return
	}
	s := g.preview.s
	mmoRect(dst, mmoBuildPanel, dark)
	mmoBorder(dst, mmoBuildPanel, wood)
	g.ui.label(dst, 30, 104, "Xây & mở rộng", 22, cream)
	g.button(dst, mmoBuildClose, "B · Đóng", false)
	if b.review != nil && len(b.review.impacts) > 0 {
		g.ui.fitLabel(dst, 30, 144, 406, b.review.label, 19, maize)
		g.ui.fitLabel(dst, 30, 176, 406, fmt.Sprintf("%d chuồng bị ảnh hưởng · Trang %d/%d", len(b.review.impacts), b.reviewPage+1, mmoImpactPages(b.review)), 18, cream)
		start := b.reviewPage * mmoImpactPageSize
		end := min(len(b.review.impacts), start+mmoImpactPageSize)
		for i := start; i < end; i++ {
			impact := b.review.impacts[i]
			c := mint
			if impact.after < impact.before {
				c = maize
			}
			g.ui.fitLabel(dst, 30, float64(210+(i-start)*30), 406, impact.text(), 17, c)
		}
		if mmoImpactPages(b.review) > 1 {
			g.button(dst, mmoImpactPrev, "PgUp · Trước", false)
			g.button(dst, mmoImpactNext, "PgDn · Sau", false)
		}
		if b.reviewSeen >= mmoImpactPages(b.review)-1 {
			g.button(dst, mmoBuildConfirm, "Enter · Xác nhận", true)
		} else {
			g.ui.fitLabel(dst, 30, 540, 406, "Xem hết các chuồng trước khi xác nhận", 17, maize)
		}
		g.ui.fitLabel(dst, 30, 582, 406, "Đàn hiện tại không bị xóa · Esc hủy", 16, cream)
		return
	}
	g.button(dst, mmoBuildSpecial, "T · Cây/Ong", b.special)
	for i, k := range mmoBuildMenuKinds(b.special) {
		btn := mmoBuildKindBox(i)
		c := track
		if b.kind == k {
			c = maize
		}
		mmoRect(dst, btn, c)
		stock := s.Stock[k]
		if mmoSpecialKind(k) {
			stock = mmoSpecialStock(s, k)
		}
		g.ui.fitLabel(dst, float64(btn.x+5), float64(btn.y+4), float64(btn.w-10), fmt.Sprintf("%s [%d]", r.Catalog[k].Name, stock), 16, ink)
	}
	if mmoSpecialKind(b.kind) {
		label := fmt.Sprintf("%s · Kho %d", r.Catalog[b.kind].Name, mmoSpecialStock(s, b.kind))
		if b.kind == r.Hive {
			label += fmt.Sprintf(" · %d xu", s.HiveBuildCost())
			g.button(dst, mmoBuildBuy, "P · Mua tổ", false)
		} else {
			g.button(dst, mmoBuildBuy, "P · Tìm cô Liên", false)
		}
		g.ui.fitLabel(dst, 30, 421, 406, label, 17, mint)
	} else if !slices.Contains(mmoBuildKinds(), b.kind) {
		g.ui.fitLabel(dst, 30, 421, 406, r.Catalog[b.kind].Name+" · Công trình đã đặt", 17, mint)
	} else {
		g.ui.fitLabel(dst, 30, 421, 406, fmt.Sprintf("%s · Kho %d · %d xu / %d gỗ", r.Catalog[b.kind].Name, s.Stock[b.kind], s.BuildCost(b.kind, false), s.BuildCost(b.kind, true)), 17, mint)
		g.button(dst, mmoBuildBuy, "P · Mua", false)
		g.button(dst, mmoBuildCraft, "C · Chế tạo", false)
	}
	g.button(dst, mmoBuildPlaceBox, "G · Đặt", b.mode == mmoBuildPlace)
	g.button(dst, mmoBuildMoveBox, "M · Di chuyển", b.mode == mmoBuildMove)
	g.button(dst, mmoBuildReturnBox, "R · Thu hồi", b.mode == mmoBuildReturn)
	if b.kind.Pen() {
		g.button(dst, mmoBuildCustom, "Chuồng tự do", b.custom)
	}
	if b.review != nil {
		label := "Enter · Xác nhận"
		if b.review.reduced {
			label = "Chấp nhận giảm chỗ"
		}
		g.button(dst, mmoBuildConfirm, label, true)
		g.ui.fitLabel(dst, 30, 572, 406, b.review.label, 17, maize)
	} else {
		g.ui.fitLabel(dst, 30, 572, 406, "PgUp/PgDn chọn mẫu · Bấm vị trí ngoài bảng", 17, cream)
	}
	g.ui.fitLabel(dst, 30, 594, 406, "Server kiểm tra · Không tự ghi save", 15, mint)
}

func mmoBuildGhostCells(o r.Object) []r.Cell {
	var cells []r.Cell
	for c := range o.Cells {
		cells = append(cells, c)
	}
	return cells
}
func mmoBuildGhostDoor(o r.Object) (r.Cell, bool) {
	door := o.Door()
	return door, door.Valid() && (o.Kind.Interactive() || o.Kind == r.Hive)
}
