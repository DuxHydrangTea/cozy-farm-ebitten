package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
)

// An orchard is a seasonal investment, unlike clearing an empty plot or weeds.
// Confirm it only on a repeated action against the same living tree. The
// simulation's Clear action itself is unchanged, and the prompt is not saved.
type riverOrchardClear struct {
	cell    r.Cell
	crop    r.Crop
	expires int
	active  bool
}

func (g *riverGame) orchardClearMatches() bool {
	q := g.orchardClear
	if !q.active {
		return false
	}
	f, found := g.s.Fields[g.aim.ID()]
	return g.tool == r.Clear && q.cell == g.aim && q.expires > g.frame && found && f.Planted && f.Crop == q.crop
}

// askRiverOrchardClear stops the first action. It reports true only if
// feedback was shown and no destruction or animation should be started.
func (g *riverGame) askRiverOrchardClear() bool {
	if g.orchardClearMatches() {
		g.orchardClear = riverOrchardClear{}
		return false
	}
	f, found := g.s.Fields[g.aim.ID()]
	if !g.aim.Valid() || !found || !f.Planted || !f.Crop.Orchard() {
		return false
	}
	g.say(fmt.Sprintf("Dọn cây %s sẽ bỏ cả gốc. Bấm Dọn lại trên cùng cây để xác nhận.", f.Crop.Name()))
	g.orchardClear = riverOrchardClear{cell: g.aim, crop: f.Crop, expires: g.frame + g.notice, active: true}
	return true
}
