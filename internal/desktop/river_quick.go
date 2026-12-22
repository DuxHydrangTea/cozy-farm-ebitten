package desktop

import r "cozyfarm.local/golang/internal/world/river"

func (g *riverGame) selectRiverQuick(slot int) bool {
	if slot < 0 || slot >= len(g.quick) || g.held > 0 || g.moving >= 0 || g.swing != nil {
		return false
	}
	id := g.quickLinks()[slot]
	if id == r.QuickEmpty {
		g.say("Ô nhanh trống • Mở túi (I) để gắn")
		return false
	}
	if id.Quantity(g.s) <= 0 {
		g.say(riverInvName(id) + " • Đã hết")
		return false
	}
	if k, ok := id.Construction(); ok {
		g.kind = k
		g.build = true
		g.quickActive = 6 + slot
		g.notice = 0
		g.construction(riverInput{}, 0, 0)
		return true
	}
	if id == r.QuickMaterials {
		g.openRiverBag()
		g.inv.selected = id
		return true
	}
	return false
}
