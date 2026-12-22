package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
)

// A Clear confirmation is transient and ties a fresh release to one planted
// cell. Annuals must still be unripe at both confirmation and tool impact.
type riverPlantClear struct {
	cell    r.Cell
	crop    r.Crop
	expires int
	active  bool
	annual  riverAnnualUproot
}

type riverAnnualUproot struct {
	farm   *r.State
	cell   r.Cell
	crop   r.Crop
	growth float64
}

func (q riverAnnualUproot) samePlant(g *riverGame) bool {
	if q.farm == nil || q.farm != g.s || q.cell != g.aim || g.tool != r.Clear || g.build {
		return false
	}
	f, found := g.s.Fields[q.cell.ID()]
	// A growing annual never loses progress. The only normal way to replace
	// a plant also changes tools, which disarms the pending confirmation.
	return found && f.Planted && !f.Bare && f.Crop == q.crop && f.Growth >= q.growth
}

func (q riverAnnualUproot) ready(g *riverGame) bool {
	return q.samePlant(g) && g.s.Fields[q.cell.ID()].CanUproot()
}

func (g *riverGame) plantClearMatches() bool {
	q := g.plantClear
	if !q.active || q.expires <= g.frame || q.cell != g.aim || g.tool != r.Clear || g.build {
		return false
	}
	if q.annual.farm != nil {
		return q.annual.ready(g)
	}
	f, found := g.s.Fields[q.cell.ID()]
	return found && f.Planted && f.Crop == q.crop && f.Crop.Orchard()
}

// askRiverPlantClear returns a warning-only first release or the annual
// witness to carry into the eventual impact. Orchard behavior is unchanged.
func (g *riverGame) askRiverPlantClear() (bool, riverAnnualUproot) {
	if g.plantClearMatches() {
		q := g.plantClear.annual
		g.plantClear = riverPlantClear{}
		return false, q
	}
	f, found := g.s.Fields[g.aim.ID()]
	if !g.aim.Valid() || !found || !f.Planted {
		return false, riverAnnualUproot{}
	}
	q := riverPlantClear{cell: g.aim, crop: f.Crop, active: true}
	switch {
	case f.Crop.Orchard():
		g.say(fmt.Sprintf("Dọn cây %s sẽ bỏ cả gốc. Bấm Dọn lại trên cùng cây để xác nhận.", f.Crop.Name()))
	case f.CanUproot():
		g.say(fmt.Sprintf("Nhổ %s chưa chín? Mất hạt; giữ luống và độ ẩm. Bấm lại trên cùng ô để xác nhận.", f.Crop.Name()))
		q.annual = riverAnnualUproot{farm: g.s, cell: g.aim, crop: f.Crop, growth: f.Growth}
	default:
		return false, riverAnnualUproot{}
	}
	q.expires = g.frame + g.notice
	g.plantClear = q
	return true, riverAnnualUproot{}
}
