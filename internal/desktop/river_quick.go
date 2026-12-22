package desktop

import r "cozyfarm.local/golang/internal/world/river"

// The D-pad's physical edge is separate from the current context. Menus own
// their navigation, construction keeps its four commands, and the ordinary
// world uses three directions to select the exact same slots as keys 6–8.
type riverPadDpad uint8

const (
	riverPadLeft riverPadDpad = 1 << iota
	riverPadUp
	riverPadRight
	riverPadDown
)

func (g *riverGame) routeRiverPadDpad(in *riverInput) bool {
	pad := in.padDpad
	if pad == 0 || g.help || g.mapOpen || g.inv.open || g.cropPicker || g.farmPanel.open || g.cropReview != nil || g.saveExit.open {
		return false
	}
	if g.build {
		in.craft = in.craft || pad&riverPadLeft != 0
		in.move = in.move || pad&riverPadUp != 0
		in.buy = in.buy || pad&riverPadRight != 0
		in.remove = in.remove || pad&riverPadDown != 0
		return false
	}
	if in.number != 0 || in.cancel || in.build || in.act || g.held > 0 || g.moving >= 0 || g.swing != nil {
		return false
	}
	// Ambiguous diagonal presses and Down leave the active slot alone.
	switch pad {
	case riverPadLeft:
		in.number = 6
	case riverPadUp:
		in.number = 7
	case riverPadRight:
		in.number = 8
	default:
		return false
	}
	return true
}

func (g *riverGame) selectRiverQuick(slot int) bool {
	if slot < 0 || slot >= r.QuickSlotCount || g.held > 0 || g.moving >= 0 || g.swing != nil {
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
