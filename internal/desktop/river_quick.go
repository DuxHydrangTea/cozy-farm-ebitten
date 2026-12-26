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

// The bare hand is a desktop selection, never a saved tool or world action.
const riverBareHand r.Tool = -1

func (g *riverGame) emptyRiverHand() {
	g.tool, g.build, g.quickActive = riverBareHand, false, 0
	g.held = 0
	g.plantClear = riverPlantClear{}
}

func (g *riverGame) activeRiverHotbarSlot() int {
	if g.fishing.selected {
		return 0
	}
	if g.quickActive != 0 {
		return g.quickActive
	}
	if !g.build && g.tool >= 0 && int(g.tool) < len(r.Tools) {
		return int(g.tool) + 1
	}
	return 0
}

// A saved link can outlive its stock. Validate the equipped item without
// changing bindings, and let a swing finish before stowing its last seed.
func (g *riverGame) stowUnavailableRiverHand() {
	if g.s == nil || g.swing != nil || g.moving >= 0 || g.fishing.selected {
		return
	}
	if g.quickActive >= 6 {
		links := g.quickLinks()
		slot := g.quickActive
		if slot < 6 { // UI owner changed; quickLinks already stowed the hand.
			return
		}
		id := links[slot-6]
		seed, isSeed := id.Seed()
		kind, isBuild := id.Construction()
		if id.Quantity(g.s) > 0 &&
			((isSeed && !g.build && g.tool == r.Sow && seed == g.s.SelectedCrop) ||
				(isBuild && g.build && kind == g.kind)) {
			return
		}
		g.emptyRiverHand()
		return
	}
	if !g.build && g.tool == r.Sow &&
		(g.s.SelectedCrop != g.s.PrimarySeed() || g.s.BagQty(r.SeedItem(g.s.SelectedCrop)) <= 0) {
		g.emptyRiverHand()
	}
}

// All shortcuts dispatch the same slot action. Clicking an already active
// slot or selecting an unavailable item stows the hand, not the saved link.
func (g *riverGame) selectRiverHotbar(slot int) bool {
	if slot < 1 || slot > 5+r.QuickSlotCount || g.held > 0 || g.moving >= 0 || g.swing != nil {
		return false
	}
	g.quickLinks() // Drop stale UI ownership before comparing active slots.
	if g.activeRiverHotbarSlot() == slot {
		g.emptyRiverHand()
		g.say("Tay không")
		return false
	}
	if slot <= len(r.Tools) {
		tool := r.Tool(slot - 1)
		if tool == r.Sow {
			c := g.s.PrimarySeed()
			if g.s.BagQty(r.SeedItem(c)) <= 0 {
				g.emptyRiverHand()
				g.say("Ô hạt trống • Mở túi hạt (G) để tìm giống.")
				return false
			}
			g.s.SelectedCrop = c
		}
		g.tool, g.build, g.quickActive = tool, false, 0
		g.notice = 0
		return true
	}
	id := g.quickLinks()[slot-6]
	if id == r.QuickEmpty {
		g.emptyRiverHand()
		g.say("Ô nhanh trống • Mở túi (I) để gắn")
		return false
	}
	if id.Quantity(g.s) <= 0 {
		g.emptyRiverHand()
		g.say(riverInvName(id) + " • Đã hết")
		return false
	}
	if c, ok := id.Seed(); ok {
		g.s.SelectedCrop, g.tool, g.build, g.quickActive = c, r.Sow, false, slot
		g.notice = 0
		return true
	}
	if k, ok := id.Construction(); ok {
		g.kind, g.tool, g.build, g.quickActive = k, riverBareHand, true, slot
		g.notice = 0
		g.construction(riverInput{}, 0, 0)
		return true
	}
	if id == r.QuickMaterials {
		g.emptyRiverHand()
		g.openRiverBag()
		g.inv.selected = id
		return true
	}
	g.emptyRiverHand()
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
