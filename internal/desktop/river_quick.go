package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"fmt"
)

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
	if c, ok := id.Seed(); ok {
		g.s.SelectedCrop, g.tool, g.build, g.quickActive = c, r.Sow, false, slot+6
		if id.Quantity(g.s) <= 0 {
			g.say(riverInvName(id) + " • Đã hết. Mở túi hạt (G) để tìm giống.")
			return false
		}
		g.notice = 0
		return true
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

var seedDestinations = []int{2, 6, 7, 8}

func seedDestinationBox(i int) box { return box{492 + i*167, 596, 160, 38} }

type riverSlotPress struct {
	source *r.State
	id     r.QuickItemID
}

func (g *riverGame) seedHUDItem(slot int) r.QuickItemID {
	if slot == 2 {
		return r.QuickSeed(g.s.PrimarySeed())
	}
	if slot >= 6 && slot <= 8 {
		return g.s.Hotbar[slot-6]
	}
	return r.QuickEmpty
}
func (g *riverGame) equipSeedItem(c r.Crop, slot int) bool {
	g.quickLinks() // establish UI owner before marking this hand active
	if !g.s.EquipSeed(c, slot) {
		g.say("Không thể gắn ở ô này. Chọn một ô hạt khác.")
		return false
	}
	g.tool, g.build = r.Sow, false
	g.quickActive = g.s.SeedSlot(c)
	if g.quickActive == 2 {
		g.quickActive = 0
	}
	g.say(fmt.Sprintf("Ô %d · Hạt %s × %d", g.s.SeedSlot(c), c.Name(), g.s.BagQty(r.SeedItem(c))))
	return true
}
