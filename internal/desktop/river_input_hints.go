package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Track what the player actually used, independent of connected devices and
// world aim. Modal input is observed too, so hints switch back immediately.
type riverInputHints struct {
	pad, seenPointer, stickActive bool
	x, y                          int
}

func (h *riverInputHints) observe(x, y int, desktopTap, padTap, stick bool) {
	inside := x >= 0 && x < 1280 && y >= 0 && y < 720
	moved := h.seenPointer && inside && (absRiver(x-h.x) > 2 || absRiver(y-h.y) > 2)
	if !h.seenPointer || moved {
		h.x, h.y = x, y
	}
	h.seenPointer = inside
	switch {
	case desktopTap:
		h.pad = false
	case padTap:
		h.pad = true
	case moved:
		h.pad = false
	case stick && !h.stickActive:
		h.pad = true
	}
	h.stickActive = stick
}

func (g *riverGame) trackRiverInputHints() {
	if !e.IsFocused() {
		return
	}
	var keys [8]e.Key
	wx, wy := e.Wheel()
	desktopTap := len(inpututil.AppendJustPressedKeys(keys[:0])) != 0 || wx != 0 || wy != 0 ||
		inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft) ||
		inpututil.IsMouseButtonJustPressed(e.MouseButtonRight)
	var ids [4]e.GamepadID
	var pressed [8]e.StandardGamepadButton
	padTap, stick := false, false
	for _, id := range e.AppendGamepadIDs(ids[:0]) {
		if !e.IsStandardGamepadLayoutAvailable(id) {
			continue
		}
		for _, b := range inpututil.AppendJustPressedStandardGamepadButtons(id, pressed[:0]) {
			if b != e.StandardGamepadButtonCenterCenter {
				padTap = true
			}
		}
		x, y := riverStickAxes(e.StandardGamepadAxisValue(id, e.StandardGamepadAxisLeftStickHorizontal),
			e.StandardGamepadAxisValue(id, e.StandardGamepadAxisLeftStickVertical))
		stick = stick || x != 0 || y != 0
	}
	x, y := e.CursorPosition()
	g.inputHints.observe(x, y, desktopTap, padTap, stick)
}

func (g *riverGame) riverHint(keyboard, pad string) string {
	if g.inputHints.pad {
		return pad
	}
	return keyboard
}

func (g *riverGame) riverPlacementPrompt() string {
	return g.riverHint("Space hoặc nhấp để đặt", "A đặt · LB/RB đổi mẫu")
}

func (g *riverGame) riverSleepPrompt() string {
	return g.riverHint(riverSleepHint, "Hướng vào cửa nhà rồi bấm X để ngủ đến 06:00.")
}

func (g *riverGame) riverDisplayedNotice() string {
	if g.msg == riverSleepHint {
		return g.riverSleepPrompt()
	}
	return g.msg
}

func (g *riverGame) riverPresentControl(c riverControl) riverControl {
	if !g.inputHints.pad {
		return c
	}
	switch c.id {
	case rhHelp:
		c.key = "Túi > R3"
		if g.help {
			c.key = "B"
		}
	case rhInventory:
		c.key = "Menu"
	case rhBuild:
		c.key = "Y"
	case rhAct:
		c.key = "X"
	case rhUpgrade:
		c.key = "View"
	case rhMove:
		c.key = "↑"
	case rhRemove:
		c.key = "↓"
	case rhCraft:
		c.key = "←"
	case rhBuy:
		c.key = "→"
	case rhCancel:
		c.key = "B"
	case rhCrop:
		c.key = "R3"
	case rhFarm:
		c.key = "L3"
	case rhGuide:
		c.key = "RT"
	case rhMap:
		c.key = "LT"
	case 6, 7, 8:
		if g.build {
			// Those numbers are mouse/key shortcuts only while building.
			// D-pad instead owns the build actions shown in the bottom row.
			c.key = ""
		} else {
			c.key = [...]string{"←", "↑", "→"}[c.id-6]
		}
	case 1, 2, 3, 4, 5:
		c.key = ""
		if int(g.tool)+1 == c.id {
			c.key = "A"
		}
	}
	return c
}

func (g *riverGame) riverInventoryHelpAvailable() bool {
	return g.inv.open && !g.inv.review && !g.help
}

func (g *riverGame) openRiverInventoryHelp() bool {
	if !g.riverInventoryHelpAvailable() {
		return false
	}
	// Keep the bag's tab, focus and selection under Help. Only the pointer
	// transaction is dropped; a held or released drag cannot apply on return.
	g.inv.pressed, g.inv.dragging, g.inv.dragged = 0, false, r.QuickEmpty
	return g.riverHelpFrame(true, false)
}

func (g *riverGame) riverHelpBack() riverControl {
	back := riverBack
	if g.inv.open {
		back.label = "Về túi"
	}
	return back
}

// Preserve multiline help's fixed grid; each row carries its own real binding.
func (g *riverGame) riverHelpLines(keyboard []string) []string {
	if !g.inputHints.pad {
		return keyboard
	}
	return riverPadHelp[:]
}

var riverPadHelp = [...]string{
	"Cần trái: đi   ·   LB/RB: đổi công cụ   ·   A: dùng   ·   B: hủy",
	"X: tương tác   ·   Y: mở/đóng kho xây   ·   View: nâng bình nước",
	"R3 (nhấn cần phải): chọn giống   ·   Giữ A để tưới nhiều ô, thả để tưới",
	"Cuốc trên cỏ trống rồi gieo. Tưới để cây lớn nhanh; gặt cây chín vào túi.",
	"Ô ngắm: + dùng được, × không hợp lệ, ! bình thiếu nước, = đất đủ ẩm, □ túi đầy.",
	"Menu mở túi; R3 trong túi mở màn này. B trở về.",
	"L3 (nhấn cần trái): sổ nông vụ, mua giống, chế biến và giao hàng.",
	"LT: bản đồ · A ghim tại con trỏ · X bỏ ghim · Y chọn điểm đến.",
	"D-pad ngoài xây: ← ↑ → chọn ô nhanh 6–8.",
	"Trong kho xây: LB/RB đổi mẫu, A đặt; ↑ di dời, ↓ thu hồi, ← chế, → mua.",
	"X khi hướng vào cửa nhà để ngủ; cạnh giếng hoặc mặt nước để châm bình.",
	"X ở cửa chuồng: nạp máng, thu hàng, mua thêm. 06:00 chốt chi trả và sản xuất.",
	"A xác nhận, B đóng; dùng D-pad để di chuyển trong các bảng.",
}
