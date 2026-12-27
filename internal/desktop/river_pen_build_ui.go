package desktop

import (
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
)

type riverPenBuildKey struct {
	owner                                *r.State
	ref                                  r.PenRef
	kind                                 r.Kind
	foot                                 r.Cell
	mode                                 r.PenMode
	subRow, subCol, moving, stock, count int
	nextID                               uint64
	player                               r.Cell
	reclaim                              bool
}
type riverPenBuildUI struct {
	custom       bool
	key          riverPenBuildKey
	valid        bool
	change       r.PenLayoutChange
	selected     []r.PenStatus
	confirmation riverPenBuildKey
	armed        bool
	armedAt      int
}

func (g *riverGame) validatePenUIContext() {
	p := &g.farmPanel
	if p.mode == farmPen && p.open {
		if i, ok := g.panelPenIndex(); !ok || !g.panelPenInReach(i) {
			p.cancelPenTicket()
			g.farmActivate(fClose)
			g.say("Đến đúng cửa chuồng rồi mở lại")
		} else {
			p.page = min(p.page, g.farmPageCount()-1)
		}
	}
	if p.penTicket != nil || p.life.open {
		i, ok := g.panelPenIndex()
		if !p.open || p.mode != farmPen || !ok || !g.panelPenInReach(i) || g.help || g.mapOpen || g.saveExit.open || g.inv.open || g.build {
			p.cancelPenTicket()
			p.disarmPointer()
			p.message = "Đã hủy xác nhận · Mở lại chuồng"
		}
	}
	if g.penInspectOn {
		i, ok := g.s.ResolvePenRef(g.penInspect)
		if !ok || g.s.InTown() || g.s.InInterior() || g.build || g.mapOpen || g.help || g.farmPanel.open || world.Dist2(g.s.Player, g.s.Objects[i].Door().Center()) > 160*160 {
			g.penInspectOn = false
		}
	}
	if !g.build || g.mapOpen || g.help || g.saveExit.open || g.farmPanel.open || g.inv.open {
		g.penBuild.valid = false
		g.penBuild.armed = false
	}
}
func (g *riverGame) penBuildKey(o r.Object, reclaim bool) (riverPenBuildKey, bool) {
	k := riverPenBuildKey{owner: g.s, kind: o.Kind, foot: o.Foot, subRow: o.SubRow, subCol: o.SubCol, moving: g.moving, count: len(g.s.Objects), nextID: g.s.NextPenID, player: r.Locate(g.s.Player), reclaim: reclaim}
	if o.Kind >= 0 && o.Kind < r.Count {
		k.stock = g.s.Stock[o.Kind]
	}
	enabled := o.IsCustomPen()
	k.mode, _ = o.PenModeLevel()
	for i, v := range g.s.Objects {
		if v.Kind.Pen() && k.ref == (r.PenRef{}) {
			k.ref, _ = g.s.PenRefAt(i)
		}
		if v.IsCustomPen() {
			enabled = true
		}
	}
	return k, enabled
}
func sameStatusPen(a, b r.PenStatus) bool {
	if a.Ref.ID != 0 || b.Ref.ID != 0 {
		return a.Ref.ID != 0 && a.Ref.ID == b.Ref.ID
	}
	return a.Ref.Kind == b.Ref.Kind && a.Ref.Foot == b.Ref.Foot
}
func changedPenStatuses(change r.PenLayoutChange) []r.PenStatus {
	var selected []r.PenStatus
	for _, after := range change.After {
		if after.Mode != r.PenCustom {
			continue
		}
		matched := false
		for _, before := range change.Before {
			if !sameStatusPen(before, after) {
				continue
			}
			matched = true
			if before.Capacity != after.Capacity || before.UsableTiles != after.UsableTiles || before.Reason != after.Reason || before.Ref.Foot != after.Ref.Foot {
				selected = append(selected, after)
			}
			break
		}
		if !matched {
			selected = append(selected, after)
		}
	}
	return selected
}
func penCapacityReduced(c r.PenLayoutChange) bool {
	for _, after := range c.After {
		for _, before := range c.Before {
			if sameStatusPen(before, after) && after.Capacity < before.Capacity {
				return true
			}
		}
	}
	return false
}
func (g *riverGame) previewPenBuild(o r.Object, reclaim bool) (riverPenBuildKey, bool) {
	p := &g.penBuild
	k, enabled := g.penBuildKey(o, reclaim)
	if !enabled || !o.Foot.Valid() {
		p.valid = false
		return k, false
	}
	if p.valid && p.key == k {
		return k, true
	}
	p.key, p.valid = k, true
	if reclaim {
		p.change = g.s.PreviewPenReclaim(o.Foot)
	} else {
		p.change = g.s.PreviewPenPlacement(o, g.moving)
	}
	p.selected = changedPenStatuses(p.change)
	if p.armed && g.frame-p.armedAt > 300 {
		p.armed = false
	}
	return k, true
}
func (g *riverGame) penBuildConfirm(k riverPenBuildKey, enabled bool) bool {
	p := &g.penBuild
	if !enabled || p.change.Reason != "" || !penCapacityReduced(p.change) {
		p.armed = false
		return true
	}
	if p.armed && p.confirmation == k && p.armedAt < g.frame && g.frame-p.armedAt <= 300 {
		p.armed = false
		return true
	}
	p.armed, p.confirmation, p.armedAt = true, k, g.frame
	g.say("Sức chứa sẽ giảm · Đàn vẫn giữ nguyên · Bấm lại để xác nhận")
	return false
}
func (g *riverGame) drawPenArea(dst *e.Image, v r.PenStatus, ox, oy int) {
	paint := func(cells []r.Cell, col rgb) {
		for _, p := range cells {
			x, y := float64(p.Col*32-ox), float64(p.Row*32-oy)
			if x < -32 || x >= 1280 || y < -32 || y >= 720 {
				continue
			}
			fill(dst, x, y, 32, 32, rgb{col.R, col.G, col.B, 42})
			border(dst, x, y, 32, 32, 1, col)
		}
	}
	if v.Reason == r.PenReady {
		paint(v.Usable, mint)
		paint(v.Excluded, gold)
		paint(v.ServiceLane, gold)
		paint(v.Gates, gold)
	} else {
		paint(v.Gaps, clay)
	}
}
func (g *riverGame) drawPenBuildOverlay(dst *e.Image, ox, oy int) {
	if g.build && g.penBuild.valid {
		for _, v := range g.penBuild.selected {
			g.drawPenArea(dst, v, ox, oy)
		}
		// If the edit does not change capacity, still show the closest custom
		// pasture, using the trial as presentation only.
		if len(g.penBuild.selected) == 0 {
			if v, ok := nearestPenPreview(g.penBuild.change.After, g.aim); ok {
				g.drawPenArea(dst, v, ox, oy)
			}
		}
	} else if g.penInspectOn {
		if i, ok := g.s.ResolvePenRef(g.penInspect); ok {
			if v, ok := g.s.PenStatusAt(i); ok {
				if v.Mode == r.PenStandard {
					for c := range g.s.Objects[i].Cells {
						v.Usable = append(v.Usable, c)
					}
					v.Gates = []r.Cell{g.s.Objects[i].Door()}
				}
				g.drawPenArea(dst, v, ox, oy)
			}
		}
	}
}
func nearestPenPreview(statuses []r.PenStatus, aim r.Cell) (r.PenStatus, bool) {
	var best r.PenStatus
	dist := 40 * 40
	found := false
	for _, v := range statuses {
		if v.Mode != r.PenCustom {
			continue
		}
		dy, dx := v.Ref.Foot.Row-aim.Row, v.Ref.Foot.Col-aim.Col
		d := dy*dy + dx*dx
		if d < dist {
			dist, best, found = d, v, true
		}
	}
	return best, found
}
func (g *riverGame) penBuildSummary() string {
	p := &g.penBuild
	if !p.valid {
		return ""
	}
	if p.armed {
		return "Giảm sức chứa · Bấm lại xác nhận; đàn không mất"
	}
	if p.change.Reason != "" {
		return p.change.Reason
	}
	var v r.PenStatus
	var ok bool
	if len(p.selected) > 0 {
		v, ok = p.selected[0], true
	} else {
		v, ok = nearestPenPreview(p.change.After, g.aim)
	}
	if !ok {
		return ""
	}
	before := 0
	for _, old := range p.change.Before {
		if sameStatusPen(old, v) {
			before = old.Capacity
			break
		}
	}
	return fmt.Sprintf("Sân %d ô · %d->%d con · %s", v.UsableTiles, before, v.Capacity, penLayoutReason(v.Reason, true))
}
