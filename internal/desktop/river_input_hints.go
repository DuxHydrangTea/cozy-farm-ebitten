package desktop

import (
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
	if g.riverRealClockActive() {
		return g.riverRealtimeSleepHint()
	}
	return g.riverHint(riverSleepHint, "Hướng vào cửa nhà rồi bấm X để ngủ đến 06:00.")
}

func (g *riverGame) riverDisplayedNotice() string {
	if g.msg == riverSleepHint {
		return g.riverSleepPrompt()
	}
	if g.msg == riverSleepRetry && g.riverRealClockActive() {
		return "Hướng vào cửa nhà và nhấp Tương tác lại để nghỉ. Không tua giờ."
	}
	return g.msg
}

func (g *riverGame) riverPresentControl(c riverControl) riverControl {
	scene := g.renderState()
	if !g.inputHints.pad {
		return c
	}
	switch c.id {
	case rhHelp:
		c.key = "Túi > R3"
		if scene != nil && scene.InTown() {
			c.key = "R3"
		}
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
	case rhPenMode:
		c.key = "X"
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
	case rhRod, rhFishMode:
		c.key = "Túi"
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
		if g.activeRiverHotbarSlot() == c.id {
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
	g.inv.cancelPointer()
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
	lines := keyboard
	if g.inputHints.pad {
		lines = riverPadHelp[:]
	}
	if !g.riverRealClockActive() {
		return lines
	}
	out := append([]string(nil), lines...)
	for i, line := range out {
		switch line {
		case riverFarmHelpKeyboard[6]:
			out[i] = "I mở túi. F2 mở sổ nông vụ. E ở nhà để nghỉ, không tua giờ; cạnh giếng để châm nước."
		case riverFarmHelpKeyboard[9]:
			out[i] = "E mở chuồng: nạp máng, thu hàng. Chuồng sản xuất theo mẻ; giao hàng 06:00 giờ thực."
			if g.livestockPanelActive() {
				out[i] = "E mở chuồng: con non ăn cám để lớn. Con hết tuổi: thu hết sản phẩm rồi cho nghỉ."
			}
		case riverPadHelp[10]:
			out[i] = "X ở cửa nhà để nghỉ, không tua giờ; cạnh giếng hoặc mặt nước để châm bình."
		case riverPadHelp[11]:
			out[i] = "X mở chuồng: nạp máng, thu hàng. Chuồng sản xuất theo mẻ; giao hàng 06:00 giờ thực."
			if g.livestockPanelActive() {
				out[i] = "X mở chuồng: con non ăn cám để lớn. Con hết tuổi: thu hết sản phẩm rồi cho nghỉ."
			}
		}
	}
	return out
}

var riverPadHelp = [...]string{
	"Cần trái: đi   ·   LB/RB: đổi công cụ   ·   A: dùng   ·   B: hủy",
	"X: tương tác   ·   Y: mở/đóng kho xây   ·   View: nâng bình nước",
	"R3 (nhấn cần phải): chọn giống   ·   Giữ A để tưới nhiều ô, thả để tưới",
	"Cuốc trên cỏ trống rồi gieo. Tưới để cây lớn nhanh; gặt cây chín vào túi.",
	"Ô ngắm: + dùng được, × không hợp lệ, ! bình thiếu nước, = đất đủ ẩm, khung rỗng: túi đầy.",
	"Menu mở túi; R3 trong túi mở màn này. B trở về.",
	"L3: sổ nông vụ. Mục Hạt giống chỉ đường ra phố mua giống hoặc bán nông sản.",
	"LT: bản đồ · A ghim tại con trỏ · X bỏ ghim · Y chọn điểm đến.",
	"D-pad ngoài xây: trái/lên/phải chọn ô nhanh 6–8.",
	"Kho xây: LB/RB đổi mẫu, A đặt; lên di dời, xuống thu hồi, trái chế, phải mua.",
	"X khi hướng vào cửa nhà để ngủ; cạnh giếng hoặc mặt nước để châm bình.",
	"X ở cửa chuồng: nạp máng, thu hàng, mua thêm. 06:00 chốt chi trả và sản xuất.",
	"Ở đây A bật/tắt giảm chuyển động, B đóng; D-pad di chuyển trong các bảng khác.",
}
